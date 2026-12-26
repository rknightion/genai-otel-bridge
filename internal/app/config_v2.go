// SPDX-License-Identifier: Apache-2.0

package app

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	v2 "github.com/rknightion/genai-otel-bridge/internal/config/v2"
	"github.com/rknightion/genai-otel-bridge/internal/source/portkey"
)

// ConfigDiagnostics retains the input schema for startup and offline messages.
// It is separate from runtime settings, which are compared during migration.
type ConfigDiagnostics struct {
	cfg   *config.Config
	paths *v2.DiagnosticPaths
}

// Report names fields in the input schema without exposing resolved secrets.
func (d ConfigDiagnostics) Report(err error) error {
	safe := RedactConfigError(d.cfg, err)
	if d.paths == nil {
		return safe
	}
	instances := make([]string, len(d.cfg.Sources))
	for i, source := range d.cfg.Sources {
		instances[i] = source.SourceInstance
	}
	// Translate only after removing resolved secrets. Redact once more
	// because formatting can reintroduce a source map key from the YAML.
	return RedactConfigError(d.cfg, errors.New(d.paths.Translate(safe.Error(), instances)))
}

// warning translates static messages only. Sources must not pass user values.
func (d ConfigDiagnostics) warning(message string) string {
	return d.paths.Translate(message, nil)
}

// LoadConfig loads a file and returns its diagnostics alongside its runtime config.
func LoadConfig(path string) (*config.Config, ConfigDiagnostics, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: operator-selected config path.
	if err != nil {
		return nil, ConfigDiagnostics{}, fmt.Errorf("read %s: %w", path, err)
	}
	return LoadConfigBytes(raw)
}

// LoadConfigBytes is LoadConfig for an inline document.
func LoadConfigBytes(raw []byte) (*config.Config, ConfigDiagnostics, error) {
	return loadConfig(raw, os.Getenv)
}

func loadConfig(raw []byte, getenv func(string) string) (*config.Config, ConfigDiagnostics, error) {
	legacy, paths, err := v2.Normalise(raw, portkey.ConfigV2())
	if err != nil {
		return nil, ConfigDiagnostics{}, err
	}
	cfg, err := config.LoadBytesWithEnv(legacy, getenv)
	if err != nil {
		if paths != nil {
			err = errors.New(paths.Translate(err.Error(), nil))
		}
		return nil, ConfigDiagnostics{}, err
	}
	return cfg, ConfigDiagnostics{cfg, paths}, nil
}

func ConfigSchema() []byte { return v2.Schema(portkey.ConfigV2(), false) }

func ConfigExample(source string) ([]byte, error) {
	if source != portkey.ConfigV2().Name {
		return nil, errors.New("unknown source for configuration v2")
	}
	return portkey.StarterV2(), nil
}

// MigrateConfig releases no bytes until both configurations pass the same
// offline startup checks. A plan hash alone omits settings and timings.
func MigrateConfig(raw []byte) ([]byte, error) {
	m, err := v2.PrepareMigration(raw, portkey.ConfigV2())
	if err != nil {
		return nil, err
	}
	before, err := ValidateConfigBytes(m.Before)
	if err != nil {
		return nil, errors.New("cannot assemble legacy configuration offline, check the input with config validate")
	}
	after, err := ValidateConfigBytes(m.After)
	if err != nil {
		return nil, errors.New("cannot assemble the converted configuration offline, keep the original")
	}
	normaliseLegacyLists(before, portkey.ConfigV2())
	if !reflect.DeepEqual(before, after) {
		return nil, errors.New("migration would change resolved configuration, keep the original")
	}
	return m.YAML, nil
}

// Portkey trims each CSV element before using it. A space after the comma
// therefore disappears when a native list is written back to a setting.
// Compare only those fields in canonical form. Keep every other byte exact.
func normaliseLegacyLists(cfg *config.Config, p v2.Provider) {
	trim := func(name string, settings map[string]string) {
		for _, f := range p.Loops[name] {
			key, isSetting := strings.CutPrefix(f.Legacy, "settings.")
			s, ok := settings[key]
			if !isSetting || f.Kind != "list" || !ok {
				continue
			}
			items := strings.Split(s, ",")
			for i := range items {
				items[i] = strings.TrimSpace(items[i])
			}
			settings[key] = strings.Join(items, ",")
		}
	}
	for _, source := range cfg.Sources {
		for name, l := range source.Loops {
			trim(name, l.Settings)
		}
	}
	for name, l := range cfg.Defaults[p.Name].Loops {
		trim(name, l.Settings)
	}
	for _, tenant := range cfg.Tenants {
		for name, l := range tenant.Overrides[p.Name].Loops {
			trim(name, l.Settings)
		}
	}
}
