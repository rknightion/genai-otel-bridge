// SPDX-License-Identifier: Apache-2.0

package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/coordinate"
	"github.com/rknightion/genai-otel-bridge/internal/emit"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
	"github.com/rknightion/genai-otel-bridge/internal/source/langsmith"
	"github.com/rknightion/genai-otel-bridge/internal/source/portkey"
	"github.com/rknightion/genai-otel-bridge/internal/tenancy"
)

// newRegistry registers every source type: the extension point for a new source. BuildFromPlan builds
// sources from it and knownSourceTypes validates against it, so the two cannot drift.
func newRegistry() *source.Registry {
	reg := source.NewRegistry()
	portkey.Register(reg)
	langsmith.Register(reg)
	if testSourceTypes != nil {
		testSourceTypes(reg)
	}
	return reg
}

// testSourceTypes, when a test in this package sets it, registers extra source types after the built-in
// ones, so an assembly test can build a source no vendor package provides. Production never sets it.
var testSourceTypes func(*source.Registry)

// knownSourceTypes is the source-type registry's known types, so config validation matches what the
// running binary would accept.
func knownSourceTypes() map[string]struct{} {
	return newRegistry().Known()
}

// ValidateConfig runs the same semantic validation as Build (cfg.Validate against the registered source
// types, including the cleartext-credential gate for every OTLP endpoint). cmd calls it before it builds
// any exporter, so a rejected config never sends a request; Build still validates on its own. It lives
// here, not in app.go, to keep the composition root untouched.
func ValidateConfig(cfg *config.Config) error {
	if err := cfg.Validate(knownSourceTypes()); err != nil {
		return fmt.Errorf("config invalid: %w", err)
	}
	return nil
}

// ValidateConfigFile loads and validates a config file the same way the binary does (schema/known-fields
// + secret substitution + semantic Validate against the registered source types) WITHOUT requiring real
// secrets: any `${ENV}` ref that is unset gets a placeholder so an overlay full of injected refs can be
// checked in CI. Endpoints/URLs get an https placeholder to satisfy the endpoint gate; everything else
// gets a non-empty token. Then it resolves the plan and runs the same assembly as startup with inert
// dependencies (no-op checkpoint, emitter and coordinator; no network). For tenant rows it supplies
// placeholder credentials directly, so no tenant secret files are read and no rows are skipped by the
// duplicate-key check. Only a file is checked, not the inline GENAI_OTEL_BRIDGE_CONFIG form. On success
// it returns the original resolved plan's table and hash (neither holds a secret); otherwise only the error.
// The hash of a config with an unset ${ENV} ref covers its placeholder, so it matches a running
// leader's only when CI has the same environment.
func ValidateConfigFile(path string) (table, hash string, err error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: operator-configured config file path.
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", path, err)
	}
	v, err := validateConfig(raw)
	if err != nil {
		return "", "", err
	}
	return v.plan.Table(), v.plan.Hash(), nil
}

// ValidateConfigBytes runs the same offline checks as ValidateConfigFile and
// returns the resolved config so migration can compare both representations.
func ValidateConfigBytes(raw []byte) (*config.Config, error) {
	v, err := validateConfig(raw)
	if err != nil {
		return nil, err
	}
	return v.cfg, nil
}

type validatedConfig struct {
	cfg  *config.Config
	plan tenancy.Plan
	app  *App
}

func validateConfig(raw []byte) (*validatedConfig, error) {
	cfg, diagnostics, err := loadForValidation(raw)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(knownSourceTypes()); err != nil {
		return nil, diagnostics.Report(err)
	}
	plan, err := tenancy.Resolve(cfg)
	if err != nil {
		return nil, diagnostics.Report(err)
	}
	// Constructors only build clients. Neither Collect nor a scope assertion runs during assembly.
	a, err := BuildFromPlan(context.Background(), cfg, planForValidation(plan), inertCheckpointer{}, coordinate.Noop{}, inertEmitterFactory, noopTelemetryFactory, Options{Diagnostics: diagnostics})
	if err != nil {
		return nil, diagnostics.Report(err)
	}
	return &validatedConfig{cfg, plan, a}, nil
}

// RedactConfigError removes cfg's connection values from err's text. Config checks and constructors
// can quote a resolved value, including a credential used accidentally in another field, so both
// -validate-config and start-up pass their errors through here before printing them.
func RedactConfigError(cfg *config.Config, err error) error {
	return errors.New(redactConnectionValues(err.Error(), cfg))
}

