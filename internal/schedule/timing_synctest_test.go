// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

type timingLoop struct {
	key     model.CheckpointKey
	cadence time.Duration
	fn      func(ctx context.Context, since model.Watermark, call int) (model.Batch, error)

	mu    sync.Mutex
	calls []time.Time
}

func (l *timingLoop) Key() model.CheckpointKey { return l.key }
func (l *timingLoop) Cadence() time.Duration   { return l.cadence }

func (l *timingLoop) Collect(ctx context.Context, since model.Watermark) (model.Batch, error) {
	l.mu.Lock()
	n := len(l.calls) + 1
	l.calls = append(l.calls, time.Now().UTC())
	l.mu.Unlock()
	return l.fn(ctx, since, n)
}

func (l *timingLoop) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.calls)
}

func (l *timingLoop) at(i int) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls[i]
}

func startSchedulerInBubble(t *testing.T, sp LoopSpec) (cancel func(), waitDone func()) {
	t.Helper()
	ctx, cancelFn := context.WithCancel(leaderCtx())
	sch := NewScheduler([]LoopSpec{sp}, NoopMetrics{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		sch.Run(ctx)
	}()
	return cancelFn, func() {
		cancelFn()
		<-done
	}
}

func TestSchedulerTimingImmediateFirstTickAndCadence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		key := model.CheckpointKey{SourceInstance: "pk", Loop: "analytics", OutputFingerprint: "fp"}
		cp := newMemCP()
		cadence := time.Minute
		loop := &timingLoop{
			key:     key,
			cadence: cadence,
			fn: func(_ context.Context, _ model.Watermark, _ int) (model.Batch, error) {
				now := time.Now().UTC()
				return model.Batch{
					Key:       key,
					Watermark: model.Watermark{Time: now},
				}, nil
			},
		}
		runner := NewLoopRunner(loop, &fakeEmitter{byTS: map[int64]error{}}, cp, source.NewGuard(source.GuardConfig{}), 4, 1, NoopMetrics{})
		_, stop := startSchedulerInBubble(t, LoopSpec{
			Runner:            runner,
			Loop:              loop,
			Cadence:           cadence,
			Window:            time.Minute,
			MaxBackfill:       time.Hour,
			MaxCatchupPerTick: 1,
		})
		defer stop()

		// AR-M-tick: first collect fires immediately on election (t=0).
		synctest.Wait()
		if got := loop.count(); got != 1 {
			t.Fatalf("at t=0: collect count = %d, want 1", got)
		}

		// Below cadence * (1 - jitterFrac) = 54s: no second tick yet.
		time.Sleep(50 * time.Second)
		synctest.Wait()
		if got := loop.count(); got != 1 {
			t.Fatalf("at t=50s: collect count = %d, want 1", got)
		}

		// Past cadence * (1 + jitterFrac) = 66s: second tick must have fired within [54s, 66s].
		time.Sleep(17 * time.Second)
		synctest.Wait()
		if got := loop.count(); got != 2 {
			t.Fatalf("at t=67s: collect count = %d, want 2", got)
		}
		dt := loop.at(1).Sub(loop.at(0))
		if dt < 54*time.Second || dt > 66*time.Second {
			t.Fatalf("interval between tick 1 and tick 2 = %v, want within [54s, 66s]", dt)
		}
	})
}

