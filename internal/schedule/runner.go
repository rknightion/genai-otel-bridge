// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/checkpoint"
	"github.com/rknightion/genai-otel-bridge/internal/coordinate"
	"github.com/rknightion/genai-otel-bridge/internal/emit"
	"github.com/rknightion/genai-otel-bridge/internal/logging"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
	"github.com/rknightion/genai-otel-bridge/internal/telemetry/semconv"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

// [CP-C9] consecutive checkpoint-save failures before the loop enters degraded mode.
const checkpointFailThreshold = 5

// queuedBatch copies only the tick's trace identity: its context is cancelled before
// the worker runs. Cancellation and lease epoch must come from the live leader.
type queuedBatch struct {
	batch  model.Batch
	parent trace.SpanContext
	slot   downloadSlots
}

// LoopRunner owns one loop's bounded queue and its single emit worker (single-flight EMIT) plus a
// single-flight gate over COLLECTION ([CP-C1]) so the scheduler can never re-collect a window
// whose batch has not yet been emitted+saved (which would re-read a stale checkpoint and enqueue a
// duplicate). The last SAVED frontier is held in memory and is the source of truth for the next
// `since`, so on an emit/save failure the next collect re-pulls from the true saved position.
type LoopRunner struct {
	loop   source.Loop
	em     emit.Emitter
	cp     checkpoint.Checkpointer
	guard  *source.Guard
	q      chan queuedBatch
	m      Metrics
	id     LoopID // [#387] self-metrics identity {source, loop}
	name   string // id.Loop: the loop's name in logs, spans and limiter keys
	maxDPM int    // hard ≤ N points per (series, minute); from governance.max_dpm (default 1)
	// lim throttles the runner's warn lines (retryable-exhausted emit, checkpoint-save fail, refused write
	// whose reload failed, skip-with-gap) to ≤1/min per key so a stuck loop doesn't spam stdout; the metric
	// counters carry the true rate. Keys are "retry:<loop>" / "save:<loop>" / "refused:<loop>" /
	// "skip:<loop>:<reason>" — disjoint from the scheduler's keyspace.
	// The limiter is per runner, so its keys need no pipeline id.
	lim *logging.Limiter
	// pattrs are the pipeline's log attributes (tenant, pipeline) appended to every log line; nil in the
	// legacy shape [#521].
	pattrs []any

	mu            sync.Mutex
	busy          bool            // a batch is collected-but-not-yet-saved
	frontier      model.Watermark // last SAVED frontier (in-memory source of truth)
	hasFront      bool
	saveFails     int    // consecutive checkpoint-save failures
	degraded      bool   // terminal/degraded → scheduler backs off + alerts
	degradeReason string // [#120] reason of the current degrade, so the gauge is zeroed on the SAME {loop,reason} series
	firstOK       bool   // a first successful watermark commit has been logged this leadership (info, once)
	// [#94] backfill_unstorable de-duplication state: the frontier the abandoned-as-unstorable span was
	// last counted against, and the floor up to which whole minutes were already counted for it — so a
	// stuck loop (collect/emit failing, frontier pinned) counts the initial gap ONCE, then only the
	// ~cadence the floor advances each subsequent tick, instead of re-counting the whole span every tick.
	backfillCountedWm    time.Time
	backfillCountedFloor time.Time
}

// RunnerOption configures a LoopRunner beyond NewLoopRunner's positional parameters [#521].
type RunnerOption func(*LoopRunner)

// WithPipeline makes the runner's log lines carry the pipeline's tenant and pipeline attributes
// (Pipeline.LogAttrs) [#521]. A zero Pipeline adds nothing.
func WithPipeline(p Pipeline) RunnerOption {
	return func(r *LoopRunner) { r.pattrs = p.LogAttrs() }
}

