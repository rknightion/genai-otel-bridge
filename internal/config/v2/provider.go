// SPDX-License-Identifier: Apache-2.0

// Package v2 describes the typed configuration format and converts it to the
// existing runtime configuration. Source packages own their field catalogues.
package v2

// Provider supplies connection defaults and each collection block's settings.
type Provider struct {
	Name, BaseURL, AuthHeader string
	Loops                     map[string][]Field
}

// Field maps a public dotted path to a runtime path within one collection
// block. Only Apply defaults are materialised. Other defaults are hints for
// editors and live in the source's existing constructor.
type Field struct {
	Path, Legacy, Kind, Description string
	Default                         any
	Apply, StandaloneOnly           bool
	Min, Max                        int
	Enum                            []string
}