func TestSchedulerTimingCatchupBurstAndBreather(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		key := model.CheckpointKey{SourceInstance: "pk", Loop: "analytics", OutputFingerprint: "fp"}
		cp := newMemCP()
		cadence := time.Minute
		start := time.Now().UTC()
		// Seed a frontier 10 minutes behind bubble start so Collect reports a multi-window backlog.
		frontier := start.Add(-10 * time.Minute)
		_ = cp.Save(context.Background(), key, model.Watermark{Time: frontier, Epoch: 1})

		loop := &timingLoop{
			key:     key,
			cadence: cadence,
			fn: func(_ context.Context, since model.Watermark, _ int) (model.Batch, error) {
				next := since.Time.Add(time.Minute)
				return model.Batch{
					Key:       key,
					Watermark: model.Watermark{Time: next},
				}, nil
			},
		}
		runner := NewLoopRunner(loop, &fakeEmitter{byTS: map[int64]error{}}, cp, source.NewGuard(source.GuardConfig{}), 4, 1, NoopMetrics{})
		_, stop := startSchedulerInBubble(t, LoopSpec{
			Runner:            runner,
			Loop:              loop,
			Cadence:           cadence,
			Window:            time.Minute,
			MaxBackfill:       time.Hour,
			MaxCatchupPerTick: 3, // 1 initial + 2 accelerated ticks at catchupInterval (2s), then 1 cadence breather.
		})
		defer stop()

		// Tick 1 at t=0.
		synctest.Wait()
		if got := loop.count(); got != 1 {
			t.Fatalf("at t=0: collect count = %d, want 1", got)
		}

		// Tick 2 at exact catchupInterval (2s, unjittered).
		time.Sleep(catchupInterval - time.Millisecond)
		synctest.Wait()
		if got := loop.count(); got != 1 {
			t.Fatalf("just before first catch-up tick: count = %d, want 1", got)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if got := loop.count(); got != 2 {
			t.Fatalf("at t=2s: collect count = %d, want 2", got)
		}

		// Tick 3 at t=4s (reaches burst cap maxCatchupPerTick-1 = 2).
		time.Sleep(catchupInterval)
		synctest.Wait()
		if got := loop.count(); got != 3 {
			t.Fatalf("at t=4s: collect count = %d, want 3", got)
		}

		// After the burst cap, the scheduler must take a full jittered cadence breather ([54s, 66s]),
		// then resume accelerated catch-up bursts (2s) on the remaining backlog.
		time.Sleep(50 * time.Second)
		synctest.Wait()
		if got := loop.count(); got != 3 {
			t.Fatalf("during cadence breather (+50s): collect count = %d, want 3", got)
		}
		time.Sleep(17 * time.Second)
		synctest.Wait()
		if got := loop.count(); got < 4 {
			t.Fatalf("after cadence breather (+67s): collect count = %d, want >= 4", got)
		}
		breather := loop.at(3).Sub(loop.at(2))
		if breather < 54*time.Second || breather > 66*time.Second {
			t.Fatalf("breather interval between tick 3 and tick 4 = %v, want within [54s, 66s]", breather)
		}
	})
}

func TestSchedulerTimingDegradedBackoffAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		key := model.CheckpointKey{SourceInstance: "pk", Loop: "analytics", OutputFingerprint: "fp"}
		cp := newMemCP()
		cadence := time.Minute
		loop := &timingLoop{
			key:     key,
			cadence: cadence,
			fn: func(_ context.Context, _ model.Watermark, call int) (model.Batch, error) {
				if call == 1 {
					return model.Batch{}, source.ErrGranularityUnexpected
				}
				return model.Batch{
					Key:       key,
					Watermark: model.Watermark{Time: time.Now().UTC()},
				}, nil
			},
		}
		runner := NewLoopRunner(loop, &fakeEmitter{byTS: map[int64]error{}}, cp, source.NewGuard(source.GuardConfig{}), 4, 1, NoopMetrics{})
		_, stop := startSchedulerInBubble(t, LoopSpec{
			Runner:            runner,
			Loop:              loop,
			Cadence:           cadence,
			Window:            time.Minute,
			MaxBackfill:       time.Hour,
			MaxCatchupPerTick: 3,
		})
		defer stop()

		// Tick 1 hits ErrGranularityUnexpected -> degrades the loop.
		synctest.Wait()
		if got := loop.count(); got != 1 {
			t.Fatalf("at t=0: collect count = %d, want 1", got)
		}
		if !runner.Degraded() {
			t.Fatal("expected runner to enter degraded mode after ErrGranularityUnexpected")
		}

		// Degraded backoff is exact DegradedBackoff (10m, unjittered).
		time.Sleep(DegradedBackoff - time.Second)
		synctest.Wait()
		if got := loop.count(); got != 1 {
			t.Fatalf("at DegradedBackoff-1s: collect count = %d, want 1 (no hammering)", got)
		}

		time.Sleep(time.Second)
		synctest.Wait()
		if got := loop.count(); got != 2 {
			t.Fatalf("at DegradedBackoff: collect count = %d, want 2", got)
		}
		if runner.Degraded() {
			t.Fatal("expected successful commit on tick 2 to clear degraded mode")
		}

		// Tick 2 enqueues asynchronously, so tickLoop may plan its next wait either after
		// the worker clears Degraded() (resuming normal jittered cadence [54s, 66s] immediately)
		// or just before (waiting one more DegradedBackoff before resuming normal cadence).
		// Accept both valid goroutine schedules without flaking under -race.
		time.Sleep(67 * time.Second)
		synctest.Wait()
		var dt time.Duration
		switch got := loop.count(); got {
		case 3:
			dt = loop.at(2).Sub(loop.at(1))
		case 2:
			time.Sleep(DegradedBackoff - 67*time.Second)
			synctest.Wait()
			if got := loop.count(); got != 3 {
				t.Fatalf("at 2*DegradedBackoff: collect count = %d, want 3", got)
			}
			time.Sleep(67 * time.Second)
			synctest.Wait()
			if got := loop.count(); got != 4 {
				t.Fatalf("after recovery (+67s): collect count = %d, want 4", got)
			}
			dt = loop.at(3).Sub(loop.at(2))
		default:
			t.Fatalf("at DegradedBackoff+67s: collect count = %d, want 2 or 3", got)
		}
		if dt < 54*time.Second || dt > 66*time.Second {
			t.Fatalf("recovered cadence interval = %v, want within [54s, 66s]", dt)
		}
	})
}

