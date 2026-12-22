// SPDX-License-Identifier: Apache-2.0
package selfobs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"testing"

	"github.com/rknightion/genai-otel-bridge/internal/docs/signal"
)

// semconvMetricConsts parses the Weaver-generated semconv metrics file into a const-name -> string
// map so instrumentUnitsFromSource resolves semconv.<Const> references in metrics.go cleanly.
func semconvMetricConsts(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "../telemetry/semconv/metrics.go", nil, 0)
	if err != nil {
		t.Fatalf("parse semconv/metrics.go: %v", err)
	}
	out := map[string]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				val, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatalf("unquote semconv.%s: %v", name.Name, err)
				}
				out[name.Name] = val
			}
		}
	}
	return out
}

func resolveStringExpr(t *testing.T, expr ast.Expr, semconvConsts map[string]string) (string, bool) {
	t.Helper()
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(e.Value)
		if err != nil {
			t.Fatalf("unquote %s: %v", e.Value, err)
		}
		return v, true
	case *ast.SelectorExpr:
		id, ok := e.X.(*ast.Ident)
		if !ok || id.Name != "semconv" {
			return "", false
		}
		v, ok := semconvConsts[e.Sel.Name]
		if !ok {
			t.Fatalf("unknown semconv constant %s in metrics.go", e.Sel.Name)
		}
		return v, true
	default:
		return "", false
	}
}

// instrumentUnitsFromSource extracts the resolved name and unit of every mk/mu/mg/mh/mo(...) call in
// metrics.go, mapped to the unit the instrument is created with: mk counters are created with no
// unit (""), mu/mg/mh/mo take it as their third argument. This is the wire unit the gateway sees.
func instrumentUnitsFromSource(t *testing.T) map[string]string {
	t.Helper()
	semconvConsts := semconvMetricConsts(t)
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "metrics.go", nil, 0)
	if err != nil {
		t.Fatalf("parse metrics.go: %v", err)
	}
	units := map[string]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok || (id.Name != "mk" && id.Name != "mg" && id.Name != "mh" && id.Name != "mo" && id.Name != "mu") || len(call.Args) == 0 {
			return true
		}
		name, ok := resolveStringExpr(t, call.Args[0], semconvConsts)
		if !ok {
			return true
		}
		unit := ""
		if id.Name != "mk" {
			if len(call.Args) < 3 {
				t.Fatalf("%s call for %s has no unit argument", id.Name, name)
			}
			u, ok := resolveStringExpr(t, call.Args[2], semconvConsts)
			if !ok {
				t.Fatalf("%s call for %s: unit argument is not a string literal or semconv constant", id.Name, name)
			}
			unit = u
		}
		units[name] = unit
		return true
	})
	return units
}

func instrumentNamesFromSource(t *testing.T) []string {
	var names []string
	for n := range instrumentUnitsFromSource(t) {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// TestSelfObsSignalsParity holds the catalogue to the instruments by name AND unit: the unit decides
// the Prometheus-exposed name (a unit-"1" gauge gains "_ratio"), so a catalogue unit that differs from
// the one the instrument is created with prints a name nobody can query.
func TestSelfObsSignalsParity(t *testing.T) {
	units := instrumentUnitsFromSource(t)
	want := instrumentNamesFromSource(t)
	gotSet := map[string]bool{}
	for _, s := range Signals() {
		if s.Type == signal.KindMetric {
			if s.Plane != signal.PlaneSelf {
				t.Errorf("self-obs metric %q has plane %q", s.Name, s.Plane)
			}
			gotSet[s.Name] = true
			if u, ok := units[s.Name]; ok && u != s.Unit {
				t.Errorf("descriptor %q has unit %q but the instrument is created with unit %q", s.Name, s.Unit, u)
			}
		}
	}
	for _, n := range want {
		if !gotSet[n] {
			t.Errorf("instrument %q in metrics.go has no descriptor in Signals()", n)
		}
	}
	for n := range gotSet {
		found := false
		for _, w := range want {
			if w == n {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("descriptor %q in Signals() has no matching instrument in metrics.go", n)
		}
	}
}