func NewLoopRunner(loop source.Loop, em emit.Emitter, cp checkpoint.Checkpointer, guard *source.Guard, queueDepth int, maxDPM int, m Metrics, opts ...RunnerOption) *LoopRunner {
	if queueDepth < 1 {
		queueDepth = 1
	}
	if maxDPM < 1 {
		maxDPM = 1
	}
	id := MetricsLoopID(loop)
	r := &LoopRunner{loop: loop, em: em, cp: cp, guard: guard, q: make(chan queuedBatch, queueDepth), m: m, id: id, name: id.Loop, maxDPM: maxDPM, lim: logging.NewLimiter(time.Minute)}
	for _, o := range opts {
		o(r)
	}
	return r
}

// logArgs is kv followed by the pipeline's log attributes [#521].
func (r *LoopRunner) logArgs(kv ...any) []any { return append(kv, r.pattrs...) }

// Busy reports a collected-but-unsaved batch is in flight — the scheduler skips the tick. [CP-C1]
func (r *LoopRunner) Busy() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.busy }

// Degraded reports a terminal/degraded loop — the scheduler backs off (does not hammer). [CP-C8]
func (r *LoopRunner) Degraded() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.degraded }

// Since returns the lower bound for the next Collect: the in-memory saved frontier, or (on first
// poll / after a new leader) the persisted checkpoint. [CP-C1] — never a stale value behind an
// in-flight batch, because Busy() gates re-collection.
func (r *LoopRunner) Since(ctx context.Context) (model.Watermark, error) {
	r.mu.Lock()
	if r.hasFront {
		w := r.frontier
		r.mu.Unlock()
		return w, nil
	}
	r.mu.Unlock()
	return r.cp.Load(ctx, r.loop.Key())
}

// BackfillUnstorableMinutes reports how many whole minutes of NEWLY-unstorable span to count for a
// windowed loop whose watermark `wm` sits before `floor` (= now − max_backfill), recording the count
// so a stuck loop does not re-count the same abandoned span every tick. [#94] It counts the initial
// gap (floor − wm) once, then only the whole minutes the floor advances on subsequent ticks while the
// frontier stays pinned; a changed frontier (a successful catch-up advanced past) resets the baseline.
// Only whole minutes actually counted advance the stored floor, so sub-minute remainders are never
// dropped. Caller has already gated on windowed + non-zero + wm.Before(floor).
func (r *LoopRunner) BackfillUnstorableMinutes(wm, floor time.Time) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	from := wm
	if r.backfillCountedWm.Equal(wm) && r.backfillCountedFloor.After(from) {
		from = r.backfillCountedFloor // same pinned frontier: count only past what we already counted
	}
	mins := int(floor.Sub(from) / time.Minute)
	if mins <= 0 {
		return 0
	}
	r.backfillCountedWm = wm
	r.backfillCountedFloor = from.Add(time.Duration(mins) * time.Minute)
	return mins
}

// Reset clears per-leadership state on (re-)election [CP-R3]. Without it, a batch collected under a
// PRIOR leadership could linger in the queue and then be emitted under the NEW live leaderCtx —
// stale data, after an intervening leader already advanced the checkpoint. Reset (a) DRAINS the
// queue so no pre-election batch is processed, and (b) clears the in-memory frontier so the next
// Since() re-Loads the DURABLE checkpoint (which reflects the intervening leader's advance) rather
// than trusting a stale in-memory value. Called by Scheduler.Run BEFORE starting this leadership's
// goroutines, after the prior leadership's goroutines have exited (Scheduler.Run wg.Wait).
func (r *LoopRunner) Reset() {
	r.discardQueued()
	r.mu.Lock()
	r.clearDegradedLocked() // [#120] a new leadership starts clean
	r.busy, r.hasFront, r.frontier = false, false, model.Watermark{}
	r.saveFails = 0
	r.firstOK = false                                                      // a new leadership re-announces its first successful commit (liveness signal)
	r.backfillCountedWm, r.backfillCountedFloor = time.Time{}, time.Time{} // [#94] re-arm span-abandonment counting for the new leadership
	r.mu.Unlock()
}

