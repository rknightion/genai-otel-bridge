// SPDX-License-Identifier: Apache-2.0

// Command listsettings prints every key of the unversioned config, one a line, from the yaml tags of
// config.Config. The docs check in CI compares the output with docs/config-reference.md, both ways.
package main

import (
	"os"
	"reflect"
	"strings"

	"github.com/rknightion/genai-otel-bridge/internal/config"
)

// sameAs holds the paths whose keys the reference documents once, under another path, so only the
// path itself is printed.
var sameAs = map[string]string{
	"emit.self.otlp":                       "emit.self.otlp.*",
	"defaults.<type>.loops.<loop>":         "defaults.<type>.loops.<loop>",
	"tenants.<id>.targets.<name>.identity": "tenants.<id>.targets.<name>.identity",
}

// mapKeys names the key of each config map, by its path.
var mapKeys = map[string]string{
	"sources[].loops":                     "<name>",
	"tenants":                             "<id>",
	"tenants.<id>.destinations":           "<name>",
	"tenants.<id>.targets":                "<name>",
	"tenants.<id>.overrides":              "<type>",
	"tenants.<id>.overrides.<type>.loops": "<loop>",
	"defaults":                            "<type>",
	"defaults.<type>.loops":               "<loop>",
}

func main() {
	keys := walk(nil, reflect.TypeFor[config.Config](), "")
	if _, err := os.Stdout.WriteString(strings.Join(keys, "\n") + "\n"); err != nil {
		os.Exit(1)
	}
}

func walk(keys []string, t reflect.Type, path string) []string {
	if name, ok := sameAs[path]; ok {
		return append(keys, name)
	}
	switch {
	case t.Kind() == reflect.Pointer:
		return walk(keys, t.Elem(), path)
	case t.Kind() == reflect.Struct:
		for f := range t.Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if !f.IsExported() || name == "-" {
				continue
			}
			if path != "" {
				name = path + "." + name
			}
			keys = walk(keys, f.Type, name)
		}
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Struct:
		return walk(keys, t.Elem(), path+"[]")
	case t.Kind() == reflect.Map && t.Elem().Kind() == reflect.Struct:
		key, ok := mapKeys[path]
		if !ok {
			panic("listsettings: no key name for the map at " + path)
		}
		return walk(keys, t.Elem(), path+"."+key)
	default:
		return append(keys, path)
	}
	return keys
}
