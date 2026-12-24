// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

// fakeJob is one server-side export. `page` is which current_page it covers; `polls` counts detail GETs.
type fakeJob struct {
	page   int
	polls  int
	status string
}

// fakeExport is an httptest control plane + S3 for the logs-export lifecycle. It is deliberately small
// and configurable per-test: `total` is the matched count returned at create; a job reports `success`
// after `pollsUntilSuccess` detail GETs (or `failStatus` if set); `pageBody(page)` produces the JSONL
// for current_page. `signedURLHost`, when set, rewrites the returned signed_url host (SSRF-reject test).
type fakeExport struct {
	mu                 sync.Mutex
	t                  *testing.T
	srv                *httptest.Server
	jobs               map[string]*fakeJob
	seq                int
	total              int
	pollsUntilSuccess  int
	failStatus         string
	startFailStatus    int    // when non-zero, POST /start returns this HTTP status + an AB01 body (lost-ack/non-draft test)
	httpStatusOverride int    // when non-zero, every control-plane call returns this HTTP status (auth-fail test)
	createRaw          string // when non-empty, POST /logs/exports returns this raw JSON body (schema-drift tests)
	pollStatusCode     int    // when non-zero, GET /logs/exports/<id> (job poll) returns this HTTP status
	downloadStatusCode int    // when non-zero, GET /logs/exports/<id>/download returns this HTTP status
	signedURLHost      string
	pageBody           func(page int) string // JSONL body for a page
	serveObject        http.HandlerFunc      // optional override for the object response
	createBodies       []map[string]json.RawMessage
	downloadHits       int // count of S3 object GETs (re-download observability)
}

func newFakeExport(t *testing.T, total int, pageBody func(page int) string) *fakeExport {
	f := &fakeExport{t: t, jobs: map[string]*fakeJob{}, total: total, pageBody: pageBody}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeExport) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	if f.httpStatusOverride != 0 && strings.HasPrefix(p, "/logs/exports") {
		w.WriteHeader(f.httpStatusOverride)
		return
	}
	switch {
	case r.Method == http.MethodPost && p == "/logs/exports":
		var body map[string]json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.createBodies = append(f.createBodies, body)
		page := 0
		if fb, ok := body["filters"]; ok {
			var filt struct {
				CurrentPage int `json:"current_page"`
			}
			_ = json.Unmarshal(fb, &filt)
			page = filt.CurrentPage
		}
		f.seq++
		id := fmt.Sprintf("job-%d", f.seq)
		f.jobs[id] = &fakeJob{page: page, status: statusDraft}
		if f.createRaw != "" {
			_, _ = w.Write([]byte(f.createRaw))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "total": f.total, "object": "export"})
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/start"):
		if f.startFailStatus != 0 {
			// Portkey rejects /start on a job that is no longer in draft with 400 AB01. This models the
			// production lost-ack wedge: a prior /start's effect landed server-side while its response
			// failed, so re-issuing /start now 400s. The job's server-side status is unchanged here.
			w.WriteHeader(f.startFailStatus)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"data":    map[string]any{"message": "Invalid request. Please check and try again.", "errorCode": "AB01"},
			})
			return
		}
		if j := f.jobs[jobIDFromPath(p, "/start")]; j != nil {
			j.status = statusQueued
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"message": "queued", "object": "export"})
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/cancel"):
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodGet && strings.HasSuffix(p, "/download"):
		id := jobIDFromPath(p, "/download")
		if f.downloadStatusCode != 0 {
			w.WriteHeader(f.downloadStatusCode)
			return
		}
		host := f.srv.Listener.Addr().String()
		if f.signedURLHost != "" {
			host = f.signedURLHost
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"signed_url": "http://" + host + "/s3/" + id + ".jsonl?X-Amz-Expires=21600", "object": "export",
		})
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/s3/"):
		f.downloadHits++
		if f.serveObject != nil {
			f.serveObject(w, r)
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/s3/"), ".jsonl")
		j := f.jobs[id]
		page := 0
		if j != nil {
			page = j.page
		}
		// RFC 7233 via http.ServeContent (206 + Content-Range, and 416 for a range starting at the object
		// length), as a real object store behaves, so a Range-at-EOF bug cannot hide behind the fake.
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader([]byte(f.pageBody(page))))
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/logs/exports/"):
		id := strings.TrimPrefix(p, "/logs/exports/")
		if f.pollStatusCode != 0 {
			w.WriteHeader(f.pollStatusCode)
			return
		}
		j := f.jobs[id]
		if j == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		j.polls++
		status := statusSuccess
		if f.failStatus != "" {
			status = f.failStatus
		} else if j.polls <= f.pollsUntilSuccess {
			status = statusInProgress
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": status, "object": "export"})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func jobIDFromPath(path, suffix string) string {
	return strings.TrimSuffix(strings.TrimPrefix(path, "/logs/exports/"), suffix)
}

// Check the most recent create request at the HTTP boundary. The metadata column
// is controlled by the mode. Its members are selected locally.
func (f *fakeExport) checkRequestedData(t *testing.T, wantMetadata bool) []string {
	t.Helper()
	if len(f.createBodies) == 0 {
		t.Fatal("no create request captured")
	}
	var fields []string
	if err := json.Unmarshal(f.createBodies[len(f.createBodies)-1]["requested_data"], &fields); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, field := range fields {
		switch field {
		case "metadata":
			count++
		case "prompt", "prompts", "completion", "completions", "request", "response", "messages", "inputs", "outputs", "portkeyHeaders":
			t.Fatalf("create requested_data named content field %q: %v", field, fields)
		}
	}
	if count > 1 || (count == 1) != wantMetadata {
		t.Fatalf("want metadata column present once = %t, got requested_data %v", wantMetadata, fields)
	}
	return fields
}

// exportLine builds a record with personal data and extra gateway fields to
// exercise the output allow-list even if the server returns unrequested fields.
func exportLine(i int, model string) string {
	rec := map[string]any{
		"id": "r" + strconv.Itoa(i), "trace_id": "t" + strconv.Itoa(i),
		"created_at": "2026-06-18T14:23:45Z", "response_time": 1485,
		"response_status_code": 200, "ai_org": "openai", "ai_model": model,
		"cost": 0.3194, "total_units": 1312, "currency": "USD",
		"metadata":       map[string]any{"owner": "a person", "data_classification": "C3"},
		"portkeyHeaders": map[string]any{"x-portkey-config": map[string]any{}},
		"prompt":         "secret",
	}
	b, _ := json.Marshal(rec)
	return string(b) + "\n"
}

// nLines concatenates n export records (same model), the JSONL page body helper.
func nLines(n int, model string) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(exportLine(i, model))
	}
	return b.String()
}

func logsCfg(srv *httptest.Server, settings map[string]string) config.SourceConfig {
	host := srv.Listener.Addr().String() // 127.0.0.1:port — strip the port for the host allow-list
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	s := map[string]string{"workspace_id": "ws-test", "signed_url_allow_hosts": host}
	for k, v := range settings {
		s[k] = v
	}
	return config.SourceConfig{
		Type: "portkey", Enabled: true, BaseURL: srv.URL, SourceInstance: "pk-test",
		Auth:      config.AuthConfig{Header: "x-portkey-api-key", Value: "k"},
		RateLimit: config.RateLimitConfig{RPS: 1000, Burst: 1000},
		HTTP:      config.HTTPConfig{AllowPrivate: true},
		Loops: map[string]config.LoopConfig{"logs_export": {
			Enabled: true, Cadence: config.Duration(time.Minute), Settings: s,
		}},
	}
}