func TestSchedulerTimingQuotaBackoffAndReset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		key := model.CheckpointKey{SourceInstance: "pk", Loop: "analytics", OutputFingerprint: "fp"}
		cp := newMemCP()
		cadence := 30 * time.Second
		loop := &timingLoop{
			key:     key,
			cadence: cadence,
			fn: func(_ context.Context, _ model.Watermark, call int) (model.Batch, error) {
				if call <= 2 {
					return model.Batch{}, source.ErrQuotaExceeded
				}
				return model.Batch{
					Key:       key,
					Watermark: model.Watermark{Time: time.Now().UTC()},
				}, nil
			},
		}
		runner := NewLoopRunner(loop, &fakeEmitter{byTS: map[int64]error{}}, cp, source.NewGuard(source.GuardConfig{}), 4, 1, NoopMetrics{})
		_, stop := startSchedulerInBubble(t, LoopSpec{
			Runner:            runner,
			Loop:              loop,
			Cadence:           cadence,
			Window:            time.Minute,
			MaxBackfill:       time.Hour,
			MaxCatchupPerTick: 1,
		})
		defer stop()

		// Tick 1 returns ErrQuotaExceeded -> streak=1 -> wait = 60s ± 10% = [54s, 66s].
		synctest.Wait()
		if got := loop.count(); got != 1 {
			t.Fatalf("at t=0: collect count = %d, want 1", got)
		}
		time.Sleep(50 * time.Second)
		synctest.Wait()
		if got := loop.count(); got != 1 {
			t.Fatalf("streak=1 at +50s: collect count = %d, want 1", got)
		}
		time.Sleep(17 * time.Second)
		synctest.Wait()
		if got := loop.count(); got != 2 {
			t.Fatalf("streak=1 at +67s: collect count = %d, want 2", got)
		}

		// Tick 2 also returns ErrQuotaExceeded -> streak=2 -> wait = 120s ± 10% = [108s, 132s].
		// Measure relative to tick 2's actual firing time.
		sinceTick2 := time.Since(loop.at(1))
		time.Sleep(100*time.Second - sinceTick2)
		synctest.Wait()
		if got := loop.count(); got != 2 {
			t.Fatalf("streak=2 at +100s after tick 2: collect count = %d, want 2", got)
		}
		time.Sleep(33 * time.Second)
		synctest.Wait()
		if got := loop.count(); got != 3 {
			t.Fatalf("streak=2 at +133s after tick 2: collect count = %d, want 3", got)
		}

		// Tick 3 succeeded -> streak resets to 0 -> normal 30s ± 10% = [27s, 33s] cadence resumes.
		sinceTick3 := time.Since(loop.at(2))
		time.Sleep(34*time.Second - sinceTick3)
		synctest.Wait()
		if got := loop.count(); got != 4 {
			t.Fatalf("after quota reset (+34s after tick 3): collect count = %d, want 4", got)
		}
	})
}
