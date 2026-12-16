// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

const (
	createJob = "POST /logs/exports"
	jobDetail = "GET /logs/exports/job-a"
	startJob  = "POST /logs/exports/job-a/start"
	cancelJob = "POST /logs/exports/job-a/cancel"
	mintURL   = "GET /logs/exports/job-a/download"

	newJob     = `{"id":"job-a","total":2}`
	draftJob   = `{"id":"job-a","workspace_id":"id-a","status":"draft"}`
	readyJob   = `{"id":"job-a","workspace_id":"id-a","workspace_slug":"slug-a","status":"success"}`
	foreignJob = `{"id":"job-a","workspace_id":"foreign","status":"success"}`
)

type exportExchange struct{ request, response string }

// scopedLogsConfig scripts both servers so even a non-emitting misstep (a
// second draft, a cancel, an extra mint or a GET of a saved URL) fails the test.
func scopedLogsConfig(t *testing.T, steps ...exportExchange) config.SourceConfig {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		request := r.Method + " " + r.URL.RequestURI()
		if rng := r.Header.Get("Range"); rng != "" {
			request += " " + rng
		}
		if len(steps) == 0 || steps[0].request != request {
			t.Errorf("unexpected export request %q", request)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		response := steps[0].response
		steps = steps[1:]
		key := r.Header.Get("x-portkey-api-key")
		if strings.HasPrefix(r.URL.Path, "/object/") {
			if key != "" {
				t.Error("export credential sent to signed object")
			}
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(response))
			return
		}
		if key != "k" {
			t.Error("missing export API authentication")
		}
		if request == createJob {
			var body struct {
				Workspace string `json:"workspace_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Workspace != "id-a" {
				t.Errorf("expected the target workspace on create, got %+v, err=%v", body, err)
			}
		}
		if status, err := strconv.Atoi(response); err == nil {
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write([]byte(strings.ReplaceAll(response, "signed.example", r.Host)))
	}))
	t.Cleanup(func() {
		srv.Close()
		if len(steps) > 0 {
			t.Errorf("missing export request %q", steps[0].request)
		}
	})
	cfg := logsCfg(srv, nil)
	delete(cfg.Loops["logs_export"].Settings, "workspace_id")
	cfg.Scope = config.ScopeConfig{Name: "slug-a", ID: "id-a"}
	return cfg
}

func exportStep(t *testing.T, l source.Loop, since model.Watermark) model.Batch {
	t.Helper()
	b, err := l.Collect(t.Context(), since)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func refuseStep(t *testing.T, l source.Loop, since model.Watermark) {
	t.Helper()
	b, err := l.Collect(t.Context(), since)
	if err == nil || strings.Contains(err.Error(), "foreign") || len(b.Logs) != 0 || b.Watermark != (model.Watermark{}) {
		t.Fatalf("expected a failed step without logs, progress or foreign identifiers, got %+v, err=%v", b, err)
	}
}

func TestScopedExportBindingAndFingerprint(t *testing.T) {
	cfg := scopedLogsConfig(t)
	now := time.Unix(1800000000, 0).UTC()
	l := mkLogsLoop(t, cfg, now)
	if !l.BindsLogScope(cfg.Scope) || l.BindsLogScope(config.ScopeConfig{}) {
		t.Fatal("loop must bind exactly the configured scope")
	}
	settings := cfg.Loops["logs_export"].Settings
	if _, ok := settings["workspace_id"]; ok {
		t.Fatal("constructor wrote the target workspace into shared settings")
	}
	for _, change := range []func(*config.SourceConfig){
		func(c *config.SourceConfig) { c.Scope.ID = "id-b" },
		func(c *config.SourceConfig) { c.Scope.Name = "slug-b" },
		func(c *config.SourceConfig) { c.BaseURL += "/v2" },
	} {
		other := cfg
		change(&other)
		if l.Key() == mkLogsLoop(t, other, now).Key() || (other.Scope != cfg.Scope && l.BindsLogScope(other.Scope)) {
			t.Fatalf("scope or endpoint change retained the previous binding, %+v", other.Scope)
		}
	}
	for _, key := range []string{"window", "max_backfill"} {
		settings[key] = "144h1s"
		if _, err := New(cfg, source.Deps{}); err == nil || !strings.Contains(err.Error(), key) {
			t.Fatalf("expected refusal of %s beyond six days, got %v", key, err)
		}
		delete(settings, key)
	}
	missing := cfg
	missing.Scope.ID = ""
	if _, err := New(missing, source.Deps{}); err == nil {
		t.Fatal("a scoped log source needs a workspace id")
	}
	settings["metadata_mode"] = "named"
	settings["metadata_record_fields"] = "feature"
	if l.Key() != mkLogsLoop(t, cfg, now).Key() {
		t.Fatal("ordinary record selection changed the checkpoint")
	}
	settings["metadata_indexed_fields"] = "team"
	indexed := mkLogsLoop(t, cfg, now)
	if l.Key() == indexed.Key() || !slices.Contains(indexed.IndexedKeys(), "portkey_meta_team") {
		t.Fatal("a promoted field must join the checkpoint schema")
	}
	settings["workspace_id"] = cfg.Scope.ID
	static := mkLogsLoop(t, cfg, now)
	if static.BindsLogScope(cfg.Scope) {
		t.Fatal("a static workspace must not count as a target binding")
	}
	refuseStep(t, static, model.Watermark{})
}

func TestScopedExportWorkspaceSlugArray(t *testing.T) {
	const draft = `{"id":"job-a","workspace_id":"id-a","filters":{"workspace_slug":["slug-a"]},"status":"draft"}`
	const ready = `{"id":"job-a","workspace_id":"id-a","filters":{"workspace_slug":["slug-a"]},"status":"success"}`
	cfg := scopedLogsConfig(t,
		exportExchange{createJob, newJob}, exportExchange{jobDetail, draft}, exportExchange{startJob, "{}"},
		exportExchange{jobDetail, ready}, exportExchange{jobDetail, ready},
		exportExchange{mintURL, `{"signed_url":"http://signed.example/object/a"}`},
		exportExchange{"GET /object/a", `{"id":"first"}` + "\n" + `{"id":"last"}`})
	now := time.Unix(1800000000, 0).UTC()
	l := mkLogsLoop(t, cfg, now)
	wm := model.Watermark{Time: now.Add(-time.Hour)}
	for range 3 {
		wm = exportStep(t, l, wm).Watermark
	}
	done := exportStep(t, l, wm)
	if len(done.Logs) != 2 || done.Logs[0].RecordAttributes["id"] != "first" || done.Logs[1].RecordAttributes["id"] != "last" ||
		!done.Watermark.Time.Equal(now.Add(-10*time.Minute)) || done.Watermark.Cursor != "" {
		t.Fatalf("expected both rows and a completed window, got %+v", done)
	}
}

func TestScopedExportDraftVerification(t *testing.T) {
	const filter = `{"id":"job-a","workspace_id":"id-a","filters":{"workspace_slug":`
	for name, detail := range map[string]string{
		"missing_job":         `{"workspace_id":"id-a"}`,
		"wrong_job":           `{"id":"foreign","workspace_id":"id-a"}`,
		"missing_workspace":   `{"id":"job-a"}`,
		"wrong_workspace":     foreignJob,
		"duplicate_workspace": `{"id":"job-a","workspace_id":"foreign","workspace_id":"id-a"}`,
		"wrong_slug":          `{"id":"job-a","workspace_id":"id-a","workspace_slug":"foreign"}`,
		"wrong_filter_slug":   `{"id":"job-a","workspace_id":"id-a","workspace_slug":"slug-a","filters":{"workspace_slug":"foreign"}}`,
		"null_slug":           `{"id":"job-a","workspace_id":"id-a","workspace_slug":null}`,
		"array_job":           `{"id":["job-a"],"workspace_id":"id-a"}`,
		"array_workspace":     `{"id":"job-a","workspace_id":["id-a"]}`,
		"array_slug":          `{"id":"job-a","workspace_id":"id-a","workspace_slug":["slug-a"]}`,
		"array_filter_id":     `{"id":"job-a","workspace_id":"id-a","filters":{"workspace_id":["id-a"]}}`,
		"wrong_filter_id":     filter + `["slug-a"],"workspace_id":"foreign"}}`,
		"empty_filter":        filter + `[]}}`,
		"empty_filter_slug":   filter + `[""]}}`,
		"foreign_filter":      filter + `["foreign"]}}`,
		"mixed_filter":        filter + `["slug-a","foreign"]}}`,
		"repeated_slug":       filter + `["slug-a","slug-a"]}}`,
		"numeric_filter":      filter + `[42]}}`,
		"nested_filter":       filter + `[["slug-a"]]}}`,
		"null_filter":         filter + `null}}`,
		"null_filter_slug":    filter + `[null]}}`,
		"duplicate_filter":    filter + `"slug-a","workspace_slug":["slug-a"]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			cfg := scopedLogsConfig(t, exportExchange{createJob, newJob}, exportExchange{jobDetail, detail}, exportExchange{jobDetail, detail})
			now := time.Unix(1800000000, 0).UTC()
			l := mkLogsLoop(t, cfg, now)
			since := model.Watermark{Time: now.Add(-time.Hour)}
			candidate := exportStep(t, l, since)
			if !candidate.Watermark.Time.Equal(since.Time) || len(candidate.Logs) > 0 || decodeCursor(candidate.Watermark.Cursor).JobID != "job-a" {
				t.Fatalf("create did not save just a candidate, got %+v", candidate)
			}
			refuseStep(t, l, candidate.Watermark)
			refuseStep(t, mkLogsLoop(t, cfg, now), candidate.Watermark)
		})
	}
}