// TestLogsExtraIndexedFieldsInRequestedData: a field promoted via extra_indexed_fields must be merged
// into requested_data so Portkey actually includes it in the export (else the strip allow-lists a field
// the export never carried).
func TestLogsExtraIndexedFieldsInRequestedData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	l := mkLogsLoop(t, logsCfg(srv, map[string]string{"window": "1h", "settle": "10m", "extra_indexed_fields": "cache_status"}), time.Now().UTC())
	found := false
	for _, f := range l.requestedData {
		if f == "cache_status" {
			found = true
		}
	}
	if !found {
		t.Fatalf("extra_indexed_fields must be merged into requested_data; got %v", l.requestedData)
	}
}

func mkLogsLoop(t *testing.T, cfg config.SourceConfig, now time.Time) *logsExportLoop {
	t.Helper()
	src, err := New(cfg, source.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	for _, lp := range src.Loops() {
		if ll, ok := lp.(*logsExportLoop); ok {
			ll.now = func() time.Time { return now }
			return ll
		}
	}
	t.Fatal("no logs_export loop built")
	return nil
}

// drive runs the step machine to completion: it feeds each returned watermark back as the next `since`
// (simulating the scheduler's commit), accumulates emitted Logs, and stops when Time advances past the
// start frontier (window complete) or maxSteps is hit. Returns the collected logs + the final watermark.
func drive(t *testing.T, l *logsExportLoop, start model.Watermark, maxSteps int) ([]model.LogRecord, model.Watermark) {
	t.Helper()
	var logs []model.LogRecord
	wm := start
	for step := 0; step < maxSteps; step++ {
		b, err := l.Collect(context.Background(), wm)
		if err != nil {
			t.Fatalf("step %d: Collect error: %v", step, err)
		}
		logs = append(logs, b.Logs...)
		wm = b.Watermark
		if wm.Time.After(start.Time) || (start.Time.IsZero() && !wm.Time.IsZero()) {
			return logs, wm // window completed (frontier advanced)
		}
	}
	t.Fatalf("did not complete within %d steps (last wm=%+v)", maxSteps, wm)
	return logs, wm
}

// TestLogsCollectHappyPathSinglePage drives a single-page window create→start→poll→download→advance and
// asserts: the right number of content-free records emitted, PII/content stripped, frontier = win_max,
// cursor cleared, and the create request carried no content field.
func TestLogsCollectHappyPathSinglePage(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "gpt-5") })
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)

	logs, wm := drive(t, l, model.Watermark{Time: now.Add(-time.Hour)}, 10)
	if len(logs) != 3 {
		t.Fatalf("emitted %d logs, want 3", len(logs))
	}
	for _, lr := range logs {
		if lr.Body != "" {
			t.Fatalf("Body must be empty, got %q", lr.Body)
		}
		if lr.IndexedAttributes["ai_model"] != "gpt-5" || lr.IndexedAttributes["ai_org"] != "openai" {
			t.Fatalf("indexed attrs wrong: %v", lr.IndexedAttributes)
		}
		for _, banned := range []string{"metadata", "portkeyHeaders", "prompt", "owner", "data_classification"} {
			if _, ok := lr.RecordAttributes[banned]; ok {
				t.Fatalf("content leaked into record attrs: %q", banned)
			}
			if _, ok := lr.IndexedAttributes[banned]; ok {
				t.Fatalf("content leaked into indexed attrs: %q", banned)
			}
		}
	}
	// Window complete: frontier = win_max = now-settle (min(winMin+1h, now-10m)).
	wantWinMax := now.Add(-10 * time.Minute)
	if !wm.Time.Equal(wantWinMax) {
		t.Fatalf("frontier=%v want win_max=%v", wm.Time, wantWinMax)
	}
	if wm.Cursor != "" {
		t.Fatalf("cursor must clear on window completion, got %q", wm.Cursor)
	}
	f.checkRequestedData(t, true)
}

// TestLogsCollectMultiPage: total exceeds one page → multiple sequential export jobs, all emitted, then
// the frontier advances exactly once (when the LAST page completes).
func TestLogsCollectMultiPage(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	// total 5, page_size 2 ⇒ 3 pages (2,2,1). Each page body returns page_size-or-less lines.
	pages := map[int]int{0: 2, 1: 2, 2: 1}
	f := newFakeExport(t, 5, func(page int) string { return nLines(pages[page], "m") })
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m", "page_size": "2", "chunk_max_records": "100"}), now)

	logs, wm := drive(t, l, model.Watermark{Time: now.Add(-time.Hour)}, 40)
	if len(logs) != 5 {
		t.Fatalf("emitted %d logs across pages, want 5", len(logs))
	}
	if !wm.Time.Equal(now.Add(-10 * time.Minute)) {
		t.Fatalf("frontier=%v want win_max", wm.Time)
	}
	if f.seq != 3 {
		t.Fatalf("created %d export jobs, want 3 (one per page)", f.seq)
	}
}

// TestLogsCollectChunkedPage: a single page larger than chunk_max_records is emitted across multiple
// download chunks (bounded memory), and the frontier advances once at the end.
func TestLogsCollectChunkedPage(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 10, func(page int) string { return nLines(10, "m") })
	// page_size 50000 (one page), chunk_max_records 4 ⇒ chunks of 4,4,2 (+ a trailing empty read).
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m", "chunk_max_records": "4"}), now)

	logs, wm := drive(t, l, model.Watermark{Time: now.Add(-time.Hour)}, 40)
	if len(logs) != 10 {
		t.Fatalf("emitted %d logs in chunks, want 10", len(logs))
	}
	if !wm.Time.Equal(now.Add(-10 * time.Minute)) {
		t.Fatalf("frontier=%v want win_max", wm.Time)
	}
}

func TestDownloadAdmissionMatchesObjectRequests(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 5, func(int) string { return nLines(5, "m") })
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m", "chunk_max_records": "2"}), now)
	w := model.Watermark{Time: now.Add(-time.Hour)}
	hits := 0
	for step := range 12 {
		download := l.IsDownload(w)
		b, err := l.Collect(t.Context(), w)
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		got := f.downloadHits
		f.mu.Unlock()
		if download != (got > hits) {
			t.Fatalf("step %d marked download=%v, made %d object requests", step, download, got-hits)
		}
		hits = got
		if b.Watermark.Time.After(w.Time) && hits >= 3 {
			return
		}
		w = b.Watermark
	}
	t.Fatalf("chunked export failed to finish after %d object requests", hits)
}

