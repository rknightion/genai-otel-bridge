// SPDX-License-Identifier: Apache-2.0

package v2

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

type dict = map[string]any

var ref = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)

// Read a single document without reading secret files or the environment.
// In flow maps a bare ${VAR} contains YAML syntax. Protect the braces until
// after parsing, using a prefix guaranteed absent in the supplied document.
func parse(raw []byte, migrate bool) (dict, error) {
	prefix := "bridgeREF"
	for bytes.Contains(raw, []byte(prefix)) {
		prefix += "X"
	}
	protected := ref.ReplaceAllFunc(raw, func(m []byte) []byte { return []byte(prefix + string(m[2:len(m)-1]) + "-end") })
	dec := yaml.NewDecoder(bytes.NewReader(protected))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		if !migrate {
			return nil, nil
		} // let the legacy loader retain its own parse diagnostics
		return nil, errors.New("config: expected a YAML mapping")
	}
	if !migrate && !hasVersion(doc.Content[0]) {
		return nil, nil
	}
	if err := dec.Decode(&yaml.Node{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("config: expected one YAML document")
	}
	refs := regexp.MustCompile(prefix + `([A-Za-z_][A-Za-z0-9_]*)-end`)
	if err := restore(&doc, refs, false); err != nil {
		return nil, err
	}
	var in dict
	if err := doc.Decode(&in); err != nil {
		return nil, errors.New("config: invalid YAML mapping or duplicate key")
	}
	return in, nil
}

func hasVersion(root *yaml.Node) bool {
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "version" {
			return true
		}
	}
	return false
}

func restore(n *yaml.Node, refs *regexp.Regexp, literal bool) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" || n.ShortTag() == "!!merge" {
		return errors.New("config: expand YAML anchors, aliases and merges first")
	}
	if n.Kind == yaml.ScalarNode {
		n.Value = refs.ReplaceAllStringFunc(n.Value, func(s string) string { return "${" + refs.FindStringSubmatch(s)[1] + "}" })
		if literal && (ref.MatchString(n.Value) || strings.HasPrefix(n.Value, "file:")) {
			return errors.New("config: references are forbidden under tenants and defaults")
		}
	}
	for i, c := range n.Content {
		childLiteral := literal
		if n.Kind == yaml.MappingNode {
			if i%2 == 0 {
				if c.ShortTag() != "!!str" || c.Value == "" || refs.MatchString(c.Value) || strings.HasPrefix(c.Value, "file:") {
					return errors.New("config: keys must be non-empty literal strings")
				}
			} else if k := n.Content[i-1].Value; k == "tenants" || k == "defaults" {
				childLiteral = true
			}
		}
		if err := restore(c, refs, childLiteral); err != nil {
			return err
		}
	}
	return nil
}

// Normalise lowers v2 input and returns its diagnostic paths. It leaves
// unversioned input byte-for-byte intact and returns nil paths. Only the
// existing loader resolves secrets and runtime defaults.
func Normalise(raw []byte, p Provider) ([]byte, *DiagnosticPaths, error) {
	in, err := parse(raw, false)
	if err != nil {
		return nil, nil, err
	}
	if in == nil {
		return raw, nil, nil
	}
	_, single := in["sources"]
	_, multi := in["tenants"]
	_, defaults := in["defaults"]
	if multi && !single {
		if _, ok := get(in, "defaults."+p.Name); !ok {
			return nil, nil, fmt.Errorf("config: defaults.%s is required for tenants", p.Name)
		}
	}
	emit, _ := in["emit"].(dict)
	_, product := emit["telemetry"]
	_, self := emit["self"]
	if single == multi || single && (!product || defaults) || multi && (!defaults || product || !self || in["identity"] == nil) {
		return nil, nil, errors.New("config: choose sources with emit.telemetry, or tenants with defaults, identity and emit.self")
	}
	root := catalogue(p)
	out, err := root.convert(in, "config", false)
	if err != nil {
		return nil, nil, err
	}
	encoded, err := yaml.Marshal(out)
	if err != nil {
		return nil, nil, err
	}
	return encoded, diagnosticPaths(root, in, p), nil
}

func get(m dict, path string) (any, bool) {
	head, tail, sub := strings.Cut(path, ".")
	v, ok := m[head]
	if !sub {
		return v, ok
	}
	child, _ := v.(dict)
	return get(child, tail)
}

func put(m dict, path string, v any) {
	head, tail, sub := strings.Cut(path, ".")
	if !sub {
		m[head] = v
		return
	}
	if m[head] == nil {
		m[head] = dict{}
	}
	put(m[head].(dict), tail, v)
}

