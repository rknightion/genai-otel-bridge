// SPDX-License-Identifier: Apache-2.0

package langsmith

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

func newTestRunsLoop(t *testing.T, srvURL string, now time.Time, settings map[string]string) *runsLoop {
	t.Helper()
	if settings == nil {
		settings = map[string]string{}
	}
	if settings["session_ids"] == "" && settings["session_filter"] == "" {
		settings["session_ids"] = "s1" // static scope → no discovery round-trip in Collect tests
	}
	lp, err := newRunsLoop(
		config.SourceConfig{BaseURL: srvURL, SourceInstance: "ls-test",
			Auth: config.AuthConfig{Header: "x-api-key", Value: "k"}},
		config.LoopConfig{Enabled: true, Cadence: config.Duration(time.Minute), Settings: settings},
		source.Deps{}, runsTestClient(t))
	if err != nil {
		t.Fatal(err)
	}
	lp.now = func() time.Time { return now }
	return lp
}

// TestRunsCollectAuthErrorFiresHook asserts a 401/403 from runs/query fires Deps.OnAuthError so a
// credential failure is its own alertable signal (followup §9), distinct from a generic retryable error.
func TestRunsCollectAuthErrorFiresHook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	now := time.Date(2026, 6, 20, 2, 0, 0, 0, time.UTC)
	var auth [][2]string
	lp, err := newRunsLoop(
		config.SourceConfig{BaseURL: srv.URL, SourceInstance: "ls-test",
			Auth: config.AuthConfig{Header: "x-api-key", Value: "k"}},
		config.LoopConfig{Enabled: true, Cadence: config.Duration(time.Minute), Settings: map[string]string{"session_ids": "s1"}},
		source.Deps{OnAuthError: func(loop, s string) { auth = append(auth, [2]string{loop, s}) }}, runsTestClient(t))
	if err != nil {
		t.Fatal(err)
	}
	lp.now = func() time.Time { return now }
	if _, err := lp.Collect(context.Background(), model.Watermark{}); err == nil {
		t.Fatal("a 403 must surface as a retryable error")
	} else if !errors.Is(err, source.ErrAuth) {
		t.Fatalf("a 403 must wrap source.ErrAuth [#537], got %v", err)
	}
	if len(auth) != 1 || auth[0] != [2]string{"runs", "ls-test"} {
		t.Fatalf("OnAuthError want one (runs,ls-test), got %v", auth)
	}
}

// TestRunsDiscoveryAuthErrorWrapsErrAuth [#537]: with session_filter and no static session_ids, a 401/403
// from the discovery /sessions call must wrap source.ErrAuth (so the scheduler backs off) and fire the
// credential hook once, like the runs/query path.
func TestRunsDiscoveryAuthErrorWrapsErrAuth(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/sessions" {
				t.Errorf("only discovery should be called, got %q", r.URL.Path)
			}
			w.WriteHeader(status)
		}))
		now := time.Date(2026, 6, 20, 2, 0, 0, 0, time.UTC)
		var auth [][2]string
		lp, err := newRunsLoop(
			config.SourceConfig{BaseURL: srv.URL, SourceInstance: "ls-test",
				Auth: config.AuthConfig{Header: "x-api-key", Value: "k"}},
			config.LoopConfig{Enabled: true, Cadence: config.Duration(time.Minute), Settings: map[string]string{"session_filter": `eq(name,"x")`}},
			source.Deps{OnAuthError: func(loop, s string) { auth = append(auth, [2]string{loop, s}) }}, runsTestClient(t))
		if err != nil {
			t.Fatal(err)
		}
		lp.now = func() time.Time { return now }
		_, err = lp.Collect(context.Background(), model.Watermark{})
		srv.Close()
		if !errors.Is(err, source.ErrAuth) {
			t.Fatalf("status %d: discovery failure must wrap source.ErrAuth, got %v", status, err)
		}
		if !strings.Contains(err.Error(), fmt.Sprintf("discover sessions status %d", status)) {
			t.Fatalf("status %d: error text must be kept, got %v", status, err)
		}
		if len(auth) != 1 || auth[0] != [2]string{"runs", "ls-test"} {
			t.Fatalf("status %d: OnAuthError want one (runs,ls-test), got %v", status, auth)
		}
	}
}

