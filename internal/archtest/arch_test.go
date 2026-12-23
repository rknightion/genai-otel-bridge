// SPDX-License-Identifier: Apache-2.0

package archtest

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const modulePrefix = "github.com/rknightion/genai-otel-bridge/"

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func exprString(t *testing.T, fset *token.FileSet, expr ast.Expr) string {
	t.Helper()
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, expr); err != nil {
		t.Fatalf("format AST expr: %v", err)
	}
	return buf.String()
}

func parseFile(t *testing.T, rel string) (*token.FileSet, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	path := filepath.Join(repoRoot(t), filepath.FromSlash(rel))
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", rel, err)
	}
	return fset, f
}

func structFields(t *testing.T, fset *token.FileSet, f *ast.File, typeName string) []string {
	t.Helper()
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != typeName {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				t.Fatalf("%s is not a struct", typeName)
			}
			var fields []string
			for _, field := range st.Fields.List {
				typ := exprString(t, fset, field.Type)
				if len(field.Names) == 0 {
					fields = append(fields, typ)
					continue
				}
				for _, n := range field.Names {
					fields = append(fields, n.Name+" "+typ)
				}
			}
			return fields
		}
	}
	t.Fatalf("struct %s not found", typeName)
	return nil
}

func interfaceMethods(t *testing.T, fset *token.FileSet, f *ast.File, typeName string) []string {
	t.Helper()
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != typeName {
				continue
			}
			it, ok := ts.Type.(*ast.InterfaceType)
			if !ok {
				t.Fatalf("%s is not an interface", typeName)
			}
			var methods []string
			for _, m := range it.Methods.List {
				sig := exprString(t, fset, m.Type)
				if len(m.Names) == 0 {
					methods = append(methods, sig)
					continue
				}
				for _, n := range m.Names {
					methods = append(methods, n.Name+strings.TrimPrefix(sig, "func"))
				}
			}
			return methods
		}
	}
	t.Fatalf("interface %s not found", typeName)
	return nil
}

func constNamesOfType(f *ast.File, typeName string) []string {
	var out []string
	var curType string
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		curType = ""
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if id, ok := vs.Type.(*ast.Ident); ok {
				curType = id.Name
			} else if vs.Type != nil {
				curType = ""
			}
			if curType == typeName {
				for _, n := range vs.Names {
					out = append(out, n.Name)
				}
			}
		}
	}
	return out
}

// TestFrozenSeams pins the exported shape of model.* and source.Source / source.Loop.
// Adding, removing or renaming a field or method requires an ARCHITECTURE.md design change.
func TestFrozenSeams(t *testing.T) {
	modelFset, modelFile := parseFile(t, "internal/model/model.go")
	wantModelStructs := map[string][]string{
		"Sample": {
			"Name string",
			"Kind MetricKind",
			"Temporality Temporality",
			"Monotonic bool",
			"Unit string",
			"Labels map[string]string",
			"Value float64",
			"Timestamp time.Time",
		},
		"LogRecord": {
			"Timestamp time.Time",
			"Body string",
			"Severity string",
			"IndexedAttributes map[string]string",
			"RecordAttributes map[string]string",
			"TraceID []byte",
		},
		"CheckpointKey": {
			"SourceInstance string",
			"Loop string",
			"OutputFingerprint string",
		},
		"Watermark": {
			"Time time.Time",
			"Cursor string",
			"Epoch int64",
		},
		"Batch": {
			"Key CheckpointKey",
			"Samples []Sample",
			"Logs []LogRecord",
			"Watermark Watermark",
		},
	}
	for name, want := range wantModelStructs {
		got := structFields(t, modelFset, modelFile, name)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("frozen seam model.%s changed:\n  got:  %v\n  want: %v\nUpdate ARCHITECTURE.md if this seam change is intentional.", name, got, want)
		}
	}

	if got, want := constNamesOfType(modelFile, "MetricKind"), []string{"Gauge", "Sum"}; !reflect.DeepEqual(got, want) {
		t.Errorf("frozen seam model.MetricKind constants changed: got %v, want %v", got, want)
	}
	if got, want := constNamesOfType(modelFile, "Temporality"), []string{"TempUnset", "Delta", "Cumulative"}; !reflect.DeepEqual(got, want) {
		t.Errorf("frozen seam model.Temporality constants changed: got %v, want %v", got, want)
	}

	sourceFset, sourceFile := parseFile(t, "internal/source/source.go")
	wantSourceIfaces := map[string][]string{
		"Source": {
			"ID() string",
			"Loops() []Loop",
		},
		"Loop": {
			"Key() model.CheckpointKey",
			"Cadence() time.Duration",
			"Collect(ctx context.Context, since model.Watermark) (model.Batch, error)",
		},
	}
	for name, want := range wantSourceIfaces {
		got := interfaceMethods(t, sourceFset, sourceFile, name)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("frozen seam source.%s changed:\n  got:  %v\n  want: %v\nUpdate ARCHITECTURE.md if this seam change is intentional.", name, got, want)
		}
	}
}

var semconvAttrRe = regexp.MustCompile(`^(service|deployment|gen_ai|http\.request|http\.response|url|server|network|error|telemetry|host|process|k8s|cloud|otel)\.[a-z0-9_]+(\.[a-z0-9_]+)*$`)

