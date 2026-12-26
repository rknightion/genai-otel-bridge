// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/tenancy"
)

const typedSource = `version: 2
ha: {coordinator: lease, checkpoint: configmap}
emit:
  telemetry:
    otlp: {endpoint: "https://example.com", instance_id: "0001", token: ${TEST_TOK}}
limits:
  max_series_per_metric: 42
  max_stream_label_keys: 13
fields: {allow_label_keys: [region]}
queue: {max_batch_bytes: 2MiB}
sources:
  sample:
    type: portkey
    credentials: ${TEST_PK}
    groups:
      metadata_keys: [team, region]
      emit_cost: false
`

func TestTypedConfigStartup(t *testing.T) {
	t.Setenv("TEST_PK", "a: #value\nsecond line")
	t.Setenv("TEST_TOK", "x: [1, 2]")
	cfg, _, err := LoadConfigBytes([]byte(typedSource))
	if err != nil {
		t.Fatal(err)
	}
	fileCfg, _, err := LoadConfig(writeCfg(t, typedSource))
	if err != nil || !reflect.DeepEqual(cfg, fileCfg) {
		t.Fatalf("file and inline config disagree: %v", err)
	}
	sc := cfg.Sources[0]
	if sc.SourceInstance != "sample" || sc.Auth.Value != "a: #value\nsecond line" || cfg.Emit.Telemetry.OTLP.Token != "x: [1, 2]" {
		t.Fatal("source key or scalar substitution changed")
	}
	if cfg.Governance.PerMetricCardinalityBudget != 42 || cfg.Governance.MaxStreamLabelKeys != 13 ||
		!reflect.DeepEqual(cfg.Governance.AllowLabelKeys, []string{"region"}) || cfg.Queue.MaxBatchBytes != 2<<20 {
		t.Fatal("resource limits or field policy lost during translation")
	}
	if _, err := ValidateConfigBytes([]byte(typedSource)); err != nil {
		t.Fatal(err)
	}
}

func TestExplainSharedLimits(t *testing.T) {
	for _, tc := range []struct{ interval, slots, wantInterval, wantSlots string }{
		{"", "", "750ms", "32"},
		{"125ms", "7", "125ms", "7"},
		{"0s", "0", "0s", "32"},
	} {
		raw := typedSource
		if tc.interval != "" {
			raw = strings.Replace(raw, "checkpoint: configmap", "checkpoint: configmap, checkpoint_batch_interval: "+tc.interval, 1)
			raw = strings.Replace(raw, "limits:", "limits:\n  max_concurrent_downloads: "+tc.slots, 1)
		}
		out, err := ExplainConfig([]byte(raw), "")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "checkpoint_batch_interval="+tc.wantInterval+"\n") ||
			!strings.Contains(string(out), "max_concurrent_downloads="+tc.wantSlots+"\n") {
			t.Fatalf("expected interval %s and limit %s, got %s", tc.wantInterval, tc.wantSlots, out)
		}
	}
}

func TestTypedConfigRefusesAmbiguity(t *testing.T) {
	for _, tc := range []struct{ old, replacement, want string }{
		{"version: 2", "version: 3", "version"},
		{"version: 2", "version: 2\nversion: 2", "duplicate"},
		{"version: 2", "version: 2\ngovernance: {}", "governance"},
		{"emit_cost: false", "emit_cost: \"false\"", "emit_cost"},
		{"emit_cost: false", "enabled: false\n      max_gropus: 4", "max_gropus"},
		{"emit_cost: false", "max_groups: \"4\"", "max_groups"},
		{"emit_cost: false", "interval: -1m", "interval"},
		{"checkpoint: configmap", "checkpoint: configmap, checkpoint_batch_interval: -1ms", "checkpoint_batch_interval"},
		{"limits:", "limits:\n  max_concurrent_downloads: -1", "max_concurrent_downloads"},
		{"[team, region]", "team,region", "metadata_keys"},
		{"[team, region]", `["team,region"]`, "metadata_keys"},
		{"groups:", "groups: &copy", "anchors"},
		{"2MiB", "999999999999999999GiB", "max_batch_bytes"},
		{"2MiB", "0.5B", "max_batch_bytes"},
		{"${TEST_PK}", "inline-sensitive-value", "credentials"},
		{"portkey", "other", "type"},
		{"version: 2", "version: 2\ntenants: {}", "choose"},
		{"emit_cost: false", "emit_cost: false\n---\nversion: 2", "one YAML"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			raw := strings.Replace(typedSource, tc.old, tc.replacement, 1)
			_, _, err := LoadConfigBytes([]byte(raw))
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "inline-sensitive-value") {
				t.Fatalf("want rejection naming %s, got %v", tc.want, err)
			}
		})
	}
}