// TestLogsCollectEmptyWindow: a window with zero matched records advances the frontier cleanly with NO
// logs and NO download (create returns total 0 → skip straight to win_max).
func TestLogsCollectEmptyWindow(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 0, func(page int) string { return "" })
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)

	logs, wm := drive(t, l, model.Watermark{Time: now.Add(-time.Hour)}, 5)
	if len(logs) != 0 {
		t.Fatalf("empty window emitted %d logs, want 0", len(logs))
	}
	if !wm.Time.Equal(now.Add(-10 * time.Minute)) {
		t.Fatalf("frontier=%v want win_max", wm.Time)
	}
	if f.downloadHits != 0 {
		t.Fatalf("empty window must not download, got %d hits", f.downloadHits)
	}
}

// TestLogsCollectNothingSettled: when the window upper bound (now-settle) is not past the lower bound,
// Collect returns empty with NO advance and NO create (nothing has settled yet).
func TestLogsCollectNothingSettled(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 100, func(page int) string { return nLines(100, "m") })
	// since.Time = now-5m, settle 10m ⇒ win_max = now-10m < winMin ⇒ nothing settled.
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)

	b, err := l.Collect(context.Background(), model.Watermark{Time: now.Add(-5 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Logs) != 0 || b.Watermark.Time != now.Add(-5*time.Minute) {
		t.Fatalf("nothing-settled must be empty + no advance, got %+v", b.Watermark)
	}
	if f.seq != 0 {
		t.Fatalf("must not create an export when nothing settled, created %d", f.seq)
	}
}

// TestLogsCollectInProgressNoAdvance: while the job is queued/in_progress, Collect returns empty with the
// cursor UNCHANGED (the loop re-polls next tick; window_lag reflects the in-flight work).
func TestLogsCollectInProgressNoAdvance(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "m") })
	f.pollsUntilSuccess = 2 // first two detail GETs report in_progress
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)

	// idle→created→polling, then a polling tick that returns in_progress (no advance, same cursor).
	wm := model.Watermark{Time: now.Add(-time.Hour)}
	var pollCursor string
	for step := 0; step < 4; step++ {
		b, err := l.Collect(context.Background(), wm)
		if err != nil {
			t.Fatal(err)
		}
		cur := decodeCursor(b.Watermark.Cursor)
		if cur.Phase == phasePolling && b.Watermark.Cursor == wm.Cursor {
			pollCursor = b.Watermark.Cursor // an in-progress re-poll: cursor unchanged
			break
		}
		wm = b.Watermark
	}
	if pollCursor == "" {
		t.Fatal("expected an in_progress poll tick with an unchanged cursor")
	}
}

// TestLogsCollectFailedJobRestarts: a failed export resets the cursor to idle (persisted, non-empty) so
// the next tick re-creates rather than re-polling the dead job — never a silent stall on a dead job.
func TestLogsCollectFailedJobRestarts(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "m") })
	f.failStatus = "failed"
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)

	wm := model.Watermark{Time: now.Add(-time.Hour)}
	// idle(create job-1)→created(start)→polling(failed→resetIdle).
	b1, _ := l.Collect(context.Background(), wm)
	b2, _ := l.Collect(context.Background(), b1.Watermark)
	b3, _ := l.Collect(context.Background(), b2.Watermark)
	cur := decodeCursor(b3.Watermark.Cursor)
	if cur.Phase != phaseIdle {
		t.Fatalf("failed job must reset to idle, got phase %q", cur.Phase)
	}
	if b3.Watermark.Cursor == "" {
		t.Fatal("reset-to-idle cursor must be NON-empty so it persists at the zero frontier and abandons the dead job")
	}
	if !b3.Watermark.Time.Equal(now.Add(-time.Hour)) {
		t.Fatalf("failed job must NOT advance Time, got %v", b3.Watermark.Time)
	}
}

// TestLogsCollectStartLostAckRecovers reproduces the production wedge (eks-test, 2026-06-21): POST /start
// returned a 400/AB01 to the loop AFTER Portkey had already queued the job server-side (a lost ack), so the
// job ran to success while the cursor stayed in `created`. The old code re-issued /start on the now-non-draft
// job every tick (400 AB01 forever), pinning the window. The loop must instead poll on a /start error, see
// the job has left draft, advance to polling, and complete the window.
func TestLogsCollectStartLostAckRecovers(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "m") })
	f.startFailStatus = http.StatusBadRequest // /start always 400s (AB01), as on a job that already started

	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)

	logs, wm := drive(t, l, model.Watermark{Time: now.Add(-time.Hour)}, 10)
	if len(logs) != 3 {
		t.Fatalf("emitted %d logs, want 3 — the loop did not recover from the /start lost-ack", len(logs))
	}
	if !wm.Time.Equal(now.Add(-10 * time.Minute)) {
		t.Fatalf("frontier did not advance to win_max after recovery, got %v", wm.Time)
	}
}

// TestLogsCollectStartGenuineFailureNoFalseAdvance guards the recovery's other arm: a /start error where the
// job is GENUINELY still in draft (the start did not take effect) must surface the error and stay in `created`
// to retry next tick — the recovery poll must never mistake an un-started draft for a started job.
func TestLogsCollectStartGenuineFailureNoFalseAdvance(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "m") })
	f.startFailStatus = http.StatusBadRequest
	f.failStatus = statusDraft // the recovery poll reports the job still in draft (start never landed)

	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)

	wm := model.Watermark{Time: now.Add(-time.Hour)}
	b1, err := l.Collect(context.Background(), wm) // idle→created (create job-1)
	if err != nil {
		t.Fatal(err)
	}
	if cur := decodeCursor(b1.Watermark.Cursor); cur.Phase != phaseCreated {
		t.Fatalf("want phase created after job creation, got %q", cur.Phase)
	}
	b2, err := l.Collect(context.Background(), b1.Watermark) // stepCreated: start 400 + poll says draft → error
	if err == nil {
		t.Fatalf("a genuine start failure (job still draft) must surface the error, not advance; got cursor %q", b2.Watermark.Cursor)
	}
}

// TestLogsCollectStuckJobTimeout: a job still in_progress past job_poll_timeout is cancelled + the window
// restarts from idle (loud, bounded — never blocks the window forever).
func TestLogsCollectStuckJobTimeout(t *testing.T) {
	base := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "m") })
	f.pollsUntilSuccess = 1000 // never succeeds
	cur := base
	clock := &cur
	var reasons []source.IncompleteReason
	src, err := New(logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m", "job_poll_timeout": "2m"}), source.Deps{
		OnDataIncomplete: func(loop, _ string, reason source.IncompleteReason) {
			if loop == "logs_export" {
				reasons = append(reasons, reason)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var l *logsExportLoop
	for _, lp := range src.Loops() {
		l = lp.(*logsExportLoop)
	}
	l.now = func() time.Time { return *clock }

	wm := model.Watermark{Time: base.Add(-time.Hour)}
	b, _ := l.Collect(context.Background(), wm) // idle → created
	wm = b.Watermark
	b, _ = l.Collect(context.Background(), wm) // created → polling (deadline = base+2m)
	wm = b.Watermark
	*clock = base.Add(3 * time.Minute) // advance past the deadline
	b, _ = l.Collect(context.Background(), wm)
	if decodeCursor(b.Watermark.Cursor).Phase != phaseIdle {
		t.Fatalf("stuck job past deadline must reset to idle, got %q", b.Watermark.Cursor)
	}
	if len(reasons) != 1 || reasons[0] != source.IncompleteExportStuck {
		t.Fatalf("stuck job must fire export_stuck, got %v", reasons)
	}
}

// TestLogsCollectRejectsUnlistedSignedURLHost: a download URL whose host is NOT in signed_url_allow_hosts
// is refused before any fetch (SSRF gate) — Collect errors loudly, never fetches.
func TestLogsCollectRejectsUnlistedSignedURLHost(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "m") })
	f.signedURLHost = "evil.example.com:80" // not in the allow-list
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)

	wm := model.Watermark{Time: now.Add(-time.Hour)}
	var lastErr error
	for step := 0; step < 5; step++ {
		b, err := l.Collect(context.Background(), wm)
		if err != nil {
			lastErr = err
			break
		}
		wm = b.Watermark
	}
	if lastErr == nil || !strings.Contains(lastErr.Error(), "signed_url_allow_hosts") {
		t.Fatalf("expected a signed-url host rejection, got %v", lastErr)
	}
	if f.downloadHits != 0 {
		t.Fatalf("must not fetch an unlisted host, got %d hits", f.downloadHits)
	}
}

