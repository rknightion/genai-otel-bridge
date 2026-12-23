// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/emit/otlp"
	"github.com/rknightion/genai-otel-bridge/internal/model"
)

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