// discardQueued runs only when the ticker and worker have both stopped.
func (r *LoopRunner) discardQueued() {
	for {
		select {
		case b := <-r.q:
			b.slot.release()
		default:
			return
		}
	}
}

// ClearDegradedGauge zeroes the loop_degraded gauge when leadership ends. [#369] Reset zeroes it only
// at the NEXT election on this process, and a cumulative last-value gauge never clears on its own, so a
// leader demoted while degraded would otherwise export 1 for as long as it lives while the new leader is
// healthy. It records 0 on the SAME {loop, reason} series and changes no other state: Reset at the next
// election still does the full reset. Called by Scheduler.Run after this leadership's goroutines exit.
func (r *LoopRunner) ClearDegradedGauge() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.degraded {
		r.m.LoopDegraded(r.id, r.degradeReason, false)
	}
}

// Enqueue marks the loop busy and hands the batch to the single worker (block-on-full backpressure).
// It records no queue depth: the worker owns the gauge [#372] (a read here raced the worker's receive).
func (r *LoopRunner) Enqueue(ctx context.Context, b model.Batch) error {
	return r.enqueue(ctx, b, nil)
}

func (r *LoopRunner) enqueue(ctx context.Context, b model.Batch, slot downloadSlots) error {
	r.mu.Lock()
	r.busy = true
	r.mu.Unlock()
	select {
	case r.q <- queuedBatch{batch: b, parent: trace.SpanContextFromContext(ctx), slot: slot}:
		return nil
	case <-ctx.Done():
		r.mu.Lock()
		r.busy = false
		r.mu.Unlock()
		return ctx.Err()
	}
}

// Run drains the queue with a single worker until leaderCtx is cancelled.
func (r *LoopRunner) Run(leaderCtx context.Context) {
	for {
		select {
		case <-leaderCtx.Done():
			return
		case b := <-r.q:
			// [CP-R3b] Go `select` picks RANDOMLY among ready cases, so a queued batch can be
			// dequeued in the SAME iteration leaderCtx is already done. Re-check before processing
			// so a stale batch is never emitted under a lost leadership.
			if leaderCtx.Err() != nil {
				b.slot.release()
				return
			}
			// [#372] Collection is single-flight with the emit (CP-C1), so at most one batch is ever queued
			// or in flight per loop and len(r.q) is always 0 here. queue_depth therefore reports the batch in
			// flight: 1 for the whole emit and commit, 0 once it is handled. A slow or failing emit holds it at
			// 1, which is what GenaiOtelBridgeQueueBackpressure alerts on.
			r.m.QueueDepth(r.id, 1)
			ctx := trace.ContextWithSpanContext(leaderCtx, b.parent)
			ctx, span := otel.Tracer(tracerName).Start(ctx, semconv.LoopEmitSpan, trace.WithAttributes(semconv.LoopKey.String(r.name)))
			r.processBatch(ctx, b.batch, b.slot)
			span.End()
			r.m.QueueDepth(r.id, 0)
		}
	}
}

// ProcessBatch splits the ORIGINAL batch into per-bucket sub-batches (ascending) and applies the
// advance/skip decision per bucket. The watermark only moves forward and stays a contiguous prefix.
//   - [AR-C3] split pre-guard so a fully guard-dropped bucket still advances (counted), no stall.
//   - [CP-C2] on FULL completion the whole polled window up to `until` (= b.Watermark.Time) is
//     handled — including confirmed-empty/omitted-zero buckets — so the frontier advances to `until`
//     even when zero samples were emitted (a quiet window must NOT inflate window_lag forever).
//   - [AR-C2] commit ONCE per batch, not per bucket.
//   - [CP-C7/C8] a terminal-halt reject (bad-encoding OR unknown request-level 400) degrades the loop
//     (no advance, alert, scheduler backs off) instead of advancing-past (silent loss) or hammering.
func (r *LoopRunner) ProcessBatch(leaderCtx context.Context, b model.Batch) {
	r.processBatch(leaderCtx, b, nil)
}