// TestLogsExportRejectsNonZeroLoopWindow: the loop is snapshot-scheduled (relies on LoopConfig.Window==0),
// so a stray non-zero loops.logs_export.window (e.g. copied from an analytics block) must fail fast —
// otherwise the scheduler would spuriously accelerate ticks and count backfill_unstorable for it.
func TestLogsExportRejectsNonZeroLoopWindow(t *testing.T) {
	cfg := config.SourceConfig{
		Type: "portkey", Enabled: true, BaseURL: "https://api.portkey.ai/v1", SourceInstance: "pk",
		Auth:      config.AuthConfig{Header: "x-portkey-api-key", Value: "k"},
		RateLimit: config.RateLimitConfig{RPS: 1, Burst: 1},
		Loops: map[string]config.LoopConfig{"logs_export": {
			Enabled: true, Cadence: config.Duration(time.Minute),
			Window:   config.Duration(50 * time.Minute), // ← the footgun: must be rejected
			Settings: map[string]string{"workspace_id": "ws", "signed_url_allow_hosts": "h.example.com"},
		}},
	}
	if _, err := New(cfg, source.Deps{}); err == nil {
		t.Fatal("a non-zero loops.logs_export.window must fail fast (snapshot-scheduled loop)")
	}
}

// TestLogsCollectClampsBackfill: a watermark older than max_backfill is clamped to the floor, so the
// created export covers [now-max_backfill, …] — never an unstorable (too-old) span.
func TestLogsCollectWindowPlanning(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, backfill string
		since          time.Time
		start, end     string
	}{
		{name: "first start", backfill: "2h", start: "11:00", end: "11:50"},
		{name: "first start clamped", backfill: "30m", start: "11:30", end: "11:50"},
		{name: "saved position", backfill: "2h", since: now.Add(-90 * time.Minute), start: "10:30", end: "11:30"},
		{name: "unsettled", backfill: "2h", since: now.Add(-10 * time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeExport(t, 0, nil)
			cfg := logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m", "max_backfill": tc.backfill})
			lp := mkLogsLoopDeps(t, cfg, source.Deps{OnDataIncomplete: func(_, _ string, reason source.IncompleteReason) {
				t.Errorf("unexpected incomplete event: %v", reason)
			}}, now)
			since := model.Watermark{Time: tc.since}
			batch, err := lp.Collect(t.Context(), since)
			if err != nil {
				t.Fatal(err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if tc.start == "" {
				if len(f.createBodies) != 0 || batch.Watermark != since {
					t.Fatalf("unsettled window made %d requests and returned %+v, want no request and %+v", len(f.createBodies), batch.Watermark, since)
				}
				return
			}
			if len(f.createBodies) != 1 {
				t.Fatalf("created %d exports, want one", len(f.createBodies))
			}
			var filters struct {
				Start string `json:"time_of_generation_min"`
				End   string `json:"time_of_generation_max"`
			}
			if err := json.Unmarshal(f.createBodies[0]["filters"], &filters); err != nil {
				t.Fatal(err)
			}
			wantStart, wantEnd := "2026-06-20T"+tc.start+":00Z", "2026-06-20T"+tc.end+":00Z"
			if filters.Start != wantStart || filters.End != wantEnd || batch.Watermark.Time.Format(time.RFC3339) != wantEnd {
				t.Fatalf("requested [%s, %s] and committed %v, want [%s, %s] and its end", filters.Start, filters.End, batch.Watermark.Time, wantStart, wantEnd)
			}
		})
	}
}

func TestLogsCollectClampsBackfill(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 1, func(page int) string { return nLines(1, "m") })
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m", "max_backfill": "1h"}), now)

	// since.Time is 10h old — far past the 1h backfill floor.
	_, err := l.Collect(context.Background(), model.Watermark{Time: now.Add(-10 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.createBodies) == 0 {
		t.Fatal("no create captured")
	}
	var filt struct {
		Min string `json:"time_of_generation_min"`
	}
	_ = json.Unmarshal(f.createBodies[0]["filters"], &filt)
	want := now.Add(-time.Hour).UTC().Format(time.RFC3339) // clamped to the floor, not now-10h
	if filt.Min != want {
		t.Fatalf("create window min=%q want clamped floor %q (backfill clamp)", filt.Min, want)
	}
}

// TestLogsCollectFailedJobFiresMetric: a failed export fires the data-incomplete hook (→ a counted,
// alertable self-metric), so a flapping export is visible in metrics, not just logs.
func TestLogsCollectFailedJobFiresMetric(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "m") })
	f.failStatus = "failed"
	var reasons []source.IncompleteReason
	deps := source.Deps{OnDataIncomplete: func(loop, _ string, reason source.IncompleteReason) {
		if loop == "logs_export" {
			reasons = append(reasons, reason)
		}
	}}
	src, err := New(logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), deps)
	if err != nil {
		t.Fatal(err)
	}
	var l *logsExportLoop
	for _, lp := range src.Loops() {
		l = lp.(*logsExportLoop)
	}
	l.now = func() time.Time { return now }

	wm := model.Watermark{Time: now.Add(-time.Hour)}
	for step := 0; step < 3; step++ { // idle→created→polling(failed)
		b, _ := l.Collect(context.Background(), wm)
		wm = b.Watermark
	}
	if len(reasons) != 1 || reasons[0] != source.IncompleteExportFailed {
		t.Fatalf("failed job must fire export_failed, got %v", reasons)
	}
}

// TestLogsCollectTruncatedDownloadErrors: a signed-URL object exceeding the byte cap is a LOUD error
// (retryable), never a silent eof that would advance the window over the dropped tail.
func TestLogsCollectTruncatedDownloadErrors(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(100, "m") }) // ~100 lines body
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), now)
	l.downloadMaxBytes = 50 // far below the body size ⇒ truncation

	wm := model.Watermark{Time: now.Add(-time.Hour)}
	var lastErr error
	for step := 0; step < 5; step++ {
		b, err := l.Collect(context.Background(), wm)
		if err != nil {
			lastErr = err
			break
		}
		wm = b.Watermark
	}
	if lastErr == nil || !strings.Contains(lastErr.Error(), "truncated") {
		t.Fatalf("a truncated download must error loudly, got %v", lastErr)
	}
}