func TestConfigValidationFieldNames(t *testing.T) {
	const badTenant = `version: 2
identity: {service_namespace: bridge, deployment_environment: test}
ha: {coordinator: lease, checkpoint: configmap}
emit:
  self:
    otlp: {endpoint: "https://self.example", instance_id: "123", token: ${TEST_TOK}}
defaults:
  portkey:
    analytics: {interval: 1s, window: 1m, settle_delay: 10m}
tenants:
  sample:
    identity: {service_namespace: sample, deployment_environment: test}
    destinations:
      main: {endpoint: "http://private.example", instance_id: "456", token_file: dest-token}
    targets:
      prod:
        type: portkey
        credentials: prod-key
        workspace: {name: example-workspace, id: ""}
        destination: main
`
	standalone := strings.Replace(typedSource, "    groups:", "    source_instance: checkpoint-name\n    groups:\n      interval: 1s", 1)
	legacy := strings.NewReplacer("emit_workers: 1", "emit_workers: 2", "cadence: 60s", "cadence: 1s", "window: 50m", "window: 1h").Replace(validCfg)
	t.Setenv("TEST_ENDPOINT", "https://example.com")
	for _, tc := range []struct {
		name, body string
		want, omit []string
	}{
		{"tenant", badTenant, []string{"defaults.portkey.analytics.interval", "defaults.portkey.analytics.window", "settle_delay", "tenants.sample.targets.prod.workspace.id", "tenants.sample.destinations.main.endpoint", "[redacted]"}, []string{".loops.", "cadence", ".scope.", "main.otlp.", "private.example"}},
		{"standalone", standalone, []string{"sources.sample.groups.interval"}, []string{"cadence"}},
		{"legacy", legacy, []string{"queue.emit_workers", "portkey-test/analytics: cadence", "would flip bucket granularity"}, []string{".interval"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := ValidateConfigFile(writeCfg(t, tc.body))
			if err == nil {
				t.Fatal("expected config validation to fail")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("missing %q in validation error: %v", want, err)
				}
			}
			for _, omit := range append(tc.omit, "C3", "H5", "M3") {
				if strings.Contains(err.Error(), omit) {
					t.Errorf("unexpected %q in validation error: %v", omit, err)
				}
			}
		})
	}
}

