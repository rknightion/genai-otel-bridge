// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

// parkedRig drives one loop through many checks against a fake Portkey. Every export needs 5 pages
// against a limit of 1 until a test lowers fake.total.
type parkedRig struct {
	loop    *logsExportLoop
	fake    *fakeExport
	now     time.Time
	wm      model.Watermark
	reasons []source.IncompleteReason
}

func newParkedRig(t *testing.T, scoped bool, settings map[string]string) *parkedRig {
	t.Helper()
	r := &parkedRig{
		fake: newFakeExport(t, 10, func(int) string { return nLines(2, "m") }),
		now:  time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC),
	}
	all := map[string]string{"window": "1h", "settle": "10m", "page_size": "2", "max_pages_per_window": "1"}
	for k, v := range settings {
		all[k] = v
	}
	cfg := logsCfg(r.fake.srv, all)
	if scoped {
		delete(cfg.Loops["logs_export"].Settings, "workspace_id")
		cfg.Scope = config.ScopeConfig{Name: "slug-a", ID: "id-a"}
	}
	r.loop = mkLogsLoopDeps(t, cfg, source.Deps{OnDataIncomplete: func(_, _ string, reason source.IncompleteReason) {
		r.reasons = append(r.reasons, reason)
	}}, r.now)
	r.loop.now = func() time.Time { return r.now }
	return r
}

// check runs n checks, moving the clock by step after each. Like the scheduler, it saves the watermark of a
// check that succeeds and keeps the old one on an error. It returns how many checks reported a parked window.
func (r *parkedRig) check(t *testing.T, n int, step time.Duration) (loud int) {
	t.Helper()
	for range n {
		b, err := r.loop.Collect(t.Context(), r.wm)
		switch {
		case err == nil:
			r.wm = b.Watermark
		case strings.Contains(err.Error(), "max_pages_per_window"):
			loud++
		default:
			t.Fatal(err)
		}
		r.now = r.now.Add(step)
	}
	return loud
}

func (r *parkedRig) wantReasons(t *testing.T, want ...source.IncompleteReason) {
	t.Helper()
	if !slices.Equal(r.reasons, want) {
		t.Fatalf("OnDataIncomplete = %v, want %v", r.reasons, want)
	}
}

// lastWindow returns the bounds of the latest export job request.
func (r *parkedRig) lastWindow(t *testing.T) (start, end time.Time) {
	t.Helper()
	var filters struct {
		Min time.Time `json:"time_of_generation_min"`
		Max time.Time `json:"time_of_generation_max"`
	}
	if err := json.Unmarshal(r.fake.createBodies[len(r.fake.createBodies)-1]["filters"], &filters); err != nil {
		t.Fatal(err)
	}
	return filters.Min, filters.Max
}