func TestLogsCollectRejectsShortResume(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	first := exportLine(0, "m")
	prefix := first + exportLine(1, "m")
	tailHead := exportLine(2, "m")
	full := prefix + tailHead + exportLine(3, "m")
	for _, tc := range []struct {
		name               string
		partial, shortBody bool
	}{
		{name: "short_200"},
		{name: "incomplete_206", partial: true},
		{name: "short_206_body", partial: true, shortBody: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeExport(t, 4, nil)
			f.serveObject = func(w http.ResponseWriter, r *http.Request) {
				if f.downloadHits > 1 && r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", len(prefix)) {
					t.Errorf("resume requested Range %q, want bytes=%d-", r.Header.Get("Range"), len(prefix))
				}
				if f.downloadHits != 2 {
					http.ServeContent(w, r, "", time.Time{}, strings.NewReader(full))
					return
				}
				if !tc.partial {
					_, _ = w.Write([]byte(first)) // Range ignored; fewer lines than already committed.
					return
				}
				end := len(prefix) + len(tailHead) - 1
				if tc.shortBody {
					end = len(full) - 1 // Range claims the full tail but the body ends cleanly early.
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", len(prefix), end, len(full)))
				w.WriteHeader(http.StatusPartialContent)
				w.(http.Flusher).Flush() // Use chunked transfer so net/http cannot infer a body length.
				_, _ = w.Write([]byte(tailHead))
			}
			l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{
				"window": "1h", "settle": "10m", "page_size": "4", "chunk_max_records": "2",
			}), now)
			start := now.Add(-time.Hour)
			saved := model.Watermark{Time: start}
			var delivered []model.LogRecord
			for range 4 { // create, start, poll, then commit the first chunk
				b, err := l.Collect(t.Context(), saved)
				if err != nil {
					t.Fatal(err)
				}
				saved = b.Watermark
				delivered = append(delivered, b.Logs...)
			}
			if got := idsOf(delivered); !slices.Equal(got, []string{"r0", "r1"}) || !saved.Time.Equal(start) || saved.Cursor == "" {
				t.Fatalf("want committed prefix r0,r1 with unchanged window, got ids %v and watermark %+v", got, saved)
			}
			b, err := l.Collect(t.Context(), saved)
			if err == nil {
				t.Fatalf("short resumed download returned success: ids %v, watermark %+v", idsOf(b.Logs), b.Watermark)
			}
			if len(b.Logs) != 0 || b.Watermark != (model.Watermark{}) {
				t.Fatalf("short resumed download must not return logs or a checkpoint: %+v", b)
			}
			b, err = l.Collect(t.Context(), saved)
			if err != nil {
				t.Fatalf("retry from saved watermark: %v", err)
			}
			if got := idsOf(b.Logs); !slices.Equal(got, []string{"r2", "r3"}) || !b.Watermark.Time.Equal(now.Add(-10*time.Minute)) || b.Watermark.Cursor != "" {
				t.Fatalf("retry must deliver r2,r3 once and finish the window, got ids %v and watermark %+v", got, b.Watermark)
			}
		})
	}
}

// TestLogsCollectCompletesWindowWithOversizeLine (issue #35): a window whose page contains a single
// over-long JSONL line must NOT wedge (the old bufio.Scanner ErrTooLong bug retried the same offset
// forever). The over-long line is skipped loudly (line_oversize count), the good lines around it are
// emitted, and the window frontier advances to completion.
func TestLogsCollectCompletesWindowWithOversizeLine(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	big := `{"id":"big","pad":"` + strings.Repeat("x", 4096) + `"}` + "\n"
	body := exportLine(0, "m") + big + exportLine(2, "m")
	f := newFakeExport(t, 3, func(int) string { return body })
	var reasons []source.IncompleteReason
	deps := source.Deps{OnDataIncomplete: func(loop, _ string, reason source.IncompleteReason) {
		if loop == "logs_export" {
			reasons = append(reasons, reason)
		}
	}}
	l := mkLogsLoopDeps(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), deps, now)
	l.maxLineBytes = 1024

	start := model.Watermark{Time: now.Add(-time.Hour)}
	logs, wm := drive(t, l, start, 20)
	if len(logs) != 2 {
		t.Fatalf("emitted %d logs, want 2 (over-long line skipped, window still completes)", len(logs))
	}
	if !wm.Time.After(start.Time) {
		t.Fatalf("window frontier must advance past the over-long line (no wedge), got %v", wm.Time)
	}
	if len(reasons) != 1 || reasons[0] != source.IncompleteLineOversize {
		t.Fatalf("over-long line must fire line_oversize, got %v", reasons)
	}
}

// TestLogsCollectResumesInFlightJobAcrossLeaderChange: a NEW loop instance (simulating a new leader)
// handed the persisted cursor RESUMES the in-flight job (polls/downloads the SAME job id) rather than
// creating a new one — idempotent failover.
func TestLogsCollectResumesInFlightJobAcrossLeaderChange(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(page int) string { return nLines(3, "m") })
	cfg := logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"})
	l1 := mkLogsLoop(t, cfg, now)

	// Leader 1: idle→created→polling, then crash. Capture the polling cursor.
	wm := model.Watermark{Time: now.Add(-time.Hour)}
	b, _ := l1.Collect(context.Background(), wm) // create job-1
	wm = b.Watermark
	b, _ = l1.Collect(context.Background(), wm) // start
	wm = b.Watermark
	cur := decodeCursor(wm.Cursor)
	if cur.Phase != phasePolling || cur.JobID != "job-1" {
		t.Fatalf("expected polling job-1, got %+v", cur)
	}
	createdBefore := f.seq

	// Leader 2: a fresh loop resumes from the SAME cursor and drives to completion.
	l2 := mkLogsLoop(t, cfg, now)
	logs, _ := drive(t, l2, wm, 10)
	if len(logs) != 3 {
		t.Fatalf("resumed leader emitted %d logs, want 3", len(logs))
	}
	if f.seq != createdBefore {
		t.Fatalf("resume must NOT create a new job (created %d→%d) — it resumes job-1", createdBefore, f.seq)
	}
}