func TestScopedExportZeroTotalNeedsProof(t *testing.T) {
	cfg := scopedLogsConfig(t, exportExchange{createJob, `{"id":"job-a","total":0}`},
		exportExchange{jobDetail, foreignJob}, exportExchange{jobDetail, draftJob})
	now := time.Unix(1800000000, 0).UTC()
	l := mkLogsLoop(t, cfg, now)
	since := model.Watermark{Time: now.Add(-time.Hour)}
	candidate := exportStep(t, l, since).Watermark
	if !candidate.Time.Equal(since.Time) || decodeCursor(candidate.Cursor).JobID != "job-a" {
		t.Fatalf("empty candidate advanced or lost identity, got %+v", candidate)
	}
	refuseStep(t, l, candidate)
	done := exportStep(t, l, candidate)
	if !done.Watermark.Time.Equal(now.Add(-10*time.Minute)) || done.Watermark.Cursor != "" || len(done.Logs) != 0 {
		t.Fatalf("verified zero total should complete without starting, got %+v", done)
	}
}

func TestScopedExportTimeoutRequiresVerifiedPoll(t *testing.T) {
	cfg := scopedLogsConfig(t,
		exportExchange{createJob, newJob}, exportExchange{jobDetail, draftJob}, exportExchange{startJob, "{}"},
		exportExchange{jobDetail, foreignJob}, exportExchange{jobDetail, "503"},
		exportExchange{jobDetail, `{"id":"job-a","workspace_id":"id-a","status":"queued"}`}, exportExchange{cancelJob, "{}"})
	now := time.Unix(1800000000, 0).UTC()
	l := mkLogsLoop(t, cfg, now)
	since := model.Watermark{Time: now.Add(-time.Hour)}
	candidate := exportStep(t, l, since).Watermark
	poll := exportStep(t, l, candidate).Watermark
	resumed := mkLogsLoop(t, cfg, now.Add(time.Hour))
	refuseStep(t, resumed, poll)
	refuseStep(t, resumed, poll)
	reset := exportStep(t, resumed, poll).Watermark
	if !reset.Time.Equal(since.Time) || decodeCursor(reset.Cursor).Phase != phaseIdle {
		t.Fatalf("verified stuck job must restart without time advance, got %+v", reset)
	}
}

