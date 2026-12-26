// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTopLevelCLI(t *testing.T) {
	dir := t.TempDir()
	// Make an accidental config load fail deterministically before any service wiring.
	t.Setenv("GENAI_OTEL_BRIDGE_CONFIG", "[")
	t.Setenv("ECS_CONTAINER_METADATA_URI_V4", "")

	t.Run("rejects-positional-arguments", func(t *testing.T) {
		for _, args := range [][]string{{"confg"}, {"-version", "confg"}} {
			out, errOut, code := invokeBridgeCLI(t, dir, args...)
			if code == 0 || out != "" || !strings.Contains(errOut, "Usage") || strings.Contains(errOut, "load config") {
				t.Errorf("%v: want usage on stderr and non-zero exit without loading config; got exit %d, stdout %q, stderr %q", args, code, out, errOut)
			}
		}
	})

	t.Run("help-lists-config-commands", func(t *testing.T) {
		out, errOut, code := invokeBridgeCLI(t, dir, "--help")
		if code != 0 {
			t.Fatalf("--help: exit %d, stdout %q, stderr %q", code, out, errOut)
		}
		words := strings.Fields(out + "\n" + errOut)
		for _, name := range []string{"validate", "explain", "migrate", "example", "schema"} {
			if !slices.Contains(words, name) {
				t.Errorf("--help is missing config command %q", name)
			}
		}
	})
}

func TestConfigCommandsCLI(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bridge.yaml")
	t.Setenv("OTLP_TOKEN", "sentinel-token-not-printed")
	t.Setenv("PORTKEY_API_KEY", "sentinel-key-not-printed")
	run := func(want int, args ...string) string {
		t.Helper()
		out, errOut, code := invokeBridgeCLI(t, dir, args...)
		if strings.Contains(out+errOut, "sentinel-") {
			t.Fatalf("%v disclosed a credential", args)
		}
		if code != want || want != 0 && (out != "" || errOut == "") {
			t.Fatalf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
		return out
	}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var schema struct {
		Required []string
	}
	if err := json.Unmarshal([]byte(run(0, "config", "schema")), &schema); err != nil || !slices.Contains(schema.Required, "version") {
		t.Fatalf("editor schema must require version: %v", err)
	}
	run(2, "config", "schema", "--tenant", "alpha")
	starter := run(0, "config", "example", "--source", "portkey")
	write(starter)
	want := run(0, "-validate-config", "-config", file)
	if out := run(0, "config", "validate", "--config", file); out != want || !strings.Contains(out, "validate-config: OK") {
		t.Fatalf("new and original validation differ: %q vs %q", out, want)
	}
	out := run(0, "config", "explain", file)
	requireReport(t, out, "analytics enabled", "groups disabled (omitted)", "logs_export enabled", "metadata.mode=all", "unverified")
	if strings.Contains(out, "https://") || strings.Contains(out, "example.com") {
		t.Fatal("explanation includes endpoint details")
	}
	write(validateCfgLiteral)
	run(1, "config", "migrate", file)
	legacy := strings.NewReplacer("sentinel-token-not-printed", "${OTLP_TOKEN}", "sentinel-key-not-printed", "${PORTKEY_API_KEY}").Replace(validateCfgLiteral)
	write(legacy)
	migrated := run(0, "config", "migrate", "--config", file)
	requireReport(t, migrated, "version: 2", "${PORTKEY_API_KEY}", "${OTLP_TOKEN}")
	if after, err := os.ReadFile(file); err != nil || string(after) != legacy {
		t.Fatal("migration changed the input")
	}
	before := run(0, "config", "explain", file)
	requireReport(t, before, "workspace=credential-derived", "logs_export disabled (omitted)")
	write(migrated)
	if after := run(0, "config", "explain", file); before != after {
		t.Fatalf("explanation changed after migration: %q vs %q", before, after)
	}
	// A reference reused in a displayed field must not expose its resolved value.
	write(replaceConfigOnce(t, legacy, "source_instance: portkey-validate-test", "source_instance: prefix-${PORTKEY_API_KEY}"))
	requireReport(t, run(0, "config", "explain", file), "[redacted]")
	write(replaceConfigOnce(t, legacy, "graphs: [requests, cost, tokens, latency, errors]", `graphs: ["${PORTKEY_API_KEY}"]`))
	run(1, "config", "validate", file)
	write(replaceConfigOnce(t, legacy, "emit_workers: 1", "emit_workers: 2"))
	run(1, "config", "validate", file)
	run(1, "config", "explain", file)
}

func TestConfigMetadataIndexWarningCLI(t *testing.T) {
	const typed = `version: 2
ha: {coordinator: lease, checkpoint: configmap}
emit:
  telemetry:
    otlp: {endpoint: "https://otlp.example/otlp", instance_id: "100", token: ${TEST_INDEX_WARNING_TOKEN}}
sources:
  sample:
    type: portkey
    credentials: ${TEST_INDEX_WARNING_KEY}
    logs_export:
      workspace_id: example-workspace
      download: {allowed_hosts: [storage.example]}
      metadata: {index: [fixture-index-field]}
`
	const legacy = validateCfgLiteral + `      logs_export:
        enabled: true
        cadence: 60s
        settings:
          workspace_id: example-workspace
          signed_url_allow_hosts: storage.example
          metadata_indexed_fields: fixture-index-field
`
	t.Setenv("TEST_INDEX_WARNING_KEY", "sentinel-key-not-printed")
	t.Setenv("TEST_INDEX_WARNING_TOKEN", "sentinel-token-not-printed")
	for _, tc := range []struct{ name, body, key, other string }{
		{"v2", typed, "metadata.index", "metadata_indexed_fields"},
		{"v1", legacy, "metadata_indexed_fields", "metadata.index"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "bridge.yaml")
			if err := os.WriteFile(file, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			out, stderr, code := invokeBridgeCLI(t, dir, "config", "validate", file)
			if strings.Contains(out+stderr, "sentinel-") || strings.Contains(stderr, "fixture-index-field") {
				t.Fatal("validation disclosed a credential or the configured index field in the warning")
			}
			if code != 0 || !strings.Contains(out, "validate-config: OK") {
				t.Fatalf("expected successful validation, exit %d: %s", code, stderr)
			}
			const warning = "portkey logs_export: use only low-cardinality "
			if strings.Count(stderr, warning) != 1 || !strings.Contains(stderr, warning+tc.key+",") || strings.Contains(stderr, tc.other) {
				t.Fatalf("expected one warning naming %s, got %q", tc.key, stderr)
			}
		})
	}
}