// TestLogsCollectOversizeWindowParksNoOrphanSpam (#141): a window whose page count exceeds
// max_pages_per_window must create the draft export AT MOST ONCE, then re-raise the loud stall each tick
// from the parked cursor WITHOUT creating another orphaned draft (Portkey can't delete a draft, so
// re-creating every tick spams orphans + burns a rate token). The stall stays loud (error + no advance)
// and recovers once `window` is shrunk.
func TestLogsCollectOversizeWindowParksNoOrphanSpam(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 10, func(int) string { return nLines(2, "m") }) // total 10
	var reasons []source.IncompleteReason
	deps := source.Deps{OnDataIncomplete: func(loop, _ string, reason source.IncompleteReason) {
		if loop == "logs_export" {
			reasons = append(reasons, reason)
		}
	}}
	// page_size 2, total 10 ⇒ 5 pages > max_pages_per_window 1. since.Time = now-2h ⇒ a FULL, stable window.
	l := mkLogsLoopDeps(t, logsCfg(f.srv, map[string]string{
		"window": "1h", "settle": "10m", "page_size": "2", "max_pages_per_window": "1",
	}), deps, now)

	wm := model.Watermark{Time: now.Add(-2 * time.Hour)}
	b, err := l.Collect(ctx, wm) // idle → create job-1 → park (blocked)
	if err != nil {
		t.Fatalf("entering blocked must persist the marker via a non-error batch, got %v", err)
	}
	if f.seq != 1 {
		t.Fatalf("want exactly one create on entering blocked, got %d", f.seq)
	}
	if decodeCursor(b.Watermark.Cursor).Phase != phaseBlocked {
		t.Fatalf("want phase blocked, got %q", decodeCursor(b.Watermark.Cursor).Phase)
	}
	if !b.Watermark.Time.Equal(wm.Time) {
		t.Fatalf("blocked window must NOT advance the frontier, got %v", b.Watermark.Time)
	}
	blocked := b.Watermark // the persisted blocked cursor the scheduler re-pulls with each tick

	// Several blocked ticks: each re-raises the loud error and creates NO new draft.
	for i := range 5 {
		if _, err := l.Collect(ctx, blocked); err == nil || !strings.Contains(err.Error(), "max_pages_per_window") {
			t.Fatalf("tick %d: blocked window must re-raise the loud max_pages_per_window error, got %v", i, err)
		}
	}
	if f.seq != 1 {
		t.Fatalf("blocked window must NOT re-create a draft every tick; got %d creates (orphan spam)", f.seq)
	}
	if len(reasons) != 1 || reasons[0] != source.IncompleteWindowOversize {
		t.Fatalf("the oversize window must fire exactly one window_oversize metric (on entry), got %v", reasons)
	}

	// Recovery: operator shrinks `window` (and the smaller window now fits the page cap).
	l.window = 30 * time.Minute
	l.maxPagesPerWindow = 100
	b2, err := l.Collect(ctx, blocked) // stepBlocked: window bounds changed → clear the block to idle
	if err != nil {
		t.Fatal(err)
	}
	if decodeCursor(b2.Watermark.Cursor).Phase != phaseIdle {
		t.Fatalf("a changed window must clear the block back to idle, got %q", decodeCursor(b2.Watermark.Cursor).Phase)
	}
	b3, err := l.Collect(ctx, b2.Watermark) // idle → create the new (smaller) window → proceed
	if err != nil {
		t.Fatal(err)
	}
	if f.seq != 2 {
		t.Fatalf("recovery must create the new window's export exactly once, got %d total creates", f.seq)
	}
	if decodeCursor(b3.Watermark.Cursor).Phase != phaseCreated {
		t.Fatalf("recovered window must proceed to created, got %q", decodeCursor(b3.Watermark.Cursor).Phase)
	}
}

// TestLogsCollectOversizeFirstWindowParksAsClockMoves (#810): with no saved position the window start
// comes from the clock, so it moves between checks. A parked window must still make one draft export and
// one window_oversize count, stay loud, and be re-planned once `window` is shrunk.
func TestLogsCollectOversizeFirstWindowParksAsClockMoves(t *testing.T) {
	for name, maxBackfill := range map[string]string{
		"start from window":       "24h",
		"start from max_backfill": "40m",
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
			f := newFakeExport(t, 10, func(int) string { return nLines(2, "m") })
			var reasons []source.IncompleteReason
			deps := source.Deps{OnDataIncomplete: func(_, _ string, reason source.IncompleteReason) {
				reasons = append(reasons, reason)
			}}
			// page_size 2, total 10: 5 pages against a limit of 1.
			l := mkLogsLoopDeps(t, logsCfg(f.srv, map[string]string{
				"window": "1h", "settle": "10m", "max_backfill": maxBackfill, "page_size": "2", "max_pages_per_window": "1",
			}), deps, now)
			l.now = func() time.Time { return now }

			// The scheduler saves the watermark of a check that succeeds and keeps the old one on an error.
			var wm model.Watermark
			const checks = 20
			loud := 0
			for range checks {
				b, err := l.Collect(ctx, wm)
				if err == nil {
					wm = b.Watermark
				} else if strings.Contains(err.Error(), "max_pages_per_window") {
					loud++
				} else {
					t.Fatal(err)
				}
				now = now.Add(time.Minute)
			}
			if f.seq != 1 {
				t.Fatalf("%d checks of one oversize first window made %d export jobs, want 1", checks, f.seq)
			}
			if loud != checks-1 {
				t.Fatalf("every check after the first must report the parked window, got %d of %d", loud, checks-1)
			}
			if len(reasons) != 1 || reasons[0] != source.IncompleteWindowOversize {
				t.Fatalf("OnDataIncomplete = %v, want exactly one window_oversize", reasons)
			}

			// The operator shrinks `window` and the smaller window fits in one page.
			l.window = 30 * time.Minute
			f.total = 2
			logs, done := drive(t, l, wm, 10)
			if f.seq != 2 || len(logs) != 2 {
				t.Fatalf("recovery made %d export jobs in total and %d records, want 2 and 2", f.seq, len(logs))
			}
			if want := now.Add(-10 * time.Minute); !done.Time.Equal(want) {
				t.Fatalf("recovered window ended at %s, want the settled cutoff %s", done.Time, want)
			}
		})
	}
}

// mkLogsLoopDeps mirrors mkLogsLoop but injects source.Deps (for hook assertions).
func mkLogsLoopDeps(t *testing.T, cfg config.SourceConfig, deps source.Deps, now time.Time) *logsExportLoop {
	t.Helper()
	src, err := New(cfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, lp := range src.Loops() {
		if ll, ok := lp.(*logsExportLoop); ok {
			ll.now = func() time.Time { return now }
			return ll
		}
	}
	t.Fatal("no logs_export loop built")
	return nil
}

// TestLogsExportAuthErrorFiresHook: a 401 on the create lifecycle call fires Deps.OnAuthError with
// (logs_export, <instance>) — the credential-failure signal the logs lifecycle previously lacked.
func TestLogsExportAuthErrorFiresHook(t *testing.T) {
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 0, func(int) string { return "" })
	f.httpStatusOverride = 401 // every control-plane call returns 401
	var auth [][2]string
	deps := source.Deps{OnAuthError: func(loop, s string) { auth = append(auth, [2]string{loop, s}) }}
	l := mkLogsLoopDeps(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}), deps, now)
	// One Collect step attempts createExport → 401 → lifecycle fires the hook then returns the error.
	if _, err := l.Collect(context.Background(), model.Watermark{}); !errors.Is(err, source.ErrAuth) {
		t.Fatalf("a 401 lifecycle failure must wrap source.ErrAuth [#537], got %v", err)
	}
	if len(auth) != 1 || auth[0] != [2]string{"logs_export", "pk-test"} {
		t.Fatalf("OnAuthError want one (logs_export,pk-test), got %v", auth)
	}
}

