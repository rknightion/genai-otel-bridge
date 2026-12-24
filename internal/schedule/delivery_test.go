// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/emit/otlp"
	"github.com/rknightion/genai-otel-bridge/internal/model"
)

type deliveryMetrics struct {
	*recMetrics
	samples, logs int
}

func (m *deliveryMetrics) EmittedSamples(_ LoopID, n int) { m.samples += n }
func (m *deliveryMetrics) EmittedLogs(_ LoopID, n int)    { m.logs += n }

func TestProcessBatchSplitAccounting(t *testing.T) {
	type reply struct {
		status int
		body   string
	}
	ok, old := reply{204, ""}, reply{400, "too old"}
	// Export response field 1 (partial_success), with one rejected record.
	partial := reply{200, "\x0a\x02\x08\x01"}
	for _, plane := range []string{"metrics", "logs"} {
		for _, tc := range []struct {
			name          string
			maxBytes      int
			replies       []reply
			emitted       int
			skipped, errs map[string]int
			partial       int64
		}{
			{"mixed", 1, []reply{old, ok, {400, "duplicate sample"}, ok}, 2, map[string]int{"too_old": 1, "duplicate_timestamp": 1}, nil, 0},
			{"partial", 0, []reply{{413, ""}, partial, old}, 1, map[string]int{"too_old": 2}, nil, 1},
			// A failed bucket or page is replayed, so no gap is skipped. Accepted POSTs still count.
			{"retry", 1, []reply{ok, old, {500, ""}}, 1, nil, map[string]int{"retryable_exhausted": 1}, 0},
			{"unknown", 1, []reply{old, ok, {400, "unknown"}}, 1, nil, map[string]int{"unknown_4xx": 1}, 0},
		} {
			t.Run(plane+"/"+tc.name, func(t *testing.T) {
				var posts atomic.Int32
				gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					i := int(posts.Add(1)) - 1
					if req.URL.Path != "/v1/"+plane || i >= len(tc.replies) {
						t.Errorf("unexpected POST %d to %s", i+1, req.URL.Path)
						w.WriteHeader(500)
						return
					}
					w.WriteHeader(tc.replies[i].status)
					_, _ = w.Write([]byte(tc.replies[i].body))
				}))
				defer gw.Close()
				var rejected int64
				em := otlp.New(otlp.Config{Endpoint: gw.URL, MaxBytes: tc.maxBytes, OnPartialReject: func(_ string, n int64, _ string) { rejected += n }})
				ctx := leaderCtx()
				key := model.CheckpointKey{SourceInstance: "test", Loop: plane, OutputFingerprint: "fp"}
				batch := batchAt(key, 60, 60, 60, 60)
				wantSamples, wantLogs := tc.emitted, 0
				if plane == "logs" {
					batch.Samples, batch.Logs = nil, allowedRecs(4)
					batch.Watermark.Cursor = "next"
					wantSamples, wantLogs = 0, tc.emitted
				} else {
					for i, label := range []string{"a", "b", "c", "d"} {
						batch.Samples[i].Labels = map[string]string{"ai_model": label}
					}
				}
				cp, m := newMemCP(), &deliveryMetrics{recMetrics: newRecMetrics()}
				r := NewLoopRunner(fakeLoop{key: key}, em, cp, allowModelGuard(), 1, 1, m)
				r.ProcessBatch(ctx, batch)
				if int(posts.Load()) != len(tc.replies) || rejected != tc.partial || !maps.Equal(m.errs, tc.errs) || r.Degraded() != (tc.errs["unknown_4xx"] > 0) {
					t.Errorf("posts=%d partial=%d errors=%v degraded=%t", posts.Load(), rejected, m.errs, r.Degraded())
				}
				want := batch.Watermark
				if tc.errs != nil {
					want = model.Watermark{}
				}
				if got, err := cp.Load(ctx, key); err != nil || !got.Time.Equal(want.Time) || got.Cursor != want.Cursor {
					t.Errorf("checkpoint=%+v err=%v, want time %v cursor %q", got, err, want.Time, want.Cursor)
				}
				if m.samples != wantSamples || m.logs != wantLogs || !maps.Equal(m.skipped, tc.skipped) {
					t.Errorf("samples=%d logs=%d skipped=%v, want %d/%d/%v", m.samples, m.logs, m.skipped, wantSamples, wantLogs, tc.skipped)
				}
			})
		}
	}
}