func TestExplainTenantCLI(t *testing.T) {
	const document = `version: 2
identity: {service_namespace: bridge, deployment_environment: test}
ha: {coordinator: lease, checkpoint: configmap}
emit:
  self:
    otlp: {endpoint: https://self.example.com, instance_id: "100", token: "${TENANT_FIXTURE_SELF_TOKEN}"}
limits: {max_series_per_metric: 321, max_stream_label_keys: 12}
defaults:
  portkey:
    analytics: {}
    groups: {metadata_keys: [division], emit_prompts: false}
    logs_export:
      download: {allowed_hosts: [storage.example.com]}
      metadata:
        mode: named
        index: [division]
        limits: {max_fields: 13, max_value_size: 1KiB}
tenants:
  alpha:
    identity: {service_namespace: alpha, deployment_environment: test}
    destinations:
      regional: {endpoint: https://alpha.example.com, instance_id: "200", token_file: hidden-token}
    targets:
      east:
        type: portkey
        workspace: {name: east-region, id: east-id}
        destination: regional
        credentials: hidden-key
    portkey:
      analytics: {enabled: false}
      groups: {metadata_keys: []}
      logs_export:
        metadata:
          exclude: [private]
          record: [matrix, private]
          trace_id_field: correlation
          index: [private, project-id]
          limits: {max_fields: 5}
  beta:
    identity: {service_namespace: beta, deployment_environment: test}
    destinations:
      central: {endpoint: https://beta.example.com, instance_id: "300", token_file: hidden-token}
    targets:
      west:
        type: portkey
        base_url: https://west.example.com
        workspace: {name: https://west.example.com, id: https://beta.example.com}
        destination: central
        credentials: hidden-key
`
	dir := t.TempDir()
	file := filepath.Join(dir, "tenants.yaml")
	if err := os.WriteFile(file, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := invokeBridgeCLI(t, dir, "config", "explain", file, "--tenant", "alpha")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	requireReport(t, out, `tenant="alpha" target="east" destination="regional" workspace="east-region" workspace_id="east-id"`,
		"max_series_per_metric=321", "analytics disabled (tenant override)", "groups enabled (shared defaults)",
		`dimensions=["ai_model"]`, "metadata_keys=[] (tenant override)", "metadata.mode=named (shared defaults)",
		`metadata.record=["matrix"] (tenant override)`, `metadata.trace_id_field="correlation" (tenant override)`,
		`metadata.index=["project-id"] (tenant override)`, "portkey_meta_project_id", "max_fields=5 (tenant override)",
		"max_value_size=1024B (shared defaults)", "stream_labels=8/12 (4 identity + 4 indexed)")
	for _, hidden := range []string{"example.com", "hidden-", "beta", "west", "division", "portkey_meta_private"} {
		if strings.Contains(out, hidden) {
			t.Fatalf("filtered report contains %q: %s", hidden, out)
		}
	}
	out, errOut, code = invokeBridgeCLI(t, dir, "config", "explain", "--tenant", "beta", file)
	if code != 0 || errOut != "" || strings.Contains(out, "alpha") || strings.Contains(out, "example.com") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	requireReport(t, out, `metadata_keys=["division"] (shared defaults)`, "portkey_meta_division", "max_fields=13 (shared defaults)",
		`workspace="[redacted]" workspace_id="[redacted]"`)
	for _, id := range []string{"absent", ""} {
		if out, errOut, code := invokeBridgeCLI(t, dir, "config", "explain", file, "--tenant", id); code == 0 || out != "" || errOut == "" {
			t.Fatalf("invalid --tenant %q: exit %d, stdout %q, stderr %q", id, code, out, errOut)
		}
	}
}

func requireReport(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in:\n%s", s, got)
		}
	}
}
