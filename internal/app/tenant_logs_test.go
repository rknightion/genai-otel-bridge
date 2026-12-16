// SPDX-License-Identifier: Apache-2.0

package app

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	collector "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	"google.golang.org/protobuf/proto"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/coordinate"
	"github.com/rknightion/genai-otel-bridge/internal/logging"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
	"github.com/rknightion/genai-otel-bridge/internal/tenancy"
)

// One local Portkey and OTLP receiver per target. The vendor reports different
// request and grouping dimensions so automatic promotion cannot pass unnoticed.
type logTarget struct {
	row                        tenancy.Row
	metadataOff                bool
	foreign                    atomic.Bool
	downloads, records, groups atomic.Int32
}

func (lt *logTarget) servePortkey(t *testing.T, w http.ResponseWriter, r *http.Request) {
	row := lt.row
	p := r.URL.Path
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	key := r.Header.Get(row.Source.Auth.Header)
	if p == "/object" {
		if key != "" {
			t.Error("object request carried upstream credentials")
		}
		lt.downloads.Add(1)
		write(map[string]any{"id": row.Pipeline, "workspace_id": row.Source.Scope.ID, "ai_model": "example",
			"metadata": map[string]any{"team": row.Tenant, "feature": "search", "gen_ai.prompt.0.content": "forbidden", "payload": []int{1}},
		})
		return
	}
	if key != fixtureSecrets().values[[2]string{row.Tenant, row.AuthValueFile}] {
		t.Errorf("%s used the wrong source credential", row.Pipeline)
	}
	if strings.HasPrefix(p, "/analytics/groups/") && r.URL.Query().Get("workspace_slug") != row.Source.Scope.Name {
		t.Error("missing workspace selector")
	}
	switch p {
	case "/analytics/groups/workspace":
		write(map[string]any{"data": []any{map[string]any{"workspace": row.Source.Scope.Name}}})
	case "/analytics/groups/metadata/region":
		lt.groups.Add(1)
		_, _ = io.WriteString(w, `{"data":[{"metadata_value":"north","requests":7,"cost":20}],"total":1}`)
	case "/logs/exports":
		var req struct {
			Workspace string   `json:"workspace_id"`
			Data      []string `json:"requested_data"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Workspace != row.Source.Scope.ID {
			t.Errorf("wrong export workspace: %+v, %v", req, err)
		}
		checkExportProjection(t, req.Data, !lt.metadataOff)
		write(map[string]any{"id": "job", "total": 1})
	case "/logs/exports/job/start":
		write(map[string]string{"message": "queued"})
	case "/logs/exports/job":
		id := row.Source.Scope.ID
		if lt.foreign.Load() {
			id = "wrong-workspace"
		}
		write(map[string]string{"id": "job", "status": "success", "workspace_id": id})
	case "/logs/exports/job/download":
		write(map[string]string{"signed_url": "http://" + r.Host + "/object"})
	default:
		if !strings.HasPrefix(p, "/analytics/groups/") || strings.Contains(p, "/metadata/") {
			t.Errorf("unexpected API call %s", p)
		}
		_, _ = io.WriteString(w, `{"data":[],"total":0}`)
	}
}

func logFields(kvs []*common.KeyValue) map[string]string {
	m := map[string]string{}
	for _, kv := range kvs {
		m[kv.Key] = kv.Value.GetStringValue()
	}
	return m
}

func (lt *logTarget) receive(t *testing.T, r *http.Request) {
	row := lt.row
	user, token, ok := r.BasicAuth()
	if r.URL.Path != "/v1/logs" || !ok || user != row.Destination.InstanceID || token != fixtureSecrets().values[[2]string{row.Tenant, row.TokenFile}] {
		t.Error("wrong destination or credentials")
	}
	var reader io.Reader = r.Body
	if r.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(reader)
		if err != nil {
			t.Error(err)
			return
		}
		defer zr.Close()
		reader = zr
	}
	body, err := io.ReadAll(reader)
	var req collector.ExportLogsServiceRequest
	if err != nil || proto.Unmarshal(body, &req) != nil || strings.Contains(string(body), "forbidden") {
		t.Error("invalid or prohibited OTLP payload")
		return
	}
	for _, rl := range req.ResourceLogs {
		res := logFields(rl.Resource.Attributes)
		wantTeam, wantRecordTeam, wantFeature := "", row.Tenant, "search"
		if row.Tenant == "team-a" {
			wantTeam, wantFeature = row.Tenant, ""
		}
		if lt.metadataOff {
			wantRecordTeam, wantFeature = "", ""
		}
		if res[tenancy.PipelineAttribute] != row.Pipeline || res["service.namespace"] != row.Identity["service.namespace"] || res["portkey_meta_team"] != wantTeam || res["portkey_meta_feature"] != "" {
			t.Errorf("wrong resource for %s: %v", row.Pipeline, res)
		}
		for _, scope := range rl.ScopeLogs {
			for _, record := range scope.LogRecords {
				fields := logFields(record.Attributes)
				if fields["id"] != row.Pipeline || fields["portkey_meta_team"] != wantRecordTeam || fields["portkey_meta_feature"] != wantFeature {
					t.Errorf("wrong log for %s: %v", row.Pipeline, fields)
				}
				lt.records.Add(1)
			}
		}
	}
}

func TestCrossTenantLogExports(t *testing.T) {
	t.Run("default", func(t *testing.T) { checkTenantLogExports(t, false) })
	t.Run("named_override_of_off", func(t *testing.T) { checkTenantLogExports(t, true) })
}

func checkTenantLogExports(t *testing.T, namedOverride bool) {
	t.Helper()
	cfg, _ := loadTenantFixture(t, "../config/testdata/tenants.yaml")
	a := cfg.Tenants["team-a"]
	delete(a.Targets, "staging")
	defaults := cfg.Defaults["portkey"].Loops
	delete(defaults, "analytics")
	defaults["logs_export"] = config.LoopConfig{Enabled: true, Cadence: config.Duration(time.Minute), Settings: map[string]string{"signed_url_allow_hosts": "127.0.0.1"}}
	settings := map[string]string{"metadata_indexed_fields": "team"}
	if namedOverride {
		// Only team-a opts back in. The upstream still supplies unsolicited
		// metadata to team-b, which must discard it before emission.
		defaults["logs_export"].Settings["metadata_mode"] = "off"
		settings["metadata_mode"] = "named"
	} else {
		settings["metadata_exclude_fields"] = "feature"
	}
	a.Overrides = map[string]config.SourceOverrides{"portkey": {Loops: map[string]config.LoopOverride{
		"logs_export": {Settings: settings},
		"groups":      {Settings: map[string]string{"metadata_keys": "region"}},
	}}}
	cfg.Tenants["team-a"] = a
	plan, err := Prepare(cfg)
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]*logTarget{}
	for i, row := range plan.Rows {
		lt := &logTarget{row: row, metadataOff: namedOverride && row.Tenant == "team-b"}
		targets[row.Tenant] = lt
		v := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { lt.servePortkey(t, w, r) }))
		t.Cleanup(v.Close)
		gw := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { lt.receive(t, r) }))
		t.Cleanup(gw.Close)
		plan.Rows[i].Source.BaseURL, plan.Rows[i].Destination.Endpoint = v.URL, gw.URL
		plan.Rows[i].Source.HTTP.AllowPrivate = true
		plan.Rows[i].Source.RateLimit = config.RateLimitConfig{RPS: 1000, Burst: 1000}
	}
	ef := OTLPEmitterFactory(cfg.Queue.MaxBatchBytes, fastRetry(), logging.NewLimiter(time.Minute))
	ctx := coordinate.WithEpoch(t.Context(), 1)
	app, err := BuildFromPlan(ctx, cfg, plan, assemblyCheckpointer(t), coordinate.Noop{}, ef, noopTelemetryFactory, Options{Secrets: fixtureSecrets()})
	if err != nil {
		t.Fatal(err)
	}
	// Interrupt one verified export on its final step. Its neighbour can
	// finish, then we retry using the unchanged position and restored identity.
	for round := 0; round < 2; round++ {
		for _, sp := range app.Specs() {
			lt := targets[sp.Pipeline.Tenant]
			if round == 1 && (lt.row.Tenant != "team-a" || sp.Loop.Key().Loop != "logs_export") {
				continue
			}
			if sp.Gate == nil {
				t.Fatal("no scope gate")
			}
			if state, err := sp.Gate.Before(ctx); err != nil || state != source.ScopeProceed {
				t.Fatalf("gate = %v, %v", state, err)
			}
			if sp.Loop.Key().Loop == "groups" {
				group, err := sp.Loop.Collect(ctx, model.Watermark{})
				if err != nil {
					t.Fatal(err)
				}
				want := 0
				if lt.row.Tenant == "team-a" {
					want = 2
				}
				if len(group.Samples) != want {
					t.Fatalf("unexpected grouping for %s: %+v", lt.row.Tenant, group.Samples)
				}
				for _, s := range group.Samples {
					if s.Labels["metadata_key"] != "region" || s.Labels["metadata_value"] != "north" {
						t.Errorf("unexpected metadata series %+v", s)
					}
				}
				continue
			}
			for step := 0; step < 12; step++ {
				since, err := sp.Runner.Since(ctx)
				if err != nil {
					t.Fatal(err)
				}
				blocked := round == 0 && lt.row.Tenant == "team-a" && strings.Contains(since.Cursor, "downloading")
				lt.foreign.Store(blocked)
				b, err := sp.Loop.Collect(ctx, since)
				if blocked {
					after, cerr := sp.Runner.Since(ctx)
					if err == nil || len(b.Logs) != 0 || after != since || cerr != nil || lt.downloads.Load() != 0 {
						t.Fatal("unverified job made progress")
					}
					break
				}
				if err != nil {
					t.Fatalf("%s step %d: %v", lt.row.Pipeline, step, err)
				}
				sp.Runner.ProcessBatch(ctx, b)
				if len(b.Logs) != 0 {
					break
				}
			}
		}
		if targets["team-b"].records.Load() != 1 || targets["team-a"].records.Load() != int32(round) {
			t.Fatalf("round %d: deliveries a=%d b=%d", round, targets["team-a"].records.Load(), targets["team-b"].records.Load())
		}
	}
	if targets["team-a"].groups.Load() != 1 || targets["team-b"].groups.Load() != 0 {
		t.Fatal("metadata grouping crossed tenants")
	}
}

func TestTenantLogIdentityAliases(t *testing.T) {
	for _, key := range []string{tenancy.PipelineAttribute, "genai_otel_bridge_pipeline", "service.name", "service-namespace", "deployment_environment_name"} {
		identity := pipelineIdentity(tenancy.Row{Pipeline: "example.prod", Identity: config.IdentityConfig{}.ProductIdentity()})
		if err := checkLogIdentity("example.prod", identity, []string{key}, config.LoopConfig{}); err == nil {
			t.Errorf("accepted indexed identity %q", key)
		}
		if err := checkLogIdentity("example.prod", identity, nil, config.LoopConfig{Settings: map[string]string{"metadata_record_fields": key}}); err == nil {
			t.Errorf("accepted bare alias %q", key)
		}
	}
}
