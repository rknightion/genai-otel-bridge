// SPDX-License-Identifier: Apache-2.0

package v2

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// Schema generates both editor documents from exactly the catalogue used at
// load time. The chart also accepts its existing unversioned config values.
func Schema(p Provider, helm bool) []byte {
	s := catalogue(p).schema()
	s["title"] = "Bridge configuration v2"
	s["oneOf"] = []dict{
		{"required": []string{"sources"}, "not": dict{"anyOf": []dict{{"required": []string{"tenants"}}, {"required": []string{"defaults"}}}},
			"properties": dict{"emit": dict{"required": []string{"telemetry"}}}},
		{"required": []string{"tenants", "defaults", "identity"}, "not": dict{"required": []string{"sources"}},
			"properties": dict{"defaults": dict{"required": []string{p.Name}}, "emit": dict{"required": []string{"self"}, "not": dict{"required": []string{"telemetry"}}}}},
	}
	if helm {
		s = dict{"title": "Bridge Helm values", "type": "object", "properties": dict{
			"configV2": s,
			"version":  dict{"not": dict{"enum": []int{2}}},
			"config":   dict{"not": dict{"required": []string{"version"}}},
		},
			"if": dict{"required": []string{"configV2"}}, "then": dict{"properties": dict{"configOverride": dict{"enum": []string{""}}}}}
	}
	s["$schema"] = "http://json-schema.org/draft-07/schema#"
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		panic(err)
	} // The catalogue is static, with no input from a config file.
	return append(raw, '\n')
}

func schemaObject() dict {
	return dict{"type": "object", "properties": dict{}, "additionalProperties": false}
}

func (b *block) schema() dict {
	root := schemaObject()
	for _, path := range slices.Sorted(maps.Keys(b.fields)) {
		node := root
		parts := strings.Split(path, ".")
		for i, key := range parts {
			props := node["properties"].(dict)
			if i == len(parts)-1 {
				props[key] = b.fields[path].schema()
				break
			}
			if props[key] == nil {
				props[key] = schemaObject()
			}
			node = props[key].(dict)
		}
	}
	for _, path := range b.required {
		node := root
		for _, key := range strings.Split(path, ".") {
			names, _ := node["required"].([]string)
			if !slices.Contains(names, key) {
				node["required"] = append(names, key)
			}
			node = node["properties"].(dict)[key].(dict)
		}
	}
	return root
}

func (e entry) schema() dict {
	if e.child != nil {
		child := e.child.schema()
		switch e.collection {
		case "map", "sources":
			return dict{"type": "object", "additionalProperties": child, "minProperties": 1, "propertyNames": dict{"minLength": 1}}
		case "array":
			return dict{"type": "array", "items": child}
		default:
			return child
		}
	}
	s := dict{"type": "string"}
	switch e.Kind {
	case "version":
		s = dict{"type": "integer", "enum": []int{2}}
	case "int", "bytes":
		s = dict{"type": "integer", "minimum": e.Min}
		if e.Max != 0 {
			s["maximum"] = e.Max
		}
		if e.Kind == "bytes" {
			s = dict{"oneOf": []dict{s, {"type": "string", "pattern": sizePattern}}}
		}
	case "number":
		s = dict{"type": "number", "minimum": 0}
	case "bool":
		s = dict{"type": "boolean"}
	case "duration":
		s["pattern"] = `^(0|(([0-9]+(\.[0-9]*)?|\.[0-9]+)(ns|us|µs|μs|ms|s|m|h))+)$`
	case "list":
		item := dict{"type": "string", "minLength": 1}
		if len(e.Enum) > 0 {
			item["enum"] = e.Enum
		}
		if strings.HasPrefix(e.Legacy, "settings.") {
			item["pattern"] = `^[^,]+$`
		}
		s = dict{"type": "array", "items": item}
	case "string":
		if len(e.Enum) > 0 {
			s["enum"] = e.Enum
		}
		if e.secret {
			s["pattern"] = `^(\$\{[A-Za-z_][A-Za-z0-9_]*\}|file:.+|)$`
		}
	}
	if e.Default != nil {
		s["default"] = e.Default
	}
	if e.Description != "" {
		s["description"] = e.Description
	}
	return s
}