func (r *LoopRunner) processBatch(leaderCtx context.Context, b model.Batch, slot downloadSlots) {
	defer func() { r.mu.Lock(); r.busy = false; r.mu.Unlock() }()
	// [CP-R3b] Never emit under a cancelled leadership — belt-and-suspenders for the Run select-race
	// above and for any direct caller. (Emit takes leaderCtx and would fail anyway, but we must not
	// even begin processing a stale batch.)
	if leaderCtx.Err() != nil {
		slot.release()
		return
	}
	// [logs] Emit any log records (the logs-export loop's per-tick chunk) BEFORE the metric path. A
	// terminal/retryable reject aborts WITHOUT advancing (degrade / re-pull) — so the cursor isn't
	// committed and the loop re-does the step idempotently. On success/skip-with-gap, fall through to the
	// shared commit below, which persists Watermark.Time + Cursor (cursor advances even mid-window). The
	// metric path is a no-op for a logs-only batch (no Samples ⇒ no buckets). CoalesceDPM is samples-only
	// (logs go to Loki, not the 1DPM-capped metric plane), so it is not applied to Logs.
	proceed := len(b.Logs) == 0 || r.processLogs(leaderCtx, b)
	// The worker stays busy until the durable save returns, but the log
	// payload and its slot are no longer needed during that wait.
	b.Logs = nil
	slot.release()
	if !proceed {
		return
	}
	// [followup §0] Hard DPM cap: coalesce to ≤ maxDPM points per (series, 60s minute) BEFORE the
	// per-bucket split, so a sub-minute/grouped source can't fan multiple same-minute points into
	// separate accepted emits (>1DPM). No-op on the 1-min Portkey shape. Suppressions are counted.
	var capped int
	b.Samples, capped = emit.CoalesceDPM(b.Samples, r.maxDPM)
	if capped > 0 {
		r.m.SamplesCapped(r.id, capped)
	}
	epoch := coordinate.EpochFromContext(leaderCtx)
	var frontier time.Time
	advanced := false
	for _, bucket := range splitByBucket(b) {
		bucketTime := bucket.Samples[0].Timestamp
		sub, dropped := r.guard.Sanitize(bucket)
		if dropped > 0 {
			r.m.GuardDropped(r.id, dropped)
		}
		if len(sub.Samples) == 0 {
			frontier, advanced = bucketTime, true // [AR-C3] whole bucket guard-dropped → advance past (counted)
			continue
		}
		err := r.em.Emit(leaderCtx, sub)
		switch {
		case err == nil:
			frontier, advanced = bucketTime, true
			r.m.EmittedSamples(r.id, len(sub.Samples))
		case isAdvancePast(err): // duplicate-timestamp / too-old / 413: known sample-reject → skip-with-gap
			r.m.SamplesSkipped(r.id, rejectReason(err), len(sub.Samples))
			if r.lim.Allow("skip:" + r.name + ":" + rejectReason(err)) {
				slog.Warn("samples skipped (advancing past, counted gap)", r.logArgs("loop", r.name, "reason", rejectReason(err), "count", len(sub.Samples))...)
			}
			frontier, advanced = bucketTime, true
		case isTerminalHalt(err): // [CP-C7/C8] bad-encoding OR unknown request-level 400 → degrade, no advance
			r.m.EmitError(r.id, rejectReason(err))
			if advanced {
				// [round3-#2] partial advance to an INTERIOR bucket (`frontier`), NOT the window end —
				// so it must carry an EMPTY cursor, not b.Watermark.Cursor (the window-END resume token).
				// Inert for the cursorless analytics loop; correctness for any future cursor-based source.
				r.commit(leaderCtx, b.Key, frontier, "", epoch)
			}
			// [#93] Enter degraded AFTER the interior commit, not before: commit()'s success path clears
			// r.degraded (to reset a transient checkpoint-save degrade), so degrading first would let the
			// interior commit immediately wipe the degrade and the scheduler would re-tick at cadence
			// instead of backing off to DegradedBackoff on the very tick that detected the terminal reject.
			// A later good collect+commit still clears it (Cdx-M5). enterDegraded logs once per transition,
			// so this also collapses the previously-doubled 'loop degraded' ERROR to one line per event.
			r.enterDegraded("terminal emit reject")
			return
		default: // RetryableError (5xx/429/exhausted): stop, no advance; re-pull next tick.
			if leaderCtx.Err() != nil {
				// [#368] Leadership lost or shutdown mid-emit: the error is the cancellation, not an emit
				// failure, so neither count nor warn (retryable_exhausted feeds the critical emit-failing
				// alert). Nothing advances: the interior commit below would no-op on the cancelled ctx anyway.
				return
			}
			r.m.EmitError(r.id, "retryable_exhausted")
			if r.lim.Allow("retry:" + r.name) {
				slog.Warn("emit failed after retries; will re-pull next tick", r.logArgs("loop", r.name)...)
			}
			if advanced {
				r.commit(leaderCtx, b.Key, frontier, "", epoch) // [round3-#2] interior bucket → empty cursor
			}
			return
		}
	}
	// [CP-C2] full completion ⇒ advance to the polled settled cutoff `until`, covering empty tails.
	// [logs] The Cursor!="" arm persists a cursor-ONLY step (no Time advance) at the zero Time — the
	// logs-export FIRST window runs at Time==zero (nothing completed yet), so stepIdle's "job created,
	// not yet started" cursor would otherwise never persist and the machine would loop on window 1
	// forever. The same-Time/cursor-change relaxation in commit()+CheckMonotonic makes the write stick.
	if target := b.Watermark.Time; advanced || !target.IsZero() || b.Watermark.Cursor != "" {
		// [#371] last_success is when the collector last finished a collection without failing, so it is
		// stamped with the wall clock and a quiet source (empty windows, still committed per CP-C2) does not
		// read as a stale poller. How far behind the data is belongs to window_lag. Stamped only when this
		// commit landed (not failed, fenced or stale) and only at a non-zero Time (a cursor-only
		// first-window step has no completed window). Interior partial commits above do not stamp.
		if r.commit(leaderCtx, b.Key, target, b.Watermark.Cursor, epoch) && !target.IsZero() {
			r.m.LastSuccess(r.id, time.Now())
		}
	}
}