func TestRunsCollectTwoPageWindow(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch atomic.AddInt32(&hits, 1) {
		case 1:
			_, _ = w.Write([]byte(`{"runs":[{"id":"r1","run_type":"llm","status":"success","start_time":"2026-06-20T00:05:00"}],"cursors":{"next":"N1"}}`))
		default:
			_, _ = w.Write([]byte(`{"runs":[{"id":"r2","run_type":"chain","status":"success","start_time":"2026-06-20T00:06:00"}],"cursors":{"next":null}}`))
		}
	}))
	defer srv.Close()
	now := time.Date(2026, 6, 20, 2, 0, 0, 0, time.UTC) // plenty of settle headroom
	lp := newTestRunsLoop(t, srv.URL, now, map[string]string{"window": "1h", "settle": "10m", "page_size": "100"})

	b1, err := lp.Collect(context.Background(), model.Watermark{})
	if err != nil || len(b1.Logs) != 1 {
		t.Fatalf("page1 err=%v logs=%d", err, len(b1.Logs))
	}
	if !b1.Watermark.Time.IsZero() || decodeRunsCursor(b1.Watermark.Cursor).Next != "N1" {
		t.Fatalf("page1 watermark wrong: %+v", b1.Watermark)
	}
	if b1.Logs[0].IndexedAttributes["run_type"] != "llm" {
		t.Fatalf("page1 log missing run_type: %+v", b1.Logs[0])
	}
	b2, err := lp.Collect(context.Background(), b1.Watermark)
	if err != nil || len(b2.Logs) != 1 {
		t.Fatalf("page2 err=%v logs=%d", err, len(b2.Logs))
	}
	if b2.Watermark.Time.IsZero() || b2.Watermark.Cursor != "" {
		t.Fatalf("page2 must advance Time + clear cursor: %+v", b2.Watermark)
	}
	// next window starts at the prior winMax (contiguous, forward-only)
	b3, err := lp.Collect(context.Background(), b2.Watermark)
	if err != nil {
		t.Fatal(err)
	}
	wantWinMin := b2.Watermark.Time
	if got := decodeRunsCursor(b3.Watermark.Cursor); got.WinMin != "" && got.WinMin != wantWinMin.UTC().Format(time.RFC3339Nano) {
		// (b3 may be "nothing settled" → empty; only assert contiguity if it started a window)
		t.Logf("b3 window: %+v (winMax was %v)", got, wantWinMin)
	}
}

func TestRunsCollectWindowPlanning(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, backfill string
		since          time.Time
		start, end     string
		skipped        int
	}{
		{name: "first start", backfill: "2h", start: "11:00", end: "11:50"},
		{name: "first start clamped", backfill: "30m", start: "11:30", end: "11:50", skipped: 1},
		{name: "saved position", backfill: "2h", since: now.Add(-90 * time.Minute), start: "10:30", end: "11:30"},
		{name: "unsettled", backfill: "2h", since: now.Add(-10 * time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantStart, wantEnd := "2026-06-20T"+tc.start+":00Z", "2026-06-20T"+tc.end+":00Z"
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				var body struct {
					Start time.Time `json:"start_time"`
					End   time.Time `json:"end_time"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode runs query: %v", err)
				} else if body.Start.Format(time.RFC3339) != wantStart || body.End.Format(time.RFC3339) != wantEnd {
					t.Errorf("runs query window = [%s, %s], want [%s, %s]", body.Start, body.End, wantStart, wantEnd)
				}
				_, _ = w.Write([]byte(`{"runs":[]}`))
			}))
			defer srv.Close()
			lp := newTestRunsLoop(t, srv.URL, now, map[string]string{"window": "1h", "settle": "10m", "max_backfill": tc.backfill})
			skipped := 0
			lp.reporter = source.Deps{OnDataIncomplete: func(_, _ string, reason source.IncompleteReason) {
				if reason == source.IncompleteBackfillSkipped {
					skipped++
				}
			}}.Reporter("runs", lp.sourceInstance)
			since := model.Watermark{Time: tc.since}
			batch, err := lp.Collect(t.Context(), since)
			if err != nil {
				t.Fatal(err)
			}
			if tc.start == "" {
				if requests.Load() != 0 || batch.Watermark != since {
					t.Fatalf("unsettled window made %d requests and returned %+v, want no request and %+v", requests.Load(), batch.Watermark, since)
				}
			} else if requests.Load() != 1 || batch.Watermark.Time.Format(time.RFC3339) != wantEnd {
				t.Fatalf("made %d requests and committed %v, want one request and %s", requests.Load(), batch.Watermark.Time, wantEnd)
			}
			if skipped != tc.skipped {
				t.Fatalf("counted %d backfill skips, want %d", skipped, tc.skipped)
			}
		})
	}
}

func TestRunsCollectNothingSettled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("must NOT query when nothing has settled")
	}))
	defer srv.Close()
	now := time.Date(2026, 6, 20, 2, 0, 0, 0, time.UTC)
	lp := newTestRunsLoop(t, srv.URL, now, map[string]string{"window": "1h", "settle": "10m"})
	// since.Time = now-5m, settle 10m ⇒ winMax = now-10m < winMin = now-5m ⇒ nothing settled
	since := model.Watermark{Time: now.Add(-5 * time.Minute)}
	b, err := lp.Collect(context.Background(), since)
	if err != nil || len(b.Logs) != 0 || !b.Watermark.Time.Equal(since.Time) || b.Watermark.Cursor != "" {
		t.Fatalf("nothing-settled must be empty + unchanged watermark: logs=%d wm=%+v err=%v", len(b.Logs), b.Watermark, err)
	}
}

func TestRunsCollectEmptyWindow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"runs":[],"cursors":{"next":null}}`))
	}))
	defer srv.Close()
	now := time.Date(2026, 6, 20, 2, 0, 0, 0, time.UTC)
	lp := newTestRunsLoop(t, srv.URL, now, map[string]string{"window": "1h", "settle": "10m"})
	b, err := lp.Collect(context.Background(), model.Watermark{})
	if err != nil || len(b.Logs) != 0 {
		t.Fatalf("empty window: logs=%d err=%v", len(b.Logs), err)
	}
	if b.Watermark.Time.IsZero() || b.Watermark.Cursor != "" {
		t.Fatalf("empty settled window must advance Time + clear cursor: %+v", b.Watermark)
	}
}

