// SPDX-License-Identifier: Apache-2.0

package v2

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// DiagnosticPaths translates diagnostics from the lowered configuration.
// It contains only key names and catalogue entries, never connection values.
type DiagnosticPaths struct {
	paths   map[string]string
	loops   map[string]loopDiagnostic
	sources []string
	vendor  Provider
}

type loopDiagnostic struct {
	path   string
	fields map[string]entry
}

func diagnosticPaths(root *block, input dict, p Provider) *DiagnosticPaths {
	d := &DiagnosticPaths{paths: map[string]string{}, loops: map[string]loopDiagnostic{}, vendor: p}
	d.collect(root, input, "", "")
	return d
}

func fieldPath(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

func (d *DiagnosticPaths) collect(b *block, input dict, legacy, typed string) {
	for key, e := range b.fields {
		if e.Legacy == "" {
			continue
		}
		from, to := fieldPath(legacy, e.Legacy), fieldPath(typed, key)
		if from != to {
			d.paths[from] = to
		}
		if e.child == nil {
			continue
		}
		if group, _, ok := strings.Cut(e.Legacy, "."); ok && group == "loops" {
			d.loops[from] = loopDiagnostic{to, e.child.fields}
			d.paths[fieldPath(legacy, group)] = typed
		}
		value, _ := get(input, key)
		child, _ := value.(dict)
		switch e.collection {
		case "sources":
			// The converter writes sources in this order. Keep the YAML map key,
			// which need not match the resolved checkpoint namespace.
			d.sources = slices.Sorted(maps.Keys(child))
			for i, name := range d.sources {
				item, _ := child[name].(dict)
				d.collect(e.child, item, from+"["+strconv.Itoa(i)+"]", namedPath(to, name))
			}
		case "map":
			for name, value := range child {
				item, _ := value.(dict)
				d.collect(e.child, item, fieldPath(from, name), namedPath(to, name))
			}
		case "":
			d.collect(e.child, child, from, to)
		}
	}
}

var simpleName = regexp.MustCompile(`^[\w-]+$`)

func namedPath(prefix, name string) string {
	if simpleName.MatchString(name) {
		return fieldPath(prefix, name)
	}
	return prefix + "[" + strconv.Quote(name) + "]"
}

// Quoted values are data, not field paths. Match whole path tokens, not a
// substring of a name, URL or a longer field with a shared prefix.
var diagnosticToken = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[\w.<>/\[\]-]+`)

// Translate rewrites catalogue field references in an already redacted
// diagnostic. instances lists the resolved source_instance values in order.
func (d *DiagnosticPaths) Translate(report string, instances []string) string {
	if d == nil {
		return report
	}
	aliases := d.aliases()
	loops := maps.Clone(d.loops)
	for i, instance := range instances {
		for name := range d.vendor.Loops {
			if loop, ok := loops["sources["+strconv.Itoa(i)+"].loops."+name]; ok {
				loops[instance+"/"+name] = loop
			}
		}
	}
	lines := strings.Split(report, "\n")
	for i, line := range lines {
		// validateLoop prints a block followed by a relative key (or a
		// constraint naming several keys). Qualify the first key only.
		body := strings.TrimPrefix(line, "config invalid: ")
		if block, detail, ok := strings.Cut(body, ": "); ok {
			if loop, found := loops[block]; found {
				linePrefix := line[:len(line)-len(body)]
				key, rest, _ := strings.Cut(detail, " ")
				if typedKey, found := loop.field(key); found {
					lines[i] = linePrefix + fieldPath(loop.path, typedKey) + " " + diagnosticToken.ReplaceAllStringFunc(rest, loop.replace)
					continue
				}
			}
		}
		// Constructors tend to print a collection name followed by bare
		// setting keys. Keep the translation in that collection's context.
		var vendorLoop loopDiagnostic
		for name, fields := range d.vendor.Loops {
			if strings.Contains(line, d.vendor.Name+" "+name+": ") || strings.Contains(line, d.vendor.Name+": "+name+" loop ") {
				vendorLoop.fields = make(map[string]entry, len(fields))
				for _, f := range fields {
					vendorLoop.fields[f.Path] = entry{Field: f}
				}
				break
			}
		}
		lines[i] = diagnosticToken.ReplaceAllStringFunc(line, func(token string) string {
			// Keep sentence punctuation outside the key.
			key := strings.TrimRight(token, ".")
			if path, ok := d.paths[key]; ok {
				return path + token[len(key):]
			}
			if path, ok := aliases[key]; ok {
				return path + token[len(key):]
			}
			return vendorLoop.replace(token)
		})
	}
	return strings.Join(lines, "\n")
}

func (l loopDiagnostic) field(key string) (string, bool) {
	for name, e := range l.fields {
		if key == e.Legacy || key == strings.TrimPrefix(e.Legacy, "settings.") {
			return name, true
		}
	}
	return "", false
}

func (l loopDiagnostic) replace(token string) string {
	if name, ok := l.field(token); ok {
		return name
	}
	return token
}

// Some validators refer to fields without an enclosing source or target
// path. Derive those block-relative aliases from the same catalogue.
func (d *DiagnosticPaths) aliases() map[string]string {
	aliases := map[string]string{}
	for _, e := range connection(d.vendor, false).fields {
		if strings.Contains(e.Legacy, ".") && e.child == nil && e.Legacy != e.Path {
			aliases[e.Legacy] = e.Path
		}
	}
	for _, e := range connection(d.vendor, true).fields {
		if e.child != nil && e.Legacy != e.Path {
			for _, child := range e.child.fields {
				aliases[fieldPath(e.Legacy, child.Legacy)] = fieldPath(e.Path, child.Path)
			}
		}
	}
	for _, fields := range d.vendor.Loops {
		for _, f := range fields {
			if strings.Contains(f.Legacy, ".") && f.Legacy != f.Path {
				if existing, found := aliases[f.Legacy]; found && existing != f.Path {
					aliases[f.Legacy] = f.Legacy // ambiguous outside its loop
				} else {
					aliases[f.Legacy] = f.Path
				}
			}
		}
	}
	return aliases
}