// TestLogsExportExactMultiplePageCompletes: a page whose line count is an exact multiple of
// chunk_max_records completes without an extra Range request. The fake serves the object with
// http.ServeContent, which answers a Range at the object length with 416 as an RFC 7233 store does.
func TestLogsExportExactMultiplePageCompletes(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 8, func(int) string { return nLines(8, "m") })
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m", "chunk_max_records": "4"}), now)
	start := model.Watermark{Time: now.Add(-time.Hour)}
	wm := start
	emitted := 0
	for step := 0; step < 30; step++ {
		b, err := l.Collect(context.Background(), wm)
		if err != nil {
			t.Fatalf("step %d: Collect error: %v", step, err)
		}
		emitted += len(b.Logs)
		wm = b.Watermark
		if wm.Time.After(start.Time) {
			if emitted != 8 {
				t.Fatalf("emitted %d records, want 8", emitted)
			}
			return
		}
	}
	t.Fatalf("window never completed: cursor=%s", wm.Cursor)
}

// TestLogsExportParkedAtEndOfObjectRecovers: a checkpoint written by a release that left the byte cursor at
// the end of the object (eof=false on an exact-multiple chunk) recovers on its own (416 handled as eof).
func TestLogsExportParkedAtEndOfObjectRecovers(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	body := nLines(8, "m")
	f := newFakeExport(t, 8, func(int) string { return body })
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m", "chunk_max_records": "4"}), now)
	f.jobs["job-parked"] = &fakeJob{page: 0, status: statusSuccess}
	cur := exportCursor{Phase: phaseDownloading, JobID: "job-parked", WinMin: "2026-06-19T10:00:00Z",
		WinMax: "2026-06-19T11:00:00Z", Pages: 1, TotalRecords: 8, PageOffsetDone: 8, PageByteOffset: int64(len(body))}
	start := model.Watermark{Time: now.Add(-2 * time.Hour), Cursor: cur.encode()}
	b, err := l.Collect(context.Background(), start)
	if err != nil {
		t.Fatalf("parked checkpoint must recover, got %v", err)
	}
	if !b.Watermark.Time.After(start.Time) {
		t.Fatalf("watermark did not advance: %+v", b.Watermark)
	}
}

// lostJobFixture builds a loop whose persisted cursor is in phase with a job id the control plane does not
// know, and records every OnDataIncomplete reason.
func lostJobFixture(t *testing.T, phase string, mut func(*fakeExport), pollDeadline string) (*logsExportLoop, *[]string, model.Watermark) {
	t.Helper()
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	f := newFakeExport(t, 3, func(int) string { return nLines(3, "m") })
	if mut != nil {
		mut(f)
	}
	var events []string
	l := mkLogsLoopDeps(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}),
		source.Deps{OnDataIncomplete: func(_, _ string, r source.IncompleteReason) { events = append(events, string(r)) }}, now)
	cur := exportCursor{Phase: phase, JobID: "job-gone", WinMin: "2026-06-19T10:00:00Z",
		WinMax: "2026-06-19T11:00:00Z", Pages: 1, TotalRecords: 3, PollDeadline: pollDeadline}
	return l, &events, model.Watermark{Time: now.Add(-2 * time.Hour), Cursor: cur.encode()}
}

func assertResetIdle(t *testing.T, b model.Batch, err error, events *[]string, want source.IncompleteReason, since model.Watermark) {
	t.Helper()
	if err != nil {
		t.Fatalf("a lost job must restart the window, not error: %v", err)
	}
	if got := decodeCursor(b.Watermark.Cursor).Phase; got != phaseIdle {
		t.Fatalf("cursor phase = %q, want idle", got)
	}
	if !b.Watermark.Time.Equal(since.Time) {
		t.Fatalf("watermark time moved to %s; a restart must keep %s", b.Watermark.Time, since.Time)
	}
	if len(*events) != 1 || (*events)[0] != string(want) {
		t.Fatalf("OnDataIncomplete = %v, want exactly [%s]", *events, want)
	}
}

// TestLogsExportLostJobPolling: a poll answered 404 (unknown job; the fake default) or 410 resets the
// cursor to idle and counts export_failed once (AC1).
func TestLogsExportLostJobPolling(t *testing.T) {
	for _, code := range []int{0, http.StatusNotFound, http.StatusGone} {
		t.Run(fmt.Sprintf("status_%d", code), func(t *testing.T) {
			l, events, since := lostJobFixture(t, phasePolling, func(f *fakeExport) { f.pollStatusCode = code }, "2026-06-19T10:30:00Z")
			b, err := l.Collect(context.Background(), since)
			assertResetIdle(t, b, err, events, source.IncompleteExportFailed, since)
		})
	}
}

// TestLogsExportLostJobDownloadURL: the download-URL call answered 404 or 410 resets and counts once (AC2).
func TestLogsExportLostJobDownloadURL(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusGone} {
		t.Run(fmt.Sprintf("status_%d", code), func(t *testing.T) {
			l, events, since := lostJobFixture(t, phaseDownloading, func(f *fakeExport) { f.downloadStatusCode = code }, "")
			b, err := l.Collect(context.Background(), since)
			assertResetIdle(t, b, err, events, source.IncompleteExportFailed, since)
		})
	}
}

// TestLogsExportLostJobRecoveryPoll: a /start error whose recovery poll finds the job gone resets and counts once.
func TestLogsExportLostJobRecoveryPoll(t *testing.T) {
	l, events, since := lostJobFixture(t, phaseCreated, func(f *fakeExport) { f.startFailStatus = http.StatusBadRequest }, "")
	b, err := l.Collect(context.Background(), since)
	assertResetIdle(t, b, err, events, source.IncompleteExportFailed, since)
}

// TestLogsExportLostJobRecoveryPollStillDraftKeepsStartError: the lost-ACK recovery is unchanged; a poll that
// shows a draft keeps returning the original start error.
func TestLogsExportLostJobRecoveryPollStillDraftKeepsStartError(t *testing.T) {
	l, events, since := lostJobFixture(t, phaseCreated, func(f *fakeExport) {
		f.startFailStatus = http.StatusBadRequest
		f.jobs["job-gone"] = &fakeJob{status: statusDraft}
		f.failStatus = statusDraft // the fake reports this status from every job poll
	}, "")
	if _, err := l.Collect(context.Background(), since); err == nil || len(*events) != 0 {
		t.Fatalf("want the start error and no event, got err=%v events=%v", err, *events)
	}
}

// TestLogsExportLostJobPollPersistentFailurePastDeadline: a poll that keeps failing with a 5xx once
// PollDeadline has passed restarts the window as export_stuck (AC3).
func TestLogsExportLostJobPollPersistentFailurePastDeadline(t *testing.T) {
	l, events, since := lostJobFixture(t, phasePolling, func(f *fakeExport) { f.pollStatusCode = http.StatusServiceUnavailable }, "2026-06-19T10:30:00Z")
	b, err := l.Collect(context.Background(), since)
	assertResetIdle(t, b, err, events, source.IncompleteExportStuck, since)
}