func TestScopedExportLostJobAndCrossUseCaseResume(t *testing.T) {
	cfg := scopedLogsConfig(t, exportExchange{createJob, newJob}, exportExchange{jobDetail, "410"})
	cfg.APIKeyUseCases = []config.APIKeyUseCase{
		{Label: "case a", APIKeyIDs: []string{"key-a"}},
		{Label: "case b", APIKeyIDs: []string{"key-b"}},
	}
	src, err := New(cfg, source.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0).UTC()
	SetSourceClockForTest(src, func() time.Time { return now })
	since := model.Watermark{Time: now.Add(-time.Hour)}
	a, b := src.Loops()[0], src.Loops()[1]
	candidate := exportStep(t, a, since).Watermark
	refuseStep(t, b, candidate)
	reset := exportStep(t, a, candidate).Watermark
	if !reset.Time.Equal(since.Time) || decodeCursor(reset.Cursor).Phase != phaseIdle {
		t.Fatalf("lost candidate must restart without time advance, got %+v", reset)
	}
}

func TestScopedExportResumeRechecksJobAndRefreshesURL(t *testing.T) {
	first := `{"id":"first","metadata":{"workspace_id":"foreign","feature":"search"}}` + "\n"
	last := `{"id":"last","workspace_id":"id-a","workspace_slug":"slug-a","metadata":{"feature":"search"}}` + "\n"
	cfg := scopedLogsConfig(t,
		exportExchange{createJob, newJob}, exportExchange{jobDetail, draftJob}, exportExchange{startJob, "{}"},
		exportExchange{jobDetail, readyJob}, exportExchange{jobDetail, readyJob},
		exportExchange{mintURL, `{"signed_url":"http://signed.example/object/first"}`},
		exportExchange{"GET /object/first", first + last},
		exportExchange{jobDetail, foreignJob},
		exportExchange{jobDetail, `{"id":"job-a","workspace_id":"id-a","filters":{"workspace_slug":"slug-a"},"status":"success"}`},
		exportExchange{mintURL, `{"signed_url":"http://signed.example/object/second"}`},
		exportExchange{fmt.Sprintf("GET /object/second bytes=%d-", len(first)), first + last})
	cfg.Loops["logs_export"].Settings["chunk_max_records"] = "1"
	now := time.Unix(1800000000, 0).UTC()
	l := mkLogsLoop(t, cfg, now)
	since := model.Watermark{Time: now.Add(-time.Hour)}
	wm := since
	for range 3 {
		wm = exportStep(t, l, wm).Watermark
	}
	chunk := exportStep(t, l, wm)
	if len(chunk.Logs) != 1 || chunk.Logs[0].RecordAttributes["id"] != "first" || chunk.Logs[0].RecordAttributes["portkey_meta_feature"] != "search" ||
		!chunk.Watermark.Time.Equal(since.Time) || strings.Contains(chunk.Watermark.Cursor, "/object/") {
		t.Fatalf("unexpected first chunk %+v", chunk)
	}

	// Resume under a new leader and selection policy. A stale URL in a
	// hand-written checkpoint must never substitute for authenticated minting.
	wm = chunk.Watermark
	wm.Cursor = strings.TrimSuffix(wm.Cursor, "}") + `,"signed_url":"` + cfg.BaseURL + `/object/untrusted"}`
	cfg.Loops["logs_export"].Settings["metadata_mode"] = "off"
	resumed := mkLogsLoop(t, cfg, now)
	refuseStep(t, resumed, wm)
	tail := exportStep(t, resumed, wm)
	if len(tail.Logs) != 1 || tail.Logs[0].RecordAttributes["id"] != "last" || tail.Logs[0].RecordAttributes["portkey_meta_feature"] != "" ||
		!tail.Watermark.Time.Equal(now.Add(-10*time.Minute)) || tail.Watermark.Cursor != "" {
		t.Fatalf("unexpected tail after verified range resume %+v", tail)
	}
}

