// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"fmt"
	"maps"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	v2 "github.com/rknightion/genai-otel-bridge/internal/config/v2"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

func loadV2Source(t *testing.T, document []byte) config.SourceConfig {
	t.Helper()
	t.Setenv("PORTKEY_API_KEY", "synthetic-source")
	t.Setenv("OTLP_TOKEN", "synthetic-destination")
	raw, _, err := v2.Normalise(document, ConfigV2())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(map[string]struct{}{"portkey": {}}); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sources) != 1 || !cfg.Sources[0].Enabled {
		t.Fatal("expected a single enabled source")
	}
	return cfg.Sources[0]
}

func TestStarterV2BuildsAnalyticsAndLogs(t *testing.T) {
	cfg := loadV2Source(t, StarterV2())
	if len(cfg.APIKeyUseCases) > 0 || cfg.Loops["analytics"].Settings["api_key_ids"] != "" {
		t.Fatal("starter would filter out traffic from unlisted keys")
	}
	src, err := New(cfg, source.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	loops := src.Loops()
	if len(loops) != 2 || loops[0].Key().Loop != "analytics" || loops[1].Key().Loop != "logs_export" {
		t.Fatal("starter must activate only analytics and logs_export")
	}
	want := []string{"portkey_api_cost_usd", "portkey_api_errors", "portkey_api_latency_seconds", "portkey_api_requests", "portkey_api_tokens"}
	if got := loops[0].(source.SeriesDeclarer).SeriesNames(); !slices.Equal(got, want) {
		t.Errorf("starter analytics series = %v, want %v", got, want)
	}
	if got := loops[1].(source.IndexedKeyDeclarer).IndexedKeys(); !slices.Contains(got, "portkey_meta_team") {
		t.Errorf("starter did not promote team: %v", got)
	}
}

func TestConfigV2Metrics(t *testing.T) {
	cfg := loadV2Source(t, []byte(`version: 2
ha: {coordinator: lease, checkpoint: configmap}
emit: {telemetry: {otlp: {endpoint: "https://otlp.example.com/otlp"}}}
sources:
  gateway:
    type: portkey
    credentials: ${PORTKEY_API_KEY}
    analytics:
      interval: 2m
      window: 20m
      settle_delay: 5m
      bootstrap_lookback: 30m
      max_backfill: 45m
      graphs: [requests, users]
      metric_prefix: example
      api_key_ids: [a, b]
      expected_workspace: example-workspace
    groups:
      interval: 3m
      window_span: 2h
      settle_delay: 7m
      page_size: 123
      max_groups: 400
      metadata_keys: [team, region]
      emit_cost: false
      emit_prompts: false
      metric_prefix: example
      api_key_ids: [a, b]
      expected_workspace: example-workspace
    logs_export: {enabled: false}
`))
	a := cfg.Loops["analytics"]
	if time.Duration(a.Window) != 20*time.Minute || time.Duration(a.BucketSettle) != 5*time.Minute ||
		time.Duration(a.BootstrapLookback) != 30*time.Minute || time.Duration(a.MaxBackfill) != 45*time.Minute ||
		!maps.Equal(a.Settings, map[string]string{"api_key_ids": "a,b", "expected_workspace": "example-workspace"}) {
		t.Errorf("unexpected analytics schedule or filters: %+v", a)
	}
	g := cfg.Loops["groups"]
	if g.Window != 0 || !maps.Equal(g.Settings, map[string]string{
		"window_span": "2h", "settle": "7m", "page_size": "123", "max_groups": "400", "metadata_keys": "team,region",
		"emit_cost": "false", "emit_prompts": "false", "api_key_ids": "a,b", "expected_workspace": "example-workspace",
	}) {
		t.Errorf("unexpected snapshot settings: %+v", g)
	}
	src, err := New(cfg, source.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	loops := src.Loops()
	if len(loops) != 2 || loops[0].Cadence() != 2*time.Minute || loops[1].Cadence() != 3*time.Minute {
		t.Fatal("expected analytics every two minutes and groups every three")
	}
	for i, expected := range [][]string{{"example_requests", "example_users"}, {"example_requests_by_model", "example_requests_by_metadata"}} {
		if got := loops[i].(source.SeriesDeclarer).SeriesNames(); !slices.Equal(got, expected) {
			t.Errorf("series = %v, want %v", got, expected)
		}
	}
}

// Drive an export from typed YAML through the actual download and field policy.
func TestConfigV2Export(t *testing.T) {
	f := newFakeExport(t, 1, func(int) string {
		return `{"id":"r1","region":"west","cache_status":"hit","metadata":{"feature":"search","team":"blue","large":"too long","skip":"ok","other":"x"}}` + "\n"
	})
	host, _, err := net.SplitHostPort(f.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cfg := loadV2Source(t, []byte(fmt.Sprintf(`version: 2
ha: {coordinator: lease, checkpoint: configmap}
emit: {telemetry: {otlp: {endpoint: "https://otlp.example.com/otlp"}}}
sources:
  gateway:
    type: portkey
    credentials: ${PORTKEY_API_KEY}
    base_url: %q
    http: {allow_private: true}
    rate_limit: {rps: 1000, burst: 1000}
    logs_export:
      workspace_id: example-id
      download: {allowed_hosts: [%q], timeout: 30s}
      window: 2h
      settle_delay: 6m
      max_backfill: 6h
      page_size: 500
      max_pages_per_window: 10
      chunk_max_records: 100
      job_poll_timeout: 2m
      requested_data: [id]
      extra_record_fields: []
      extra_indexed_fields: [region]
      trace_id_field: trace_id
      metadata:
        mode: named
        record: [feature, large, skip]
        exclude: [skip]
        index: [team]
        limits: {max_fields: 10, max_value_size: 6B, max_total_size: 2KiB}
`, f.srv.URL, host)))
	logs := cfg.Loops["logs_export"]
	if logs.Window != 0 || logs.Settings["metadata_max_total_bytes"] != "2048" {
		t.Fatalf("export must remain snapshot-scheduled with a 2048 byte limit: %+v", logs)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	lp := mkLogsLoop(t, cfg, now)
	rows, wm := drive(t, lp, model.Watermark{Time: now.Add(-time.Hour)}, 10)
	if !wm.Time.Equal(now.Add(-6*time.Minute)) || len(rows) != 1 {
		t.Fatalf("expected one export through the settle delay, got %d rows through %v", len(rows), wm.Time)
	}
	if !maps.Equal(rows[0].RecordAttributes, map[string]string{"source": "portkey", "id": "r1", "feature": "search", "portkey_meta_team": "blue"}) ||
		!maps.Equal(rows[0].IndexedAttributes, map[string]string{"region": "west", "portkey_meta_team": "blue"}) {
		t.Errorf("unexpected field selection: %+v", rows[0])
	}
}

// Replacing the legacy Helm source list with its documented Portkey example
// must retain analytics without filtering traffic to a placeholder key.
func TestExampleKeepsWorkspaceAnalytics(t *testing.T) {
	ex := ExampleSource()
	if !ex.Loops["analytics"].Enabled || len(ex.APIKeyUseCases) > 0 {
		t.Fatal("example drops analytics or filters workspace traffic")
	}
}