// sanctionedSemconvLiterals lists the sole production files permitted to hold bare OTel semconv
// attribute keys until generated semconv constants replace them, pinned to their exact keys.
var sanctionedSemconvLiterals = map[string][]string{
	"internal/source/content.go": {
		"gen_ai.prompt",
		"gen_ai.completion",
		"gen_ai.input.messages",
		"gen_ai.output.messages",
		"gen_ai.system_instructions",
	},
	"internal/config/config.go": {
		"service.name",
		"service.namespace",
		"deployment.environment.name",
	},
	"internal/selfobs/provider.go": {
		"service.namespace",
		"service.name",
		"deployment.environment.name",
		"service.instance.id",
	},
	"internal/selfobs/tracing.go": {
		"service.namespace",
		"service.name",
		"service.version",
		"deployment.environment.name",
		"service.instance.id",
	},
	"internal/tenancy/plan.go": {
		"service.namespace",
	},
	// The generated constant that replaces the literal: telemetry/registry refs error.type.
	"internal/telemetry/semconv/attributes.go": {
		"error.type",
	},
}

// TestNoBareSemconvLiterals blocks un-sanctioned bare OTel semantic-convention string literals
// (and the deprecated deployment.environment key) in production Go files.
func TestNoBareSemconvLiterals(t *testing.T) {
	root := repoRoot(t)
	for _, dir := range []string{"cmd", "internal"} {
		base := filepath.Join(root, dir)
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			allowed := sanctionedSemconvLiterals[rel]
			ast.Inspect(f, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.ImportSpec:
					return false
				case *ast.Field:
					if node.Tag != nil {
						return false
					}
				case *ast.BasicLit:
					if node.Kind != token.STRING {
						return true
					}
					val, uerr := strconv.Unquote(node.Value)
					if uerr != nil {
						return true
					}
					if val == "deployment.environment" {
						pos := fset.Position(node.Pos())
						t.Errorf("%s:%d: deprecated bare semconv key %q; use deployment.environment.name", rel, pos.Line, val)
						return true
					}
					if semconvAttrRe.MatchString(val) && !slices.Contains(allowed, val) {
						pos := fset.Position(node.Pos())
						t.Errorf("%s:%d: un-sanctioned bare semconv literal %q; centralise or use generated semconv constants", rel, pos.Line, val)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}

// TestPackageIsolation mirrors the depguard layer boundaries in go test so architecture violations
// fail unit tests even when golangci-lint has not run.
func TestPackageIsolation(t *testing.T) {
	root := repoRoot(t)
	rules := []struct {
		pkgPrefix string
		deny      []string
		reason    string
	}{
		{
			pkgPrefix: "internal/model",
			deny:      []string{modulePrefix + "internal/"},
			reason:    "internal/model must not import other internal packages",
		},
		{
			pkgPrefix: "internal/source/portkey",
			deny:      []string{modulePrefix + "internal/source/langsmith"},
			reason:    "vendor packages must stay isolated from each other",
		},
		{
			pkgPrefix: "internal/source/langsmith",
			deny:      []string{modulePrefix + "internal/source/portkey"},
			reason:    "vendor packages must stay isolated from each other",
		},
		{
			pkgPrefix: "internal/source",
			deny: []string{
				modulePrefix + "internal/app",
				modulePrefix + "internal/selfobs",
				modulePrefix + "internal/schedule",
				modulePrefix + "internal/emit",
				modulePrefix + "internal/checkpoint",
				modulePrefix + "internal/tenancy",
			},
			reason: "internal/source must stay decoupled from runtime/composition packages",
		},
		{
			pkgPrefix: "internal/selfobs",
			deny: []string{
				modulePrefix + "internal/config",
				modulePrefix + "internal/app",
				modulePrefix + "internal/httpx",
				modulePrefix + "internal/emit",
				modulePrefix + "internal/source",
				modulePrefix + "internal/schedule",
			},
			reason: "internal/selfobs must stay decoupled from config and data-plane packages",
		},
		{
			pkgPrefix: "internal/app",
			deny:      []string{modulePrefix + "internal/selfobs"},
			reason:    "internal/app must depend on PipelineTelemetry, not internal/selfobs",
		},
		{
			pkgPrefix: "internal/tenancy",
			deny: []string{
				modulePrefix + "internal/app",
				modulePrefix + "internal/source",
				modulePrefix + "internal/selfobs",
				modulePrefix + "internal/schedule",
				modulePrefix + "internal/emit",
			},
			reason: "internal/tenancy must import internal/config only",
		},
		{
			pkgPrefix: "internal/config/gen/helmgen",
			deny:      []string{modulePrefix + "internal/config"},
			reason:    "helmgen must not import internal/config",
		},
	}

	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relDir := filepath.ToSlash(filepath.Dir(rel))
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, r := range rules {
			if relDir != r.pkgPrefix && !strings.HasPrefix(relDir, r.pkgPrefix+"/") {
				continue
			}
			for _, imp := range f.Imports {
				impPath, uerr := strconv.Unquote(imp.Path.Value)
				if uerr != nil {
					continue
				}
				for _, denied := range r.deny {
					if impPath == denied || strings.HasPrefix(impPath, denied+"/") || (strings.HasSuffix(denied, "/") && strings.HasPrefix(impPath, denied)) {
						t.Errorf("%s imports %s: %s", filepath.ToSlash(rel), impPath, r.reason)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal: %v", err)
	}
}