// processLogs sanitises + emits a logs chunk (the logs-export loop emits Logs, never Samples). Returns
// true to PROCEED to the shared commit (a clean emit, an all-dropped chunk, or a known skip-with-gap
// reject), false to ABORT without advancing (a terminal-halt degrades the loop; a retryable failure
// re-pulls) — so the cursor is not persisted and the loop re-does the step idempotently next tick.
func (r *LoopRunner) processLogs(leaderCtx context.Context, b model.Batch) bool {
	// [#98] Key the cardinality budget on the full checkpoint-key identity ("instance/loop/fingerprint"),
	// not the bare loop name — otherwise two source instances that both run a same-named loop share (and
	// starve) one budget pool. Key().String() is a FROZEN-safe accessor, so no seam changes.
	kept, dropped := r.guard.SanitizeLogs(r.loop.Key().String(), b.Logs)
	if dropped > 0 {
		r.m.GuardDropped(r.id, dropped)
	}
	if len(kept) == 0 {
		return true // nothing to emit (all guard-dropped / empty) — still commit the cursor/time
	}
	err := r.em.Emit(leaderCtx, model.Batch{Key: b.Key, Logs: kept})
	switch {
	case err == nil:
		r.m.EmittedLogs(r.id, len(kept))
		// [self-obs] last_success for the logs loops (logs_export, runs) is stamped at the shared commit in
		// ProcessBatch [#371], only at a non-zero window Time, so they feed scrape_healthy and the
		// poller-stale/leader-absent alerts. Stamping here as well would land before the commit did.
		return true
	case isAdvancePast(err): // known per-record reject → skip-with-gap, advance
		r.m.SamplesSkipped(r.id, rejectReason(err), len(kept))
		if r.lim.Allow("skip:" + r.name + ":" + rejectReason(err)) {
			slog.Warn("log records skipped (advancing past, counted gap)", r.logArgs("loop", r.name, "reason", rejectReason(err), "count", len(kept))...)
		}
		return true
	case isTerminalHalt(err): // [CP-C7/C8] bad-encoding / unknown 4xx → degrade, no advance
		r.m.EmitError(r.id, rejectReason(err))
		r.enterDegraded("terminal emit reject (logs)")
		return false
	default: // retryable exhausted → no advance, re-pull (idempotent: cursor not committed)
		if leaderCtx.Err() != nil {
			return false // [#368] cancelled mid-emit (leadership loss / shutdown): not a failure, no count
		}
		r.m.EmitError(r.id, "retryable_exhausted")
		if r.lim.Allow("retry:" + r.name) {
			slog.Warn("emit failed after retries; will re-pull next tick (logs)", r.logArgs("loop", r.name)...)
		}
		return false
	}
}