// A reference can be reused in an otherwise printable field, even embedded
// in a source name. Match the escaped form printed by %q, longest first.
func redactConnectionValues(report string, cfg *config.Config) string {
	telemetry, push := cfg.Emit.Telemetry.OTLP, cfg.Selfobs.Profiling.Push
	secrets := []string{telemetry.Token, telemetry.Endpoint, push.Token, push.Endpoint, cfg.HA.DynamoDB.Endpoint}
	if cfg.Emit.Self != nil {
		secrets = append(secrets, cfg.Emit.Self.OTLP.Token, cfg.Emit.Self.OTLP.Endpoint)
	}
	for _, sc := range cfg.Sources {
		secrets = append(secrets, sc.Auth.Value, sc.BaseURL)
	}
	for _, tenant := range cfg.Tenants {
		for _, target := range tenant.Targets {
			secrets = append(secrets, target.Source.BaseURL)
		}
		for _, dest := range tenant.Destinations {
			secrets = append(secrets, dest.OTLP.Endpoint)
		}
	}
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		needle := strconv.Quote(secret)
		if len(secret) > 3 { // Short placeholders such as "x" only match whole values.
			needle = needle[1 : len(needle)-1]
		}
		report = strings.ReplaceAll(report, needle, "[redacted]")
	}
	return report
}

func loadForValidation(raw []byte) (*config.Config, ConfigDiagnostics, error) {
	// Placeholder any unset ${VAR} (scan raw text — refs can appear anywhere, even in comments, which
	// config.Load also resolves). Never clobber a real value the caller has set. [#112] Classify a var
	// by the KEY it is assigned to, not just its name: an endpoint/url/base_url field parameterised by a
	// generically-named env ref (e.g. `endpoint: ${OTLP_GATEWAY}`) still needs an https placeholder or
	// the endpoint gate false-FAILs a valid overlay. (Duration/numeric fields parameterised by an unset
	// ref still can't be meaningfully validated — the "x" placeholder fails ParseDuration; set those in
	// CI env or don't env-parameterise them. The failure direction stays safe: false-FAIL, never
	// false-PASS. Documented on this function.)
	urlKey := regexp.MustCompile(`(?m)(?:^|[{,])\s*(?:-\s*)?([A-Za-z0-9_]+)\s*:\s*["']?\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	urlVars := map[string]bool{}
	for _, m := range urlKey.FindAllStringSubmatch(string(raw), -1) {
		if k := strings.ToLower(m[1]); k == "endpoint" || k == "url" || k == "base_url" {
			urlVars[m[2]] = true
		}
	}
	return loadConfig(raw, func(name string) string {
		if v := os.Getenv(name); v != "" {
			return v
		}
		if urlVars[name] || strings.Contains(name, "ENDPOINT") || strings.Contains(name, "URL") || strings.Contains(name, "GATEWAY") {
			return "https://placeholder.example"
		}
		return "x"
	})
}

// planForValidation fills in placeholders without going through readPlanSecrets' file and key checks.
// A fake SecretReader would still compare fabricated API keys and could skip building an entire tenant
// (for example, if two targets name the same key file), masking its real assembly errors.
func planForValidation(plan tenancy.Plan) tenancy.Plan {
	if !plan.TenantShape {
		return plan
	}
	plan.Rows = slices.Clone(plan.Rows)
	for i := range plan.Rows {
		row := &plan.Rows[i]
		row.Source.Auth.Value, row.Destination.Token = "placeholder", "placeholder"
		row.AuthValueFile, row.TokenFile = "", ""
	}
	return plan
}

// inertCheckpointer and inertEmitter let ValidateConfigFile run BuildFromPlan without any store or backend.
type inertCheckpointer struct{}

func (inertCheckpointer) Load(context.Context, model.CheckpointKey) (model.Watermark, error) {
	return model.Watermark{}, nil
}

func (inertCheckpointer) Save(context.Context, model.CheckpointKey, model.Watermark) error {
	return nil
}

type inertEmitter struct{}

func (inertEmitter) Emit(context.Context, model.Batch) error { return nil }

// inertEmitterFactory and noopTelemetryFactory are the factories ValidateConfigFile hands BuildFromPlan: no
// emitter reaches a backend and no self-telemetry is recorded.
func inertEmitterFactory(EmitterSpec, PipelineTelemetry) emit.Emitter { return inertEmitter{} }

func noopTelemetryFactory(string, string) PipelineTelemetry { return noopTelemetry{} }
