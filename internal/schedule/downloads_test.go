// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/checkpoint"
	"github.com/rknightion/genai-otel-bridge/internal/emit"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

type downloadTestLoop struct {
	fakeLoop
	control bool
	err     error
	calls   int
}

func (l *downloadTestLoop) IsDownload(model.Watermark) bool { return !l.control }

func (l *downloadTestLoop) Collect(context.Context, model.Watermark) (model.Batch, error) {
	l.calls++
	b := model.Batch{Key: l.Key(), Watermark: model.Watermark{Cursor: "next"}}
	if !l.control {
		b.Logs = allowedRecs(1)
	}
	return b, l.err
}

func downloadSpec(id string, em emit.Emitter, cp checkpoint.Checkpointer) LoopSpec {
	l := &downloadTestLoop{fakeLoop: fakeLoop{key: model.CheckpointKey{SourceInstance: id, Loop: "logs", OutputFingerprint: "fp"}}}
	r := NewLoopRunner(l, em, cp, allowModelGuard(), 1, 1, NoopMetrics{})
	return LoopSpec{Loop: l, Runner: r, Cadence: time.Minute}
}

type heldSave struct {
	*memCP
	resume chan struct{}
}

func (cp heldSave) Save(ctx context.Context, k model.CheckpointKey, w model.Watermark) error {
	select {
	case <-cp.resume:
		return cp.memCP.Save(ctx, k, w)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestDownloadLimitHoldsThroughDeliveryButNotSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(leaderCtx())
		defer cancel()
		cp := heldSave{newMemCP(), make(chan struct{})}
		deliver := make(chan struct{})
		em := emitterFunc(func(ctx context.Context, _ model.Batch) error {
			select {
			case <-deliver:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		a, b := downloadSpec("a", em, cp), downloadSpec("b", em, cp)
		control := downloadSpec("poll", em, cp.memCP)
		control.Loop.(*downloadTestLoop).control = true
		s := NewScheduler([]LoopSpec{a, b, control}, NoopMetrics{})
		s.SetMaxConcurrentDownloads(1)
		go s.Run(ctx)
		synctest.Wait()
		calls := func() int { return a.Loop.(*downloadTestLoop).calls + b.Loop.(*downloadTestLoop).calls }
		if calls() != 1 {
			t.Fatalf("collected %d downloads with the first delivery blocked", calls())
		}
		if w, _ := cp.Load(ctx, control.Loop.Key()); w.Cursor != "next" {
			t.Fatal("a blocked download stalled the control step")
		}
		close(deliver)
		synctest.Wait()
		// Both workers still owe a save. Further ticks must skip both loops.
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if calls() != 2 || !a.Runner.Busy() || !b.Runner.Busy() {
			t.Fatalf("want both downloads held at Save, got %d collects", calls())
		}
		close(cp.resume)
		synctest.Wait()
		for _, sp := range []LoopSpec{a, b} {
			if w, _ := cp.Load(ctx, sp.Loop.Key()); w.Cursor != "next" || sp.Runner.Busy() {
				t.Fatalf("%s did not commit after delivery", sp.Loop.Key())
			}
		}
	})
}

func TestDownloadWaitRechecksGateAndReleasesOnErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(leaderCtx())
		defer cancel()
		cp := newMemCP()
		a := downloadSpec("a", &fakeEmitter{logsErr: errors.New("retry")}, cp)
		b := downloadSpec("b", &fakeEmitter{}, cp)
		c := downloadSpec("c", &fakeEmitter{}, cp)
		asserter := &scriptedAsserter{res: source.ScopeMatched}
		b.Gate = source.NewScopeGate(source.ScopeGateConfig{Asserter: asserter, Store: cp, SourceInstance: "b", Digest: "fixture"})
		s := NewScheduler([]LoopSpec{a, b, c}, NoopMetrics{})
		s.SetMaxConcurrentDownloads(1)
		s.RunOnceForTest(ctx, a, time.Now()) // queued without a worker
		go s.RunOnceForTest(ctx, b, time.Now())
		synctest.Wait()
		if asserter.Calls() != 1 || b.Loop.(*downloadTestLoop).calls != 0 {
			t.Fatal("the queued payload must hold the slot while b waits with a matched scope")
		}
		time.Sleep(11 * time.Minute)
		asserter.res = source.ScopeMismatch
		go a.Runner.Run(ctx) // retryable rejection must free the slot
		synctest.Wait()
		if !b.Runner.Degraded() || b.Loop.(*downloadTestLoop).calls != 0 {
			t.Fatal("a stale match let a waiting loop download after a scope change")
		}
		if w, _ := cp.Load(ctx, a.Loop.Key()); w.Cursor != "" {
			t.Fatal("the rejected emit advanced its checkpoint")
		}
		l := c.Loop.(*downloadTestLoop)
		l.err = errors.New("download failed")
		s.RunOnceForTest(ctx, c, time.Now())
		l.err = nil
		go c.Runner.Run(ctx)
		s.RunOnceForTest(ctx, c, time.Now())
		synctest.Wait()
		if w, _ := cp.Load(ctx, c.Loop.Key()); w.Cursor != "next" || l.calls != 2 {
			t.Fatal("download failed to resume after collection error")
		}
	})
}

func TestDownloadLimitSurvivesLeadershipLoss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cp := newMemCP()
		em := emitterFunc(func(ctx context.Context, _ model.Batch) error {
			<-ctx.Done()
			return ctx.Err()
		})
		var specs []LoopSpec
		for i := range 12 {
			specs = append(specs, downloadSpec(fmt.Sprint(i), em, cp))
		}
		s := NewScheduler(specs, NoopMetrics{})
		s.SetMaxConcurrentDownloads(3)
		// Leave one stale chunk queued without a worker before the first election.
		s.RunOnceForTest(leaderCtx(), specs[0], time.Now())
		for term := 1; term <= 2; term++ {
			ctx, cancel := context.WithCancel(leaderCtx())
			done := make(chan struct{})
			go func() { defer close(done); s.Run(ctx) }()
			synctest.Wait()
			cancel()
			<-done
			var total int
			for _, sp := range specs {
				total += sp.Loop.(*downloadTestLoop).calls
			}
			if total != 1+3*term {
				t.Fatalf("term %d: got %d collects, want one stale then three per term and no cancelled waiters", term, total)
			}
		}
	})
}