// commit persists the watermark once (monotonic + epoch-fenced) and updates the in-memory frontier
// (the next `since`). [CP-C9] repeated save failures degrade the loop; a success clears it. [CP-C1]
// It reports whether the Save landed: false for a cancelled context, a failed save, or any stale write
// (benign or fenced).
func (r *LoopRunner) commit(ctx context.Context, key model.CheckpointKey, t time.Time, cursor string, epoch int64) (committed bool) {
	// [ext-review-2] Re-check leadership immediately before the Save: the watermark must never
	// advance (durably OR in-memory) once leadership is lost. The OTLP emitter and the prod ConfigMap
	// checkpointer both honour ctx cancellation, so in the valid lease+configmap config a lost-mid-Emit
	// window already cannot advance the durable checkpoint; but a ctx-IGNORING checkpointer (the dev
	// file impl, or any future backend) would otherwise advance here on a Save that ran after the
	// leaderCtx was cancelled. The invariant "no emit/advance under lost leadership" must hold
	// independent of a backend's ctx handling. (Emitting a settled bucket under a just-lost leadership
	// is itself harmless — the next leader re-emits it deterministically — so the gate lives at the
	// advance, not the emit.)
	if ctx.Err() != nil {
		return false
	}
	ctx, span := otel.Tracer(tracerName).Start(ctx, semconv.LoopCommitSpan, trace.WithAttributes(semconv.LoopKey.String(r.name)))
	defer span.End()
	w := model.Watermark{Time: t, Cursor: cursor, Epoch: epoch}
	err := r.cp.Save(ctx, key, w)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		if !errors.Is(err, checkpoint.ErrStaleWrite) {
			span.SetAttributes(semconv.OutcomeKey.String("error"))
			if ctx.Err() != nil {
				// [#368] The save was cut short by leadership loss or shutdown: not a checkpoint failure, so
				// no checkpoint_save count, no warn and no saveFails step towards the degrade threshold.
				return false
			}
			r.saveFails++
			r.m.EmitError(r.id, "checkpoint_save")
			if r.saveFails >= checkpointFailThreshold && r.setDegradedLocked("checkpoint-save failures") {
				slog.Error("loop degraded: repeated checkpoint-save failures", r.logArgs("loop", r.name, "fails", r.saveFails)...)
			} else if r.lim.Allow("save:" + r.name) {
				slog.Warn("checkpoint save failed", r.logArgs("loop", r.name, "fails", r.saveFails)...)
			}
			return false
		}
		// [round3-#3] ErrStaleWrite has two cases: benign already-advanced (the write makes no progress
		// over durable - an intervening or concurrent leader is at or ahead of us) vs a write FENCED by
		// a higher durable epoch (it would have made progress, but the attempted epoch was stale). A fresh
		// Lease starts at epoch 1; a failed Lease read is retried before polling, not used as epoch 0.
		// The fenced case must NOT be silent: it freezes durable progress while the loop looks healthy.
		// Count and log it, and re-sync the in-memory frontier to durable in both cases so Since() never
		// runs ahead of a rejected write.
		if stored, lerr := r.cp.Load(ctx, key); lerr == nil {
			span.SetAttributes(semconv.OutcomeKey.String("stale"))
			// [#368] Under a cancelled ctx the fence is the expected hand-over to the next (higher-epoch)
			// leader, not a stuck loop: the write stays rejected, but it is neither counted nor degraded.
			if isFencedWrite(stored, w) && ctx.Err() == nil {
				span.SetAttributes(semconv.OutcomeKey.String("fenced"))
				r.m.EmitError(r.id, "checkpoint_fenced")
				slog.Warn("checkpoint forward-write fenced (stale-epoch or concurrent leader); not advancing",
					r.logArgs("loop", r.name, "attempted", w.Time, "durable", stored.Time, "epoch", epoch, "durable_epoch", stored.Epoch)...)
				// [#367] A fenced loop is stuck until the epoch situation changes, so back off instead of
				// re-collecting and re-emitting the same window at full cadence. A later successful commit clears
				// it; Reset on re-election clears it too.
				r.enterDegradedLocked("checkpoint fenced")
			}
			r.frontier, r.hasFront = stored, true
		} else {
			span.SetAttributes(semconv.OutcomeKey.String("error"))
			// [#812] Without the stored position a fence cannot be told from a benign stale write, so report
			// the save that did not land. The frontier stays put: the next tick re-pulls and classifies again.
			// [#368] A read cut short by leadership loss or shutdown is not a failure.
			if ctx.Err() == nil {
				r.m.EmitError(r.id, "checkpoint_save")
				if r.lim.Allow("refused:" + r.name) {
					slog.Warn("checkpoint write refused and the stored position could not be read; not advancing",
						r.logArgs("loop", r.name, "attempted", w.Time, "epoch", epoch, "err", err, "load_err", lerr)...)
				}
			}
		}
		return false
	}
	span.SetAttributes(semconv.OutcomeKey.String("committed"))
	r.saveFails = 0
	r.clearDegradedLocked() // a successful save clears a transient (e.g. ConfigMap-outage) degrade
	if !r.firstOK {
		// First durable advance this leadership — a positive "leader is alive and emitting" signal on
		// stdout (commit already logs under r.mu, so this is consistent). Uniform across samples + logs
		// loops since both reach commit. Re-armed by Reset on (re-)election.
		r.firstOK = true
		slog.Info("loop committed first watermark advance (leader healthy)", r.logArgs("loop", r.name, "watermark", w.Time)...)
	}
	// Mirror the durable advance in memory so Since() never trails it. Update on a forward Time OR a
	// same-Time CURSOR advance to a NON-EMPTY cursor (a logs-export job step within a window) — matching
	// the relaxed fence — but never backward. The non-empty guard means an interior-bucket sample commit
	// (which writes an empty cursor, round3-#2) at an equal Time can never clobber a loop's live cursor:
	// a loop is either cursor-bearing (logs) or bucketed (samples), never both, so this is belt-and-braces.
	if !r.hasFront || w.Time.After(r.frontier.Time) || (w.Time.Equal(r.frontier.Time) && w.Cursor != "" && w.Cursor != r.frontier.Cursor) {
		r.frontier, r.hasFront = w, true
	}
	return true
}

