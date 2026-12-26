// SPDX-License-Identifier: Apache-2.0

package v2

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Migration includes inert copies of both runtime documents. The caller must
// assemble and compare them before releasing YAML to the operator.
type Migration struct {
	YAML, Before, After []byte
}

func PrepareMigration(raw []byte, p Provider) (Migration, error) {
	in, err := parse(raw, true)
	if err != nil {
		return Migration{}, err
	}
	if _, ok := in["version"]; ok {
		return Migration{}, errors.New("config migrate expects an unversioned configuration")
	}
	out, err := catalogue(p).convert(in, "config", true)
	if err != nil {
		return Migration{}, err
	}
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(out); err != nil {
		return Migration{}, errors.New("could not encode migrated configuration")
	}
	legacy, _, err := Normalise(buf.Bytes(), p)
	if err != nil {
		return Migration{}, fmt.Errorf("cannot represent this configuration in v2: %w", err)
	}
	before, err := preview(raw)
	if err != nil {
		return Migration{}, err
	}
	after, err := preview(legacy)
	if err != nil {
		return Migration{}, err
	}
	return Migration{YAML: buf.Bytes(), Before: before, After: after}, nil
}

// Work from the original scalar nodes, so a numeric-looking string which
// changed spelling during conversion (for example an ID) fails comparison.
// A distinct stand-in for each reference also detects changed bindings.
func preview(raw []byte) ([]byte, error) {
	var doc yaml.Node
	safe := ref.ReplaceAllFunc(raw, func(s []byte) []byte { return []byte(standIn(string(s))) })
	if err := yaml.Unmarshal(safe, &doc); err != nil {
		return nil, errors.New("cannot check the migration input")
	}
	maskFiles(&doc, "")
	result, err := yaml.Marshal(&doc)
	if err != nil || ref.Match(result) {
		return nil, errors.New("cannot check the migration references")
	}
	return result, nil
}

func standIn(s string) string {
	return fmt.Sprintf("bridgeplaceholder%x", sha256.Sum256([]byte(s)))[:32]
}

func maskFiles(node *yaml.Node, key string) {
	if node.Kind == yaml.ScalarNode {
		if strings.HasPrefix(node.Value, "file:") {
			node.Value = standIn(node.Value)
		}
		if (key == "endpoint" || key == "base_url") && strings.HasPrefix(node.Value, "bridgeplaceholder") {
			node.Value = "https://" + node.Value + ".example.com"
		}
	}
	for i, c := range node.Content {
		name := ""
		if node.Kind == yaml.MappingNode && i%2 == 1 {
			name = node.Content[i-1].Value
		}
		maskFiles(c, name)
	}
}