func TestMigratePreservesConfigAndPlan(t *testing.T) {
	tenants, err := os.ReadFile("../config/testdata/tenants.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Add a shared grouping and a tenant clearing it. Explicit false and
	// empty settings have distinct effects from omitted settings.
	shared := strings.Replace(string(tenants), "tenants:", `        settings:
          metadata_keys: "team,region"
tenants:`, 1)
	shared = strings.Replace(shared, "  team-a:", `  team-a:
    overrides:
      portkey:
        loops:
          groups:
            settings:
              metadata_keys: ""
              emit_cost: "false"`, 1)
	for name, body := range map[string]string{
		"standalone": strings.Replace(validCfg, "portkey-test", "portkey-${TEST_ENV}", 1),
		"tenant":     shared,
		"shared limits": strings.Replace(validCfg, "  checkpoint: configmap",
			"  checkpoint: configmap\n  checkpoint_batch_interval: 0s\ngovernance:\n  max_concurrent_downloads: 9", 1),
		"logs": validCfg + `      logs_export:
        enabled: true
        cadence: 60s
        settings:
          workspace_id: example
          signed_url_allow_hosts: downloads.example.com
          metadata_mode: named
          metadata_indexed_fields: team
          metadata_max_value_bytes: "440"
`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TEST_PK", "synthetic-key")
			t.Setenv("TEST_TOK", "synthetic-token")
			t.Setenv("TEST_ENV", "test")
			t.Setenv("TEST_ENDPOINT", "https://example.com")
			t.Setenv("TEST_ID", "001")
			t.Setenv("TENANT_FIXTURE_SELF_TOKEN", "synthetic-token")
			raw := []byte(body)
			out, err := MigrateConfig(raw)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(out, []byte("synthetic-")) {
				t.Fatal("migration exposed a resolved secret")
			}
			before, err := config.LoadBytes(raw)
			if err != nil {
				t.Fatal(err)
			}
			after, _, err := LoadConfigBytes(out)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("runtime settings changed")
			}
			for _, c := range []*config.Config{before, after} {
				if err := ValidateConfig(c); err != nil {
					t.Fatal(err)
				}
			}
			oldPlan, err := tenancy.Resolve(before)
			if err != nil {
				t.Fatal(err)
			}
			newPlan, err := tenancy.Resolve(after)
			if err != nil || !reflect.DeepEqual(oldPlan, newPlan) || oldPlan.Hash() != newPlan.Hash() {
				t.Fatalf("routing or identity changed: %v", err)
			}
			if name == "tenant" {
				for _, row := range newPlan.Rows {
					g := row.Source.Loops["groups"].Settings
					if row.Tenant == "team-a" && (g["metadata_keys"] != "" || g["emit_cost"] != "false") || row.Tenant == "team-b" && g["metadata_keys"] != "team,region" {
						t.Fatalf("unexpected tenant grouping for %s", row.Pipeline)
					}
				}
			}
		})
	}
}

func TestMigrateChecksBeforeOutput(t *testing.T) {
	file := strings.Replace(validCfg, "${TEST_PK}", "file:/does-not-exist/portkey", 1)
	out, err := MigrateConfig([]byte(file))
	if err != nil || !bytes.Contains(out, []byte("file:/does-not-exist/portkey")) {
		t.Fatalf("file reference lost or read: %v", err)
	}
	for _, raw := range []string{
		strings.Replace(validCfg, "type: portkey", "type: langsmith", 1),
		strings.Replace(validCfg, "${TEST_TOK}", "inline-sensitive-value", 1),
		strings.Replace(validCfg, "${TEST_PK}", "prefix-${TEST_PK}", 1),
		strings.Replace(validCfg, "portkey-test", "0007", 1), // numeric spelling would change checkpoint identity
		validCfg + "        settings: {unrecognised: abc}\n",
		validCfg + "---\n{}",
		typedSource,
	} {
		out, err := MigrateConfig([]byte(raw))
		if err == nil || len(out) > 0 || strings.Contains(err.Error(), "inline-sensitive-value") {
			t.Fatalf("migration should have failed without exposing credentials: %v", err)
		}
	}
}

func TestMigrateCSVAndDisabledExport(t *testing.T) {
	old := validCfg + `      groups:
        enabled: true
        cadence: 1m
        settings:
          metadata_keys: "team, region"
      logs_export:
        enabled: false
`
	out, err := MigrateConfig([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	after, err := ValidateConfigBytes(out)
	if err != nil {
		t.Fatal(err)
	}
	loops := after.Sources[0].Loops
	if loops["groups"].Settings["metadata_keys"] != "team,region" || loops["logs_export"].Enabled {
		t.Fatal("conversion changed grouping or activated the disabled export")
	}
}