// isFencedWrite reports whether a write rejected with ErrStaleWrite was FENCED (it would have made
// progress over the durable value) rather than benign already-advanced. [#367] A forward Time is fenced
// whatever the epochs. A same-Time step to a new non-empty Cursor (a logs-export job step) is fenced
// when the durable epoch is higher: CheckMonotonic accepts that step at an equal epoch, so its rejection
// is the epoch fence. An empty cursor at the durable Time (an interior-bucket commit) is not progress.
func isFencedWrite(stored, w model.Watermark) bool {
	if stored.Time.Before(w.Time) {
		return true
	}
	return stored.Epoch > w.Epoch && stored.Time.Equal(w.Time) && w.Cursor != "" && w.Cursor != stored.Cursor
}

// Degrade lets the SCHEDULER mark a loop degraded for a collect-side terminal condition it detects
// (e.g. a persistent granularity flip), reusing the same degraded/backoff path as a terminal emit
// reject — the scheduler then backs off to degradedBackoff instead of re-pulling every tick. A later
// successful collect+save clears it (commit resets degraded). [Cdx-M5]
func (r *LoopRunner) Degrade(reason string) { r.enterDegraded(reason) }

func (r *LoopRunner) enterDegraded(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.enterDegradedLocked(reason)
}

// enterDegradedLocked degrades the loop and logs the loud halt once per transition. Caller holds r.mu.
func (r *LoopRunner) enterDegradedLocked(reason string) {
	if r.setDegradedLocked(reason) {
		slog.Error("loop degraded (loud halt, scheduler will back off)", r.logArgs("loop", r.name, "reason", reason)...)
	}
}

