// SPDX-License-Identifier: Apache-2.0

package langsmith

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

var allLoops = []string{"sessions", "usage", "runs"}

// listResult is what one Collect did with the project list.
type listResult struct {
	err     error
	ids     []string // projects that reached the output (sessions, usage) or the runs/query scope (runs)
	queries []string // raw query of each GET /sessions
	signals []string // the OnAuthError and OnDataIncomplete calls, in order
}

// collectList builds one loop through New against a fake server and runs one Collect. sessions answers
// GET /sessions. The fake checks the method and headers of every request.
func collectList(t *testing.T, loop string, settings map[string]string, allowHosts []string, sessions http.HandlerFunc) listResult {
	t.Helper()
	var res listResult
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "k" {
			t.Errorf("%s %s sent x-api-key %q", r.Method, r.URL.Path, r.Header.Get("x-api-key"))
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /sessions":
			if ct := r.Header.Get("Content-Type"); ct != "" {
				t.Errorf("GET /sessions sent Content-Type %q", ct)
			}
			res.queries = append(res.queries, r.URL.RawQuery)
			sessions(w, r)
		case "POST /runs/query":
			if ct := r.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("POST /runs/query sent Content-Type %q", ct)
			}
			var body struct {
				Session []string `json:"session"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("runs/query body: %v", err)
			}
			res.ids = body.Session
			_, _ = io.WriteString(w, `{"runs":[],"cursors":{"next":null}}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()

	all := map[string]string{"session_filter": `eq(name,"p")`}
	if loop == "usage" {
		all["emit_span_counts"] = "false"
	}
	for k, v := range settings {
		all[k] = v
	}
	src, err := New(config.SourceConfig{
		Type: "langsmith", Enabled: true, BaseURL: srv.URL, SourceInstance: "ls-test",
		Auth:      config.AuthConfig{Header: "x-api-key", Value: "k"},
		RateLimit: config.RateLimitConfig{RPS: 1000, Burst: 1000},
		HTTP:      config.HTTPConfig{AllowPrivate: true, AllowHosts: allowHosts},
		Loops: map[string]config.LoopConfig{loop: {
			Enabled: true, Cadence: config.Duration(time.Minute), Settings: all,
		}},
	}, source.Deps{
		OnAuthError: func(loop, instance string) { res.signals = append(res.signals, "auth "+loop+" "+instance) },
		OnDataIncomplete: func(loop, instance string, r source.IncompleteReason) {
			res.signals = append(res.signals, string(r)+" "+loop+" "+instance)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC) }
	lp := src.Loops()[0]
	if rl, ok := lp.(*runsLoop); ok {
		rl.now = now
	} else if !SetLoopClockForTest(lp, now) {
		t.Fatalf("no clock seam on the %s loop", loop)
	}
	b, err := lp.Collect(context.Background(), model.Watermark{})
	res.err = err
	for _, s := range b.Samples {
		if s.Name == "langsmith_runs" || s.Name == "langsmith_usage_traces" {
			res.ids = append(res.ids, s.Labels["session"])
		}
	}
	return res
}

func projectIDs(from, to int) []string {
	var ids []string
	for i := from; i < to; i++ {
		ids = append(ids, fmt.Sprintf("p%03d", i))
	}
	return ids
}

func writeProjects(w io.Writer, ids []string) {
	page := []map[string]any{}
	for _, id := range ids {
		page = append(page, map[string]any{"id": id, "name": "n-" + id, "run_count": 1})
	}
	_ = json.NewEncoder(w).Encode(page)
}

// Every loop that reads GET /sessions maps a failed reply the same way, but words the error itself: only
// runs repeats the start of the reply, because that is where a rejected session_filter is explained.
func TestSessionsListFailures(t *testing.T) {
	const detail = "{\"detail\":\n \"bad field\"}"
	reply := func(code int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		}
	}
	unwrapped := func(s string) map[string]string {
		return map[string]string{"sessions": s, "usage": s, "runs": s}
	}
	status := func(code int, suffix string) map[string]string {
		return map[string]string{
			"sessions": fmt.Sprintf("langsmith: sessions status %d%s", code, suffix),
			"usage":    fmt.Sprintf("langsmith usage: sessions status %d%s", code, suffix),
			"runs":     fmt.Sprintf(`langsmith runs: discover sessions status %d: {"detail": "bad field"}%s`, code, suffix),
		}
	}
	const refused = `httpx: host "127.0.0.1" not in allow-list`
	for _, tc := range []struct {
		name       string
		handler    http.HandlerFunc
		allowHosts []string
		want       map[string]string
		is         error
		authSignal bool
	}{
		{name: "401", handler: reply(401, detail), want: status(401, ": "+source.ErrAuth.Error()), is: source.ErrAuth, authSignal: true},
		{name: "403", handler: reply(403, detail), want: status(403, ": "+source.ErrAuth.Error()), is: source.ErrAuth, authSignal: true},
		{name: "429", handler: reply(429, detail), want: unwrapped(source.ErrQuotaExceeded.Error()), is: source.ErrQuotaExceeded},
		{name: "500", handler: reply(500, detail), want: status(500, "")},
		{name: "undecodable", handler: reply(200, `[{"id":`), is: io.ErrUnexpectedEOF, want: map[string]string{
			"sessions": "langsmith: fetch sessions (offset 0): decode: unexpected EOF",
			"usage":    "langsmith usage: fetch sessions (offset 0): decode: unexpected EOF",
			"runs":     "langsmith runs: decode sessions: unexpected EOF",
		}},
		{name: "not_sent", handler: reply(200, "[]"), allowHosts: []string{"example.invalid"}, want: map[string]string{
			"sessions": "langsmith: fetch sessions (offset 0): " + refused,
			"usage":    "langsmith usage: fetch sessions (offset 0): " + refused,
			"runs":     refused,
		}},
	} {
		for _, loop := range allLoops {
			t.Run(tc.name+"/"+loop, func(t *testing.T) {
				res := collectList(t, loop, nil, tc.allowHosts, tc.handler)
				if res.err == nil || res.err.Error() != tc.want[loop] {
					t.Fatalf("error\n got %v\nwant %s", res.err, tc.want[loop])
				}
				if tc.is != nil && !errors.Is(res.err, tc.is) {
					t.Fatalf("%v does not wrap %v", res.err, tc.is)
				}
				var want []string
				if tc.authSignal {
					want = []string{"auth " + loop + " ls-test"}
				}
				if !slices.Equal(res.signals, want) {
					t.Fatalf("signals %v, want %v", res.signals, want)
				}
			})
		}
	}
}

func TestSessionsListPaging(t *testing.T) {
	const order = "&sort_by=start_time&sort_by_desc=true"
	const filter = "filter=eq%28name%2C%22p%22%29"
	query := func(loop string, offset int) string {
		page := fmt.Sprintf("limit=100&offset=%d%s", offset, order)
		switch loop {
		case "sessions":
			return filter + "&include_stats=true&" + page + "&stats_start_time=2026-06-19T11%3A00%3A00Z"
		case "usage":
			return filter + "&include_stats=true&" + page + "&stats_start_time=2026-06-19T11%3A50%3A00Z"
		default:
			return filter + "&" + page
		}
	}
	// The list moves while it is read, so the second page repeats ten projects of the first.
	moving := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("offset") == "0" {
			writeProjects(w, projectIDs(0, 100))
			return
		}
		writeProjects(w, projectIDs(90, 150))
	}
	for _, tc := range []struct {
		name     string
		handler  http.HandlerFunc
		settings map[string]string
		want     []string
		offsets  []int
		signal   string
	}{
		{name: "repeats_dropped_and_short_page_ends", handler: moving, want: projectIDs(0, 150), offsets: []int{0, 100}},
		{name: "server_ignores_offset", handler: func(w http.ResponseWriter, _ *http.Request) { writeProjects(w, projectIDs(0, 100)) },
			want: projectIDs(0, 100), offsets: []int{0, 100}, signal: "sessions_truncated"},
		{name: "full_repeat_before_older_projects", handler: func(w http.ResponseWriter, r *http.Request) {
			// A moving list can repeat a full page even though older projects are still reachable.
			switch r.URL.Query().Get("offset") {
			case "0", "100":
				writeProjects(w, projectIDs(0, 100))
			default:
				writeProjects(w, projectIDs(100, 101))
			}
		}, want: projectIDs(0, 100), offsets: []int{0, 100}, signal: "sessions_truncated"},
		{name: "short_repeat_is_exhausted", handler: func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("offset") == "0" {
				writeProjects(w, projectIDs(0, 100))
				return
			}
			writeProjects(w, projectIDs(90, 100))
		}, want: projectIDs(0, 100), offsets: []int{0, 100}},
		{name: "cap", handler: moving, settings: map[string]string{"max_sessions": "120"},
			want: projectIDs(0, 120), offsets: []int{0, 100}, signal: "sessions_truncated"},
		{name: "cap_on_first_page", handler: moving, settings: map[string]string{"max_sessions": "100"},
			want: projectIDs(0, 100), offsets: []int{0}, signal: "sessions_truncated"},
	} {
		for _, loop := range allLoops {
			t.Run(tc.name+"/"+loop, func(t *testing.T) {
				res := collectList(t, loop, tc.settings, nil, tc.handler)
				if res.err != nil {
					t.Fatal(res.err)
				}
				if !slices.Equal(res.ids, tc.want) {
					t.Fatalf("projects %v\nwant %v", res.ids, tc.want)
				}
				var queries, signals []string
				for _, off := range tc.offsets {
					queries = append(queries, query(loop, off))
				}
				if !slices.Equal(res.queries, queries) {
					t.Fatalf("queries\n got %s\nwant %s", strings.Join(res.queries, "\n     "), strings.Join(queries, "\n     "))
				}
				if tc.signal != "" {
					signals = []string{tc.signal + " " + loop + " ls-test"}
				}
				if !slices.Equal(res.signals, signals) {
					t.Fatalf("signals %v, want %v", res.signals, signals)
				}
			})
		}
	}
}