// Reject unused keys before applying defaults, including empty subtrees,
// unknown keys in disabled blocks and a literal key containing a dot.
func checkKeys(input dict, paths []string, at string) error {
	for _, k := range slices.Sorted(maps.Keys(input)) {
		if strings.Contains(k, ".") {
			return fmt.Errorf("%s: unexpected dotted key", at)
		}
		if slices.Contains(paths, k) {
			continue
		}
		var children []string
		for _, path := range paths {
			if tail, ok := strings.CutPrefix(path, k+"."); ok {
				children = append(children, tail)
			}
		}
		if len(children) == 0 {
			return fmt.Errorf("%s.%s: unknown field", at, k)
		}
		child, ok := input[k].(dict)
		if !ok {
			return fmt.Errorf("%s.%s: expected an object", at, k)
		}
		if err := checkKeys(child, children, at+"."+k); err != nil {
			return err
		}
	}
	return nil
}

func (b *block) convert(in dict, at string, reverse bool) (dict, error) {
	names := slices.Sorted(maps.Keys(b.fields))
	paths := names
	if reverse {
		paths = make([]string, 0, len(names))
		for _, key := range names {
			paths = append(paths, b.fields[key].Legacy)
		}
	}
	if err := checkKeys(in, paths, at); err != nil {
		return nil, err
	}
	if !reverse {
		for _, key := range b.required {
			if _, ok := get(in, key); !ok {
				return nil, fmt.Errorf("%s.%s is required", at, key)
			}
		}
	}
	out := dict{}
	for _, key := range names {
		e := b.fields[key]
		src, dst := key, e.Legacy
		if reverse {
			src, dst = dst, src
		}
		v, present := get(in, src)
		if !present {
			if reverse && e.Kind == "version" {
				out[key] = 2
			}
			if reverse && e.Apply {
				// Missing flags in v1 meant disabled. Preserve that and a
				// disabled block's zero scheduling fields explicitly.
				switch e.Kind {
				case "bool":
					out[key] = false
				case "duration":
					out[key] = "0s"
				case "list":
					out[key] = []string{}
				}
			}
			if !reverse && e.Apply {
				put(out, dst, e.Default)
			}
			continue
		}
		where := at + "." + src
		var err error
		switch {
		case e.child != nil:
			v, err = e.children(v, where, reverse)
			if err != nil {
				return nil, err
			}
		case e.secret && !isReference(v):
			return nil, fmt.Errorf("%s: replace inline credentials with a whole ${ENV} or file: reference", where)
		case reverse:
			v, err = e.fromLegacy(v)
		default:
			v, err = e.scalar(v)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
		if dst != "" {
			put(out, dst, v)
		}
	}
	return out, nil
}

func (e entry) children(value any, at string, reverse bool) (any, error) {
	if e.collection == "array" || reverse && e.collection == "sources" {
		items, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("%s: expected a list", at)
		}
		named := dict{}
		for i, v := range items {
			m, ok := v.(dict)
			if !ok {
				return nil, fmt.Errorf("%s[%d]: expected an object", at, i)
			}
			child, err := e.child.convert(m, fmt.Sprintf("%s[%d]", at, i), reverse)
			if err != nil {
				return nil, err
			}
			items[i] = child
			if e.collection == "sources" {
				// Preserve legacy row order even for interpolated instance names.
				named[fmt.Sprintf("source-%06d", i+1)] = child
			}
		}
		if e.collection == "sources" {
			return named, nil
		}
		return items, nil
	}
	m, ok := value.(dict)
	if !ok {
		return nil, fmt.Errorf("%s: expected an object", at)
	}
	if e.collection == "" {
		return e.child.convert(m, at, reverse)
	}
	if len(m) == 0 {
		return nil, fmt.Errorf("%s: expected at least one named entry", at)
	}
	out := dict{}
	var sources []any
	for _, key := range slices.Sorted(maps.Keys(m)) {
		child, ok := m[key].(dict)
		if !ok {
			return nil, fmt.Errorf("%s.%s: expected an object", at, key)
		}
		row, err := e.child.convert(child, at+"."+key, reverse)
		if err != nil {
			return nil, err
		}
		if e.collection == "sources" {
			if _, exists := row["source_instance"]; !exists {
				row["source_instance"] = key
			}
			sources = append(sources, row)
		} else {
			out[key] = row
		}
	}
	if e.collection == "sources" {
		return sources, nil
	}
	return out, nil
}

func isReference(v any) bool {
	s, ok := v.(string)
	return ok && (s == "" || ref.FindString(s) == s || strings.HasPrefix(s, "file:") && len(s) > 5)
}