// setDegradedLocked sets the flag, reason and gauge [#120], and reports whether the loop was healthy
// before. An already degraded loop keeps its first reason. Caller holds r.mu and logs the transition.
func (r *LoopRunner) setDegradedLocked(reason string) bool {
	if r.degraded {
		return false
	}
	r.degraded, r.degradeReason = true, reason
	r.m.LoopDegraded(r.id, reason, true)
	return true
}

// clearDegradedLocked undoes setDegradedLocked, zeroing the gauge on the SAME {loop, reason} series so it
// cannot stick at 1 [#120]. Caller holds r.mu.
func (r *LoopRunner) clearDegradedLocked() {
	if !r.degraded {
		return
	}
	r.m.LoopDegraded(r.id, r.degradeReason, false)
	r.degraded, r.degradeReason = false, ""
}

// splitByBucket groups samples by timestamp, ascending — one sub-batch per bucket (per-bucket
// emit granularity for partial-accept correctness, F10).
func splitByBucket(b model.Batch) []model.Batch {
	groups := map[int64][]model.Sample{}
	for _, s := range b.Samples {
		ns := s.Timestamp.UnixNano()
		groups[ns] = append(groups[ns], s)
	}
	keys := make([]int64, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]model.Batch, 0, len(keys))
	for _, k := range keys {
		out = append(out, model.Batch{Key: b.Key, Samples: groups[k]})
	}
	return out
}

func isAdvancePast(err error) bool {
	var re *emit.RejectError
	return errors.As(err, &re) && re.AdvancesPast()
}

// isTerminalHalt: a non-retryable reject that must NOT advance the watermark — bad-encoding (our
// bug) OR an unknown request-level 400 ([CP-C7]: advancing past it would be silent data loss on a
// misconfiguration). Both degrade the loop (loud, scheduler backs off) rather than hammer/lose.
func isTerminalHalt(err error) bool {
	var re *emit.RejectError
	return errors.As(err, &re) && (re.Reason == emit.ReasonBadEncoding || re.Reason == emit.ReasonUnknown)
}

func rejectReason(err error) string {
	var re *emit.RejectError
	if errors.As(err, &re) {
		switch re.Reason {
		case emit.ReasonDuplicateTimestamp:
			return "duplicate_timestamp"
		case emit.ReasonTooOld:
			return "too_old"
		case emit.ReasonPayloadTooLarge:
			return "payload_too_large"
		case emit.ReasonBadEncoding:
			return "bad_encoding"
		case emit.ReasonUnknown:
			return "unknown_4xx"
		}
	}
	return "unknown"
}