func TestSessionsListApproxStats(t *testing.T) {
	res := collectList(t, "sessions", map[string]string{"use_approx_stats": "true"}, nil,
		func(w http.ResponseWriter, _ *http.Request) { writeProjects(w, projectIDs(0, 1)) })
	if res.err != nil || len(res.queries) != 1 || !strings.HasSuffix(res.queries[0], "&use_approx_stats=true") {
		t.Fatalf("queries %v err %v, want one ending in use_approx_stats=true", res.queries, res.err)
	}
}

// A project with no ID cannot scope runs/query, so runs skips it. The snapshot loops still report it.
func TestSessionsListEmptyID(t *testing.T) {
	want := map[string][]string{"sessions": {"", "a"}, "usage": {"", "a"}, "runs": {"a"}}
	for _, loop := range allLoops {
		t.Run(loop, func(t *testing.T) {
			res := collectList(t, loop, nil, nil, func(w http.ResponseWriter, _ *http.Request) {
				writeProjects(w, []string{"", "a", ""})
			})
			if res.err != nil || !slices.Equal(res.ids, want[loop]) {
				t.Fatalf("projects %q err %v, want %q", res.ids, res.err, want[loop])
			}
		})
	}
}

// Discovery obeys the runs loop's own max_response_bytes.
func TestDiscoveryHonoursMaxResponseBytes(t *testing.T) {
	list := func(w http.ResponseWriter, _ *http.Request) { writeProjects(w, projectIDs(0, 50)) }
	res := collectList(t, "runs", map[string]string{"max_response_bytes": "200"}, nil, list)
	if res.err == nil || res.err.Error() != "langsmith runs: decode sessions: unexpected EOF" {
		t.Fatalf("a list over the limit must fail to decode, got %v", res.err)
	}
	if res = collectList(t, "runs", nil, nil, list); res.err != nil || len(res.ids) != 50 {
		t.Fatalf("under the default limit: %d projects, err %v", len(res.ids), res.err)
	}
}