func TestScopedExportConflictRejectsWholeLateChunk(t *testing.T) {
	for name, conflict := range map[string]string{
		"id":         `{"workspace_id":"foreign","metadata":{"workspace_id":"id-a"}}`,
		"slug":       `{"workspace_slug":"foreign"}`,
		"array_id":   `{"workspace_id":["id-a"]}`,
		"array_slug": `{"workspace_slug":["slug-a"]}`,
		"null":       `{"workspace_id":null}`,
		"duplicate":  `{"workspace_id":"foreign","workspace_id":"id-a"}`,
	} {
		t.Run(name, func(t *testing.T) {
			first := `{"id":"one"}` + "\n" + `{"id":"two"}` + "\n"
			page := first + `{"id":"three","metadata":{"key":"ok"}}` + "\n" + conflict
			cfg := scopedLogsConfig(t,
				exportExchange{createJob, `{"id":"job-a","total":4}`}, exportExchange{jobDetail, draftJob}, exportExchange{startJob, "{}"},
				exportExchange{jobDetail, readyJob}, exportExchange{jobDetail, readyJob},
				exportExchange{mintURL, `{"signed_url":"http://signed.example/object/a"}`}, exportExchange{"GET /object/a", page},
				exportExchange{jobDetail, readyJob}, exportExchange{mintURL, `{"signed_url":"http://signed.example/object/b"}`},
				exportExchange{fmt.Sprintf("GET /object/b bytes=%d-", len(first)), page})
			cfg.Loops["logs_export"].Settings["chunk_max_records"] = "2"
			chunks := 0
			src, err := New(cfg, source.Deps{OnMetadata: func(string, string, source.MetadataStats) { chunks++ }})
			if err != nil {
				t.Fatal(err)
			}
			l := src.Loops()[0]
			now := time.Unix(1800000000, 0).UTC()
			SetLoopClockForTest(l, func() time.Time { return now })
			wm := model.Watermark{Time: now.Add(-time.Hour)}
			for range 3 {
				wm = exportStep(t, l, wm).Watermark
			}
			good := exportStep(t, l, wm)
			if len(good.Logs) != 2 || good.Logs[1].RecordAttributes["id"] != "two" || !good.Watermark.Time.Equal(wm.Time) {
				t.Fatalf("missing valid first chunk %+v", good)
			}
			refuseStep(t, l, good.Watermark)
			if chunks != 1 {
				t.Fatalf("expected one complete chunk, observed %d", chunks)
			}
		})
	}
}