// TestLogsParkedSavedPositionMakesOneJob (#818): a parked window with a saved position makes one export job
// however old the position becomes. Shrinking `window` resumes at the saved position, or at the backfill
// floor with the skipped logs counted.
func TestLogsParkedSavedPositionMakesOneJob(t *testing.T) {
	const checks = 100
	skipped, oversize := source.IncompleteBackfillSkipped, source.IncompleteWindowOversize
	for name, tc := range map[string]struct {
		scoped      bool
		maxBackfill string
		age         time.Duration // of the saved position at the first check
		step        time.Duration
		parked      []source.IncompleteReason
		recovered   []source.IncompleteReason
		floor       time.Duration // 0 when recovery starts at the saved position
	}{
		"window still filling": {
			maxBackfill: "24h", age: 25 * time.Minute, step: time.Minute,
			parked: []source.IncompleteReason{oversize}, recovered: []source.IncompleteReason{oversize},
		},
		"position older than max_backfill": {
			maxBackfill: "2h", age: 10 * time.Hour, step: time.Minute,
			parked:    []source.IncompleteReason{skipped, oversize},
			recovered: []source.IncompleteReason{skipped, oversize, skipped}, floor: 2 * time.Hour,
		},
		"position passes max_backfill while parked": {
			maxBackfill: "2h", age: 90 * time.Minute, step: time.Minute,
			parked:    []source.IncompleteReason{oversize},
			recovered: []source.IncompleteReason{oversize, skipped}, floor: 2 * time.Hour,
		},
		"scoped position passes the six-day lookback": {
			scoped: true, maxBackfill: "24h", age: 90 * time.Minute, step: 2 * time.Hour,
			parked:    []source.IncompleteReason{oversize},
			recovered: []source.IncompleteReason{oversize, skipped}, floor: 24 * time.Hour,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newParkedRig(t, tc.scoped, map[string]string{"max_backfill": tc.maxBackfill})
			saved := r.now.Add(-tc.age)
			r.wm.Time = saved
			loud := r.check(t, checks, tc.step)
			if r.fake.seq != 1 {
				t.Fatalf("%d checks of one parked window with a saved position made %d export jobs, want 1", checks, r.fake.seq)
			}
			if loud != checks-1 {
				t.Fatalf("every check after the first must report the parked window, got %d of %d", loud, checks-1)
			}
			if !r.wm.Time.Equal(saved) {
				t.Fatalf("a parked window moved the saved position from %s to %s", saved, r.wm.Time)
			}
			r.wantReasons(t, tc.parked...)

			// The operator shrinks `window`: one check drops the block and the next makes one job.
			r.loop.window = 12 * time.Minute
			r.fake.total = 2
			r.check(t, 2, 0)
			wantStart := saved
			if tc.floor > 0 {
				wantStart = r.now.Add(-tc.floor)
			}
			start, end := r.lastWindow(t)
			if r.fake.seq != 2 || !start.Equal(wantStart) || !end.Equal(wantStart.Add(12*time.Minute)) {
				t.Fatalf("recovery made %d jobs in total and asked for [%s..%s], want 2 and a 12m window from %s", r.fake.seq, start, end, wantStart)
			}
			r.wantReasons(t, tc.recovered...)
			if tc.scoped {
				return // the fake does not attest to a workspace, so a scoped job cannot go further
			}
			logs, done := drive(t, r.loop, r.wm, 10)
			if len(logs) != 2 || !done.Time.Equal(end) {
				t.Fatalf("recovery collected %d records up to %s, want 2 up to %s", len(logs), done.Time, end)
			}
		})
	}
}

// TestLogsParkedReplansOnRaisedMaxBackfill (#818): a window that starts at the backfill floor is planned
// again, once, when a longer max_backfill brings older logs back into reach.
func TestLogsParkedReplansOnRaisedMaxBackfill(t *testing.T) {
	r := newParkedRig(t, false, map[string]string{"max_backfill": "2h"})
	r.wm.Time = r.now.Add(-10 * time.Hour)
	r.check(t, 1, time.Minute)
	r.loop.maxBackfill = 5 * time.Hour
	want := r.now.Add(time.Minute - 5*time.Hour) // the first check drops the block, the second makes the job
	r.check(t, 20, time.Minute)
	if start, _ := r.lastWindow(t); r.fake.seq != 2 || !start.Equal(want) {
		t.Fatalf("a raised max_backfill made %d jobs, the last from %s, want 2 and %s", r.fake.seq, start, want)
	}
}

// TestLogsParkedSavedFormatUnchanged (#818): the saved form of a parked window is the one written
// before this change, and such a checkpoint stays parked when this release loads it.
func TestLogsParkedSavedFormatUnchanged(t *testing.T) {
	r := newParkedRig(t, false, map[string]string{"max_backfill": "2h"})
	r.wm.Time = r.now.Add(-90 * time.Minute)
	saved := model.Watermark{Time: r.wm.Time, Cursor: fmt.Sprintf(
		`{"phase":"blocked","win_min":%q,"win_max":%q,"pages":5,"total_records":10}`, "2026-06-19T10:30:00Z", "2026-06-19T11:30:00Z")}
	r.check(t, 1, 0)
	if r.wm != saved {
		t.Fatalf("saved position = %+v, want %+v", r.wm, saved)
	}
	later := newParkedRig(t, false, map[string]string{"max_backfill": "2h"})
	later.wm = saved
	later.now = later.now.Add(3 * time.Hour)
	if loud := later.check(t, 5, time.Minute); loud != 5 || later.fake.seq != 0 {
		t.Fatalf("a loaded parked position made %d jobs and reported %d of 5 checks, want 0 and 5", later.fake.seq, loud)
	}
}

// TestLogsParkedFirstWindowCountsSkippedLogs (#818): a first window has no saved position to resume from, so
// planning it again starts later. The logs between the two starts must be counted as skipped, once.
func TestLogsParkedFirstWindowCountsSkippedLogs(t *testing.T) {
	for name, tc := range map[string]struct {
		scoped bool
		step   time.Duration
	}{
		"unscoped":                      {step: time.Minute},
		"scoped, past six-day lookback": {scoped: true, step: 2 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			r := newParkedRig(t, tc.scoped, map[string]string{"max_backfill": "24h"})
			r.check(t, 100, tc.step)
			if r.fake.seq != 1 {
				t.Fatalf("100 checks of one parked first window made %d export jobs, want 1", r.fake.seq)
			}
			r.wantReasons(t, source.IncompleteWindowOversize)
			r.loop.window = 30 * time.Minute
			r.fake.total = 2
			r.check(t, 2, 0)
			if r.fake.seq != 2 {
				t.Fatalf("recovery made %d export jobs in total, want 2", r.fake.seq)
			}
			r.wantReasons(t, source.IncompleteWindowOversize, source.IncompleteBackfillSkipped)
		})
	}
}