// TestLogsExportPollErrorBeforeDeadlineKeepsCursor: 401, 403, 429 and 5xx before the deadline stay an error
// with no event and no cursor change (AC4); a 404 on the download-URL call is the only lost-job signal there.
func TestLogsExportPollErrorBeforeDeadlineKeepsCursor(t *testing.T) {
	for _, code := range []int{401, 403, 429, 500, 503} {
		t.Run(fmt.Sprintf("status_%d", code), func(t *testing.T) {
			l, events, since := lostJobFixture(t, phasePolling, func(f *fakeExport) { f.pollStatusCode = code }, "2026-06-19T13:00:00Z")
			b, err := l.Collect(context.Background(), since)
			if err == nil {
				t.Fatalf("want an error, got batch %+v", b)
			}
			if code == http.StatusTooManyRequests &&
				(!strings.Contains(err.Error(), "status 429") || errors.Is(err, source.ErrQuotaExceeded) || errors.Is(err, source.ErrAuth)) {
				t.Fatalf("logs_export 429 must be a plain retryable status error, got %v", err)
			}
			if len(*events) != 0 || b.Watermark != (model.Watermark{}) {
				t.Fatalf("an error tick must not advance or count: events=%v wm=%+v", *events, b.Watermark)
			}
		})
	}
	for _, code := range []int{401, 403, 429, 500} {
		t.Run(fmt.Sprintf("download_status_%d", code), func(t *testing.T) {
			l, events, since := lostJobFixture(t, phaseDownloading, func(f *fakeExport) { f.downloadStatusCode = code }, "")
			if _, err := l.Collect(context.Background(), since); err == nil || len(*events) != 0 {
				t.Fatalf("want error and no event, got err=%v events=%v", err, *events)
			}
		})
	}
}

// TestLogsExportCreateResponseSchema: a create response that loses total or id is a loud error plus the
// schema-changed capability state, never an empty window or an orphan draft per tick. Fixtures are raw JSON
// strings, not encoded from createExportResp, so a field rename on the vendor side is what is under test.
func TestLogsExportCreateResponseSchema(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	mk := func(t *testing.T, raw string) (*logsExportLoop, *fakeExport, *[]string) {
		f := newFakeExport(t, 10, func(int) string { return nLines(1, "m") })
		f.createRaw = raw
		var caps []string
		l := mkLogsLoopDeps(t, logsCfg(f.srv, map[string]string{"window": "1h", "settle": "10m"}),
			source.Deps{OnCapability: func(loop, _, graph string, st source.CapabilityState) {
				caps = append(caps, loop+"/"+graph+"/"+string(st))
			}}, now)
		return l, f, &caps
	}
	wantCap := "logs_export/logs/exports/" + string(source.CapabilitySchemaChanged)
	start := model.Watermark{Time: now.Add(-time.Hour)}

	t.Run("missing total", func(t *testing.T) {
		l, _, caps := mk(t, `{"id":"job-1","object":"export","total_records":1234}`)
		b, err := l.Collect(context.Background(), start)
		if err == nil {
			t.Fatalf("a create response with no total must error, got watermark %+v", b.Watermark)
		}
		if b.Watermark != (model.Watermark{}) || len(b.Logs) != 0 {
			t.Fatalf("an error tick must not advance: %+v", b)
		}
		if len(*caps) != 1 || (*caps)[0] != wantCap {
			t.Fatalf("OnCapability = %v, want exactly [%s]", *caps, wantCap)
		}
	})
	t.Run("missing id", func(t *testing.T) {
		l, f, caps := mk(t, `{"export_id":"job-1","total":10}`)
		for i := 0; i < 2; i++ {
			if _, err := l.Collect(context.Background(), start); err == nil {
				t.Fatalf("tick %d: a create response with no id must error", i)
			}
		}
		if f.seq > 2 {
			t.Fatalf("%d create calls over 2 ticks; want at most one per tick and no cursor written", f.seq)
		}
		if len(*caps) != 2 {
			t.Fatalf("each failing tick fires the capability, got %v", *caps)
		}
		for _, c := range *caps {
			if c != wantCap {
				t.Fatalf("OnCapability = %v, want only %s", *caps, wantCap)
			}
		}
	})
	t.Run("genuine total 0", func(t *testing.T) {
		l, _, caps := mk(t, `{"id":"job-1","object":"export","total":0}`)
		b, err := l.Collect(context.Background(), start)
		if err != nil {
			t.Fatal(err)
		}
		if !b.Watermark.Time.Equal(now.Add(-10 * time.Minute)) {
			t.Fatalf("empty settled window must advance to the window end, got %s", b.Watermark.Time)
		}
		if len(*caps) != 0 {
			t.Fatalf("no capability for a well-formed response, got %v", *caps)
		}
	})
}

// TestLogsExportBackfillSkipCounted: a watermark older than max_backfill fires backfill_skipped once, on the
// tick that goes on to create the export (AC1); an unsettled tick fires nothing (AC2); a zero watermark has
// no span to skip (AC3).
func TestLogsExportBackfillSkipCounted(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	mk := func(t *testing.T, settings map[string]string) (*logsExportLoop, *fakeExport, *[]string) {
		f := newFakeExport(t, 1, func(int) string { return nLines(1, "m") })
		var events []string
		l := mkLogsLoopDeps(t, logsCfg(f.srv, settings),
			source.Deps{OnDataIncomplete: func(_, _ string, r source.IncompleteReason) { events = append(events, string(r)) }}, now)
		return l, f, &events
	}
	t.Run("old watermark creates the export and counts once", func(t *testing.T) {
		l, f, events := mk(t, map[string]string{"window": "1h", "settle": "10m", "max_backfill": "1h"})
		if _, err := l.Collect(context.Background(), model.Watermark{Time: now.Add(-10 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if f.seq != 1 {
			t.Fatalf("want the export created on this tick, got %d creates", f.seq)
		}
		if len(*events) != 1 || (*events)[0] != string(source.IncompleteBackfillSkipped) {
			t.Fatalf("OnDataIncomplete = %v, want exactly [backfill_skipped]", *events)
		}
	})
	t.Run("unsettled tick counts nothing", func(t *testing.T) {
		// A watermark older than the floor whose clamped window has not settled: floor = now-5m is inside the
		// settle gap (now-10m), so winMax <= winMin. Set directly: config validation rejects this combination.
		l, f, events := mk(t, map[string]string{"window": "1h", "settle": "10m", "max_backfill": "1h"})
		l.maxBackfill = 5 * time.Minute
		wm := model.Watermark{Time: now.Add(-10 * time.Hour)}
		if _, err := l.Collect(context.Background(), wm); err != nil {
			t.Fatal(err)
		}
		if f.seq != 0 || len(*events) != 0 {
			t.Fatalf("unsettled tick: creates=%d events=%v", f.seq, *events)
		}
	})
	t.Run("zero watermark counts nothing", func(t *testing.T) {
		l, f, events := mk(t, map[string]string{"window": "1h", "settle": "10m", "max_backfill": "1h"})
		if _, err := l.Collect(context.Background(), model.Watermark{}); err != nil {
			t.Fatal(err)
		}
		if f.seq != 1 || len(*events) != 0 {
			t.Fatalf("zero watermark: creates=%d events=%v", f.seq, *events)
		}
	})
}