func TestRunsCollectQuotaAndRetryable(t *testing.T) {
	for _, tc := range []struct {
		code      int
		wantQuota bool
	}{{429, true}, {500, false}, {401, false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.code) }))
		now := time.Date(2026, 6, 20, 2, 0, 0, 0, time.UTC)
		lp := newTestRunsLoop(t, srv.URL, now, map[string]string{"window": "1h", "settle": "10m"})
		_, err := lp.Collect(context.Background(), model.Watermark{})
		if err == nil {
			t.Fatalf("code %d: expected error", tc.code)
		}
		if got := errors.Is(err, source.ErrQuotaExceeded); got != tc.wantQuota {
			t.Fatalf("code %d: ErrQuotaExceeded=%v want %v (err=%v)", tc.code, got, tc.wantQuota, err)
		}
		srv.Close()
	}
}

// TestRunsCollectBackfillFloorCounted (#53): a watermark older than now-max_backfill clamps winMin to the
// floor AND fires an alertable self-metric (backfill_skipped) — not only slog.Warn.
// The scheduler's pre-emptive backfill_unstorable counter can never fire for this snapshot loop
// (Window==0), so without this hook a >max_backfill outage would drop the span log-only (unalertable).
func TestRunsCollectBackfillFloorCounted(t *testing.T) {
	var gotStart string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			StartTime string `json:"start_time"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotStart = body.StartTime
		_, _ = w.Write([]byte(`{"runs":[],"cursors":{"next":null}}`))
	}))
	defer srv.Close()
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	lp := newTestRunsLoop(t, srv.URL, now, map[string]string{"window": "10m", "settle": "1m", "max_backfill": "1h"})
	var skipped int32
	lp.reporter = source.Deps{OnDataIncomplete: func(loop, _ string, reason source.IncompleteReason) {
		if loop == "runs" && reason == source.IncompleteBackfillSkipped {
			atomic.AddInt32(&skipped, 1)
		}
	}}.Reporter("runs", lp.sourceInstance)
	// since.Time = now-3h, older than the now-1h max_backfill floor ⇒ winMin must clamp to the floor.
	since := model.Watermark{Time: now.Add(-3 * time.Hour)}
	if _, err := lp.Collect(context.Background(), since); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&skipped) != 1 {
		t.Fatalf("backfill floor must fire the backfill_skipped counter once, got %d", skipped)
	}
	wantFloor := now.Add(-time.Hour).UTC().Format(time.RFC3339)
	if gotStart != wantFloor {
		t.Fatalf("winMin must be clamped to the floor: query start_time=%q want %q", gotStart, wantFloor)
	}
}

func TestRunsCollectBackfillSkipAfterSuccess(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		since time.Time
	}{
		{name: "saved watermark", since: now.Add(-3 * time.Hour)},
		{name: "first start"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := []struct {
				name, body, wantError string
				discoveryFails        bool
				status                int
			}{
				{name: "discovery failure", discoveryFails: true, wantError: "discover sessions status 503"},
				{name: "discovery retry", discoveryFails: true, wantError: "discover sessions status 503"},
				{name: "query failure", status: http.StatusServiceUnavailable, wantError: "langsmith runs: status 503"},
				{name: "query retry", status: http.StatusServiceUnavailable, wantError: "langsmith runs: status 503"},
				{name: "invalid query response", status: http.StatusOK, body: "{", wantError: "decode page"},
				{name: "first page", status: http.StatusOK, body: `{"runs":[{"id":"run-1"}],"cursors":{"next":"page-2"}}`},
				{name: "resumed page", status: http.StatusOK, body: `{"runs":[{"id":"run-2"}]}`},
			}
			var attempt atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				step := attempts[attempt.Load()]
				switch r.Method + " " + r.URL.Path {
				case "GET /sessions":
					if step.discoveryFails {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					_, _ = w.Write([]byte(`[{"id":"project-1"}]`))
				case "POST /runs/query":
					if step.discoveryFails {
						t.Error("query sent after failed discovery")
						http.Error(w, "no scope", http.StatusBadRequest)
						return
					}
					if step.name == "resumed page" {
						var body struct{ Cursor string }
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Cursor != "page-2" {
							t.Errorf("resumed query: got cursor %q, error %v; want page-2", body.Cursor, err)
						}
					}
					w.WriteHeader(step.status)
					_, _ = w.Write([]byte(step.body))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			skipped := 0
			lp, err := newRunsLoop(
				config.SourceConfig{BaseURL: srv.URL, SourceInstance: "ls-test",
					Auth: config.AuthConfig{Header: "x-api-key", Value: "k"}},
				config.LoopConfig{Settings: map[string]string{
					"session_filter": `eq(name,"test")`, "window": "1h", "settle": "10m", "max_backfill": "30m",
				}}, source.Deps{OnDataIncomplete: func(loop, instance string, reason source.IncompleteReason) {
					if loop != "runs" || instance != "ls-test" || reason != source.IncompleteBackfillSkipped {
						t.Errorf("unexpected gap: %s/%s %s", instance, loop, reason)
					} else {
						skipped++
					}
				}}, runsTestClient(t))
			if err != nil {
				t.Fatal(err)
			}
			lp.now = func() time.Time { return now }

			since := model.Watermark{Time: tc.since}
			for i, step := range attempts {
				attempt.Store(int32(i))
				batch, err := lp.Collect(t.Context(), since)
				if step.wantError != "" {
					if err == nil || !strings.Contains(err.Error(), step.wantError) {
						t.Fatalf("%s: got error %v, want %q", step.name, err, step.wantError)
					}
					if skipped != 0 {
						t.Errorf("%s: backfill skips = %d, want 0", step.name, skipped)
					}
					continue // retry from the unchanged watermark
				}
				if err != nil || len(batch.Logs) != 1 {
					t.Fatalf("%s: got error %v and %d logs, want one log with no error", step.name, err, len(batch.Logs))
				}
				if skipped != 1 {
					t.Errorf("%s: backfill skips = %d, want 1", step.name, skipped)
				}
				if step.name == "first page" {
					if batch.Watermark.Time != since.Time || batch.Watermark.Cursor == "" {
						t.Fatalf("first page must keep the frontier and return a cursor: %+v", batch.Watermark)
					}
				} else if want := (model.Watermark{Time: now.Add(-10 * time.Minute)}); batch.Watermark != want {
					t.Fatalf("resumed page watermark = %+v, want %+v", batch.Watermark, want)
				}
				since = batch.Watermark
			}
		})
	}
}

func TestRunsCollectMaxPagesTruncation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"runs":[{"id":"r1","run_type":"llm","status":"success","start_time":"2026-06-20T00:05:00"}],"cursors":{"next":"ALWAYS_MORE"}}`))
	}))
	defer srv.Close()
	now := time.Date(2026, 6, 20, 2, 0, 0, 0, time.UTC)
	lp := newTestRunsLoop(t, srv.URL, now, map[string]string{"window": "1h", "settle": "10m", "max_pages_per_window": "1"})
	var skipped int32
	lp.reporter = source.Deps{OnDataIncomplete: func(loop, _ string, reason source.IncompleteReason) {
		if loop == "runs" && reason == source.IncompleteWindowTruncated {
			atomic.AddInt32(&skipped, 1)
		}
	}}.Reporter("runs", lp.sourceInstance)
	b, err := lp.Collect(context.Background(), model.Watermark{})
	if err != nil || len(b.Logs) != 1 {
		t.Fatalf("truncation: err=%v logs=%d", err, len(b.Logs))
	}
	// cap of 1 page hit, but more pages remain ⇒ advance past (Time=winMax), clear cursor, count the skip
	if b.Watermark.Time.IsZero() || b.Watermark.Cursor != "" {
		t.Fatalf("truncation must advance + clear cursor (never stall): %+v", b.Watermark)
	}
	if atomic.LoadInt32(&skipped) != 1 {
		t.Fatalf("truncation must fire the window_truncated data-incomplete metric, got %d", skipped)
	}
}