// TestLogsBackfillSkipCountedOnceAcrossFailedCreates (#818): a check whose create call fails skips nothing
// yet, so only the check that makes the job counts the skipped logs.
func TestLogsBackfillSkipCountedOnceAcrossFailedCreates(t *testing.T) {
	r := newParkedRig(t, false, map[string]string{"max_backfill": "2h"})
	r.wm.Time = r.now.Add(-10 * time.Hour)
	r.fake.createRaw = `{"id":"job-1"}` // no total, so the create step fails
	for range 5 {
		if _, err := r.loop.Collect(t.Context(), r.wm); err == nil {
			t.Fatal("a create response with no total must fail the check")
		}
	}
	r.fake.createRaw = ""
	r.fake.total = 2
	r.check(t, 1, 0)
	r.wantReasons(t, source.IncompleteBackfillSkipped)
}

// TestLogsParkedErrorGuidance (#824): a parked window error tells the operator to reduce `settle`
// alongside `window` only when the parked span is at or below `settle`, matching validation.
func TestLogsParkedErrorGuidance(t *testing.T) {
	for name, tc := range map[string]struct {
		age        time.Duration
		wantSpan   string
		wantSettle bool
		newWindow  time.Duration
		newSettle  time.Duration
	}{
		"span <= settle": {
			age:        20 * time.Minute, // [now-20m .. now-10m] => 10m0s == settle
			wantSpan:   "10m0s",
			wantSettle: true,
			newWindow:  5 * time.Minute,
			newSettle:  time.Minute,
		},
		"span > settle": {
			age:        25 * time.Minute, // [now-25m .. now-10m] => 15m0s > settle
			wantSpan:   "15m0s",
			wantSettle: false,
			newWindow:  12 * time.Minute,
			newSettle:  10 * time.Minute,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newParkedRig(t, false, nil)
			r.wm.Time = r.now.Add(-tc.age)
			r.check(t, 1, 0) // parks at phaseBlocked

			_, err := r.loop.Collect(t.Context(), r.wm)
			if err == nil {
				t.Fatal("expected parked-window error, got nil")
			}
			msg := err.Error()
			if !strings.Contains(msg, "window") || !strings.Contains(msg, tc.wantSpan) {
				t.Fatalf("error %q must name window and span %s", msg, tc.wantSpan)
			}
			if strings.Contains(msg, "settle") != tc.wantSettle {
				t.Fatalf("error %q settle mention = %v, want %v", msg, !tc.wantSettle, tc.wantSettle)
			}

			// Shrinking window alone fails validation when span <= settle, and succeeds once settle is lowered.
			ls := defaultLogsSettings()
			s := baseLogsSettings()
			s["window"] = tc.newWindow.String()
			s["settle"] = "10m"
			valErr := applyLogsSettings(&ls, s)
			if tc.wantSettle && valErr == nil {
				t.Fatalf("shrinking window to %s without reducing settle must fail validation", tc.newWindow)
			}
			if !tc.wantSettle && valErr != nil {
				t.Fatalf("shrinking window to %s with settle 10m should pass validation, got %v", tc.newWindow, valErr)
			}

			ls = defaultLogsSettings()
			s["settle"] = tc.newSettle.String()
			if err := applyLogsSettings(&ls, s); err != nil {
				t.Fatalf("window=%s settle=%s must pass validation, got %v", tc.newWindow, tc.newSettle, err)
			}
			r.loop.window = tc.newWindow
			r.loop.settle = tc.newSettle
			r.fake.total = 2
			r.check(t, 2, 0)
			start, end := r.lastWindow(t)
			if r.fake.seq != 2 || !start.Equal(r.now.Add(-tc.age)) || !end.Equal(start.Add(tc.newWindow)) {
				t.Fatalf("recovery made %d jobs [%s..%s], want 2 and %s window from %s",
					r.fake.seq, start, end, tc.newWindow, r.now.Add(-tc.age))
			}
		})
	}
}