func TestScopedExportAgedCursorRestartsAtCountedClamp(t *testing.T) {
	cfg := scopedLogsConfig(t, exportExchange{createJob, newJob}, exportExchange{jobDetail, draftJob}, exportExchange{startJob, "{}"},
		exportExchange{jobDetail, readyJob}, exportExchange{createJob, `{"id":"job-a","total":0}`}, exportExchange{jobDetail, draftJob})
	settings := cfg.Loops["logs_export"].Settings
	settings["max_backfill"] = "144h"
	settings["job_poll_timeout"] = "10m"
	skipped := 0
	src, err := New(cfg, source.Deps{OnDataIncomplete: func(_, _ string, reason source.IncompleteReason) {
		if reason == source.IncompleteBackfillSkipped {
			skipped++
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	l := src.Loops()[0]
	now := time.Unix(1800000000, 0).UTC()
	SetLoopClockForTest(l, func() time.Time { return now })
	since := model.Watermark{Time: now.Add(-time.Hour)}
	wm := since
	for range 3 {
		wm = exportStep(t, l, wm).Watermark
	}
	now = now.Add(7 * 24 * time.Hour)
	reset := exportStep(t, l, wm)
	if len(reset.Logs) > 0 || !reset.Watermark.Time.Equal(since.Time) || decodeCursor(reset.Watermark.Cursor).Phase != phaseIdle {
		t.Fatalf("expired download should reset without advance %+v", reset)
	}
	next := exportStep(t, l, reset.Watermark)
	if skipped != 1 || !next.Watermark.Time.Equal(since.Time) {
		t.Fatalf("expected one counted clamp without time advance, skipped=%d, wm=%+v", skipped, next.Watermark)
	}
	// The clamped candidate must survive the following tick at the six-day limit.
	now = now.Add(time.Minute)
	done := exportStep(t, l, next.Watermark)
	if !done.Watermark.Time.After(now.Add(-144*time.Hour)) || done.Watermark.Cursor != "" {
		t.Fatalf("clamped job expired again %+v", done)
	}
}

func TestLogsMetadataChunkLimitAndRetryCounters(t *testing.T) {
	metadata := map[string]any{"nested": []string{"omitted"}}
	const fields, valueBytes = 32, 480
	for i := range fields {
		metadata[fmt.Sprintf("k%02d", i)] = strings.Repeat("a", valueBytes)
	}
	rowBytes := fields * (len("portkey_meta_k00") + valueBytes)
	limitRows := ((1 << 20) + rowBytes - 1) / rowBytes
	var page strings.Builder
	for i := 0; i < limitRows+1; i++ {
		err := json.NewEncoder(&page).Encode(map[string]any{"id": strconv.Itoa(i), "metadata": metadata})
		if err != nil {
			t.Fatal(err)
		}
	}
	f := newFakeExport(t, limitRows+1, func(int) string { return page.String() })
	cfg := logsCfg(f.srv, map[string]string{"chunk_max_records": "500"})
	var observed []source.MetadataStats
	src, err := New(cfg, source.Deps{OnMetadata: func(loop, instance string, stats source.MetadataStats) {
		if loop != "logs_export" || instance != "pk-test" {
			t.Errorf("wrong observation identity %q/%q", loop, instance)
		}
		observed = append(observed, stats)
	}})
	if err != nil {
		t.Fatal(err)
	}
	l := src.Loops()[0]
	now := time.Unix(1800000000, 0).UTC()
	SetLoopClockForTest(l, func() time.Time { return now })
	wm := model.Watermark{Time: now.Add(-time.Hour)}
	for range 3 {
		wm = exportStep(t, l, wm).Watermark
	}
	// The first delivery fails. Retrying from the same checkpoint must
	// select the same complete rows, and count both passes.
	var first model.Batch
	for range 2 {
		first = exportStep(t, l, wm)
		if len(first.Logs) != limitRows || first.Logs[limitRows-1].RecordAttributes["id"] != strconv.Itoa(limitRows-1) ||
			!first.Watermark.Time.Equal(wm.Time) || decodeCursor(first.Watermark.Cursor).PageOffsetDone != limitRows {
			t.Fatalf("chunk crossed a row boundary or reported premature EOF, rows=%d wm=%+v", len(first.Logs), first.Watermark)
		}
	}
	tail := exportStep(t, l, first.Watermark)
	if len(tail.Logs) != 1 || tail.Logs[0].RecordAttributes["id"] != strconv.Itoa(limitRows) || !tail.Watermark.Time.Equal(now.Add(-10*time.Minute)) {
		t.Fatalf("missing tail after metadata stop, rows=%d wm=%+v", len(tail.Logs), tail.Watermark)
	}
	if len(observed) != 3 {
		t.Fatalf("expected one observation per processed chunk including retry, got %+v", observed)
	}
	for i, n := range []int{limitRows, limitRows, 1} {
		got := observed[i]
		if got.SelectedBytes != n*rowBytes || len(got.Omitted) != 1 || got.Omitted["non_scalar"] != n {
			t.Errorf("chunk %d stats %+v, want %d bytes and %d non-scalars", i, got, n*rowBytes, n)
		}
	}
}