func TestProcessBatchUnsplitPartialSuccess(t *testing.T) {
	for _, plane := range []string{"metrics", "logs"} {
		for _, tc := range []struct {
			name    string
			body    string
			emitted int
			partial int64
		}{
			// Export response field 1 (partial_success), rejecting 1 or all 2 records from an unsplit batch.
			{"partial", "\x0a\x02\x08\x01", 1, 1},
			{"all_rejected", "\x0a\x02\x08\x02", 0, 2},
		} {
			t.Run(plane+"/"+tc.name, func(t *testing.T) {
				var posts atomic.Int32
				gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					posts.Add(1)
					if req.URL.Path != "/v1/"+plane {
						t.Errorf("unexpected POST to %s", req.URL.Path)
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(tc.body))
				}))
				defer gw.Close()
				var rejected int64
				em := otlp.New(otlp.Config{
					Endpoint:        gw.URL,
					OnPartialReject: func(_ string, n int64, _ string) { rejected += n },
				})
				ctx := leaderCtx()
				key := model.CheckpointKey{SourceInstance: "test", Loop: plane, OutputFingerprint: "fp"}
				batch := batchAt(key, 60, 60)
				wantSamples, wantLogs := tc.emitted, 0
				if plane == "logs" {
					batch.Samples, batch.Logs = nil, allowedRecs(2)
					batch.Watermark.Cursor = "next"
					wantSamples, wantLogs = 0, tc.emitted
				} else {
					for i, label := range []string{"a", "b"} {
						batch.Samples[i].Labels = map[string]string{"ai_model": label}
					}
				}
				cp, m := newMemCP(), &deliveryMetrics{recMetrics: newRecMetrics()}
				r := NewLoopRunner(fakeLoop{key: key}, em, cp, allowModelGuard(), 1, 1, m)
				r.ProcessBatch(ctx, batch)
				if int(posts.Load()) != 1 || rejected != tc.partial || len(m.errs) != 0 || len(m.skipped) != 0 || r.Degraded() {
					t.Errorf("posts=%d partial=%d errors=%v skipped=%v degraded=%t", posts.Load(), rejected, m.errs, m.skipped, r.Degraded())
				}
				if got, err := cp.Load(ctx, key); err != nil || !got.Time.Equal(batch.Watermark.Time) || got.Cursor != batch.Watermark.Cursor {
					t.Errorf("checkpoint=%+v err=%v, want time %v cursor %q", got, err, batch.Watermark.Time, batch.Watermark.Cursor)
				}
				if m.samples != wantSamples || m.logs != wantLogs {
					t.Errorf("samples=%d logs=%d, want %d/%d", m.samples, m.logs, wantSamples, wantLogs)
				}
			})
		}
	}
}

func TestProcessBatchGatewayRejectPreservesPlaneProgress(t *testing.T) {
	for _, tc := range []struct {
		plane       string
		wantTime    int64
		wantCursor  string
		wantSkipped int
	}{
		{"metrics", 120, "", 1},   // commit the handled prefix, including the counted gap
		{"logs", 30, "page-1", 0}, // the later halt wins for the whole page; keep the old cursor
	} {
		t.Run(tc.plane, func(t *testing.T) {
			var posts atomic.Int32
			gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if want := "/v1/" + tc.plane; req.URL.Path != want {
					t.Errorf("request path = %q, want %q", req.URL.Path, want)
				}
				switch posts.Add(1) {
				case 1:
					w.WriteHeader(http.StatusNoContent)
				case 2:
					http.Error(w, "too old", http.StatusBadRequest)
				default:
					http.Error(w, "unrecognised rejection", http.StatusBadRequest)
				}
			}))
			defer gw.Close()
			ctx := leaderCtx()
			key := model.CheckpointKey{SourceInstance: "test", Loop: tc.plane, OutputFingerprint: "fp"}
			cp, m := newMemCP(), newRecMetrics()
			start := model.Watermark{Time: time.Unix(30, 0).UTC(), Epoch: 1}
			batch := batchAt(key, 60, 120, 180, 240)
			if tc.plane == "logs" {
				start.Cursor = "page-1"
				batch.Samples, batch.Logs = nil, allowedRecs(4)
				batch.Watermark.Cursor = "page-2"
			}
			if err := cp.Save(ctx, key, start); err != nil {
				t.Fatal(err)
			}
			r := NewLoopRunner(fakeLoop{key: key}, otlp.New(otlp.Config{Endpoint: gw.URL, MaxBytes: 1}), cp, allowModelGuard(), 1, 1, m)
			r.ProcessBatch(ctx, batch)

			if got := posts.Load(); got != 3 {
				t.Errorf("posts = %d, want 3 (continue after too old, stop after unknown)", got)
			}
			if got, err := cp.Load(ctx, key); err != nil || got.Time.Unix() != tc.wantTime || got.Cursor != tc.wantCursor {
				t.Errorf("checkpoint = %+v, err = %v; want time %d and cursor %q", got, err, tc.wantTime, tc.wantCursor)
			}
			if !r.Degraded() || m.errs["unknown_4xx"] != 1 || m.skipped["too_old"] != tc.wantSkipped {
				t.Errorf("degraded = %t, errors = %v, skips = %v; want degraded, one unknown_4xx and %d too_old", r.Degraded(), m.errs, m.skipped, tc.wantSkipped)
			}
		})
	}
}
