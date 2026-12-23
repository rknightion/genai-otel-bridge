# internal/schedule

Tick/collect/enqueue/emit driver (`scheduler.go`) and watermark state machine (`LoopRunner` in
`runner.go`). Uses `loopid.ID` (`MetricsLoopNamer` for fan-out loops) and optional `LoopSpec.Pipeline` /
`LoopSpec.Gate`. `Scheduler.Run` calls `Elected(leaderCtx)` once per distinct gate before starting
loops and `Reset()` after goroutines join.

## Invariants

- **Single-flight:** `Busy()` skips overlapping ticks; `Since()` reads the in-memory saved frontier
  (never re-reads checkpoint) so windows cannot overlap.
- **Watermark advance:** `ProcessBatch` splits into ascending per-bucket sub-batches. Quiet/empty
  windows advance past `until` and stamp `io_m7kni_exporter_collector_last_success_timestamp_seconds` with the wall clock on a full-completion commit
  (prevents false staleness, #371). Interior commits carry empty `Cursor`.
- **Epoch-fenced commit:** `commit()` re-checks `ctx.Err()` before `Save()`. Genuine fences (durable
  time behind attempt, or same-time cursor step under higher epoch) fire `checkpoint_fenced` and
  degrade; all stale writes resync the in-memory frontier to durable. If that reload fails the cause is
  unknown: count `checkpoint_save`, warn, leave the frontier alone and do not degrade (#812). Self-tracing
  emits `loop.commit` with fixed `outcome` (`committed|fenced|stale|error`).
- **Leadership-loss & cancellation:** `Run()` and `ProcessBatch()` re-check `ctx.Err()` before emit.
  Post-cancellation errors (shutdown/lease loss) never count in `emit_errors_total` or degrade.
- **Scope gate handling:** `ScopeWait` records no lag/error; `ScopeMismatched` degrades (`scope_mismatch`);
  gate `ErrAuth` counts `AuthError` and feeds the shared auth/quota backoff streak (#537).

## Behaviour

- `ErrQuotaExceeded` and `ErrAuth` share an exponential cadence-doubling backoff up to `DegradedBackoff`
  (reset on successful `Collect`; `ErrAuth` remains a counted `emit_errors_total{kind="collect"}` error).
- Tick interval has 10% jitter; terminal/degraded backoff is 10m (cleared on save; 5 save failures or
  1 fence degrade). `Scheduler.Run` zeroes `loop_degraded` when leadership ends.
- **Snapshot loops (`Window == 0`):** skip catch-up acceleration and `backfill_unstorable`, except
  cursor-driven log loops while `Cursor != ""` and `len(Logs) > 0` (bounded by `max_catchup_per_tick`, #374).
- **Bounded queue:** `Enqueue` blocks on full; single-flight means at most 1 batch in flight (`queue_depth`
  is 1 from dequeue until `ProcessBatch` returns, #372).
- `SetBeat` reports tick attempts into `/healthz` so retry/degraded backoffs stay healthy.
