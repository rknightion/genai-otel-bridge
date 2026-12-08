// Formal model of leader lease election, epoch-fenced monotonic checkpoint commits,
// and LoopRunner.Reset() drain barrier across internal/coordinate/{lease,dynamodb},
// internal/checkpoint/checkpoint.go (CheckMonotonic), and internal/schedule/{scheduler,runner}.go.
// Gap surfaced in Go code: K8s lease.go:180-186 reads LeaseTransitions via a separate Get without
// verifying HolderIdentity == c.identity (DynamoDB acquire returns fence atomically); tracked as follow-up.
module leader_checkpoint {
  pure val NONE = "none"
  pure val R1 = "r1"
  pure val R2 = "r2"
  pure val REPLICAS = Set(R1, R2)
  pure val CURSORS = Set("c1", "c2")
  pure val MAX_TIME = 6
  type Watermark = { tm: int, cursor: str, epoch: int }
  type Batch = { tm: int, cursor: str, collectedEpoch: int }
  type Lease = { holder: str, epoch: int, expired: bool }
  type Replica = {
    phase: str, ctxLive: bool, epoch: int,       // "Standby"|"Acquired"|"Leading"|"Draining"
    workerActive: bool, tickerActive: bool,      // Scheduler.Run goroutines
    busy: bool, hasQueue: bool, queued: Batch,   // single-flight gate (CP-C1) + 1-slot r.q
    inFlight: bool, flight: Batch,               // worker mid-Emit / mid-Commit
    hasFront: bool, frontier: Watermark,         // in-memory saved frontier (Since)
    degraded: bool,                              // loop_degraded backoff (#367 / #369)
  }
  type Audit = {
    prevDurable: Watermark, resetHadActiveWorker: bool,
    lastEmittedEpoch: int, lastEmittedBatchEpoch: int,
    lastCommitCtxLive: bool, lastCommitFromStaleEpoch: bool,
  }

  pure val ZERO_WM: Watermark = { tm: 0, cursor: "", epoch: 0 }
  pure val ZERO_BATCH: Batch = { tm: 0, cursor: "", collectedEpoch: 0 }
  pure val INIT_REPLICA: Replica = {
    phase: "Standby", ctxLive: false, epoch: 0, workerActive: false, tickerActive: false,
    busy: false, hasQueue: false, queued: ZERO_BATCH, inFlight: false, flight: ZERO_BATCH,
    hasFront: false, frontier: ZERO_WM, degraded: false,
  }

  var lease: Lease
  var durable: Watermark
  var replicas: str -> Replica
  var audit: Audit
  pure def checkMonotonic(stored: Watermark, inc: Watermark): bool =
    inc.epoch >= stored.epoch and (inc.tm > stored.tm or (inc.tm == stored.tm and inc.cursor != stored.cursor))
  pure def isFencedWrite(stored: Watermark, inc: Watermark): bool =
    stored.tm < inc.tm or (stored.epoch > inc.epoch and stored.tm == inc.tm and inc.cursor != "" and inc.cursor != stored.cursor)
  def idleAudit: Audit = {
    prevDurable: durable, resetHadActiveWorker: false, lastEmittedEpoch: 0,
    lastEmittedBatchEpoch: 0, lastCommitCtxLive: true, lastCommitFromStaleEpoch: false,
  }

  action init = all {
    lease' = { holder: NONE, epoch: 0, expired: false },
    durable' = ZERO_WM,
    replicas' = Map(R1 -> INIT_REPLICA, R2 -> INIT_REPLICA),
    audit' = { prevDurable: ZERO_WM, resetHadActiveWorker: false, lastEmittedEpoch: 0,
               lastEmittedBatchEpoch: 0, lastCommitCtxLive: true, lastCommitFromStaleEpoch: false },
  }

  // Acquire an unheld or expired lease, bumping monotonic epoch (#375 / DynamoDB ADD fence).
  action acquire(r: str): bool = {
    val rep = replicas.get(r)
    val nextEpoch = lease.epoch + 1
    all {
      rep.phase == "Standby", lease.holder == NONE or lease.expired,
      lease' = { holder: r, epoch: nextEpoch, expired: false },
      replicas' = replicas.set(r, { ...rep, phase: "Acquired", ctxLive: true, epoch: nextEpoch }),
      durable' = durable, audit' = idleAudit,
    }
  }

  // Lease expires without immediately cancelling old holder's leaderCtx (split-brain overlap).
  action leaseExpire = all {
    lease.holder != NONE, not(lease.expired),
    lease' = { ...lease, expired: true }, durable' = durable, replicas' = replicas, audit' = idleAudit,
  }

  // OnStartedLeading -> Scheduler.Run -> LoopRunner.Reset() -> spawn worker/ticker (CP-R3 / ext-review-3).
  action startAndReset(r: str): bool = {
    val rep = replicas.get(r)
    all {
      rep.phase == "Acquired",
      replicas' = replicas.set(r, {
        ...rep, phase: if (rep.ctxLive) "Leading" else "Draining",
        workerActive: rep.ctxLive, tickerActive: rep.ctxLive,
        busy: false, hasQueue: false, queued: ZERO_BATCH, hasFront: false, frontier: ZERO_WM, degraded: false,
      }),
      lease' = lease, durable' = durable,
      audit' = { ...idleAudit, resetHadActiveWorker: rep.workerActive or rep.tickerActive },
    }
  }

  // Scheduler.tick -> Since -> Collect -> Enqueue (single-flight via Busy, CP-C1).
  action tickCollectEnqueue(r: str, advanceTime: bool, nextCursor: str): bool = {
    val rep = replicas.get(r)
    val base = if (rep.hasFront) rep.frontier else durable
    val b: Batch = { tm: if (advanceTime) base.tm + 1 else base.tm, cursor: if (advanceTime) "" else nextCursor, collectedEpoch: rep.epoch }
    all {
      rep.phase == "Leading", rep.ctxLive, rep.tickerActive, not(rep.busy), not(rep.hasQueue),
      if (advanceTime) base.tm < MAX_TIME else (nextCursor != "" and nextCursor != base.cursor),
      replicas' = replicas.set(r, { ...rep, busy: true, hasQueue: true, queued: b }),
      lease' = lease, durable' = durable, audit' = idleAudit,
    }
  }

  // LoopRunner.Run dequeues r.q; [CP-R3b] re-checks leaderCtx before emitting.
  action workerDequeue(r: str): bool = {
    val rep = replicas.get(r)
    all {
      rep.workerActive, not(rep.inFlight), rep.hasQueue, lease' = lease, durable' = durable,
      if (not(rep.ctxLive)) all {
        replicas' = replicas.set(r, { ...rep, workerActive: false, hasQueue: false, queued: ZERO_BATCH }),
        audit' = idleAudit,
      } else all {
        replicas' = replicas.set(r, { ...rep, hasQueue: false, queued: ZERO_BATCH, inFlight: true, flight: rep.queued }),
        audit' = { ...idleAudit, lastEmittedEpoch: rep.epoch, lastEmittedBatchEpoch: rep.queued.collectedEpoch },
      },
    }
  }

  // LoopRunner.ProcessBatch -> commit: pre-checks leaderCtx (ext-review-2), then RMW CheckMonotonic.
  action workerCommit(r: str): bool = {
    val rep = replicas.get(r)
    val inc: Watermark = { tm: rep.flight.tm, cursor: rep.flight.cursor, epoch: rep.epoch }
    all {
      rep.workerActive, rep.inFlight, lease' = lease,
      if (not(rep.ctxLive)) all {
        durable' = durable, audit' = idleAudit,
        replicas' = replicas.set(r, { ...rep, inFlight: false, flight: ZERO_BATCH, busy: false }),
      } else if (checkMonotonic(durable, inc)) all {
        durable' = inc,
        replicas' = replicas.set(r, { ...rep, inFlight: false, flight: ZERO_BATCH, busy: false, hasFront: true, frontier: inc, degraded: false }),
        audit' = { ...idleAudit, lastCommitCtxLive: rep.ctxLive, lastCommitFromStaleEpoch: rep.epoch < durable.epoch },
      } else all {
        durable' = durable, audit' = idleAudit,
        replicas' = replicas.set(r, {
          ...rep, inFlight: false, flight: ZERO_BATCH, busy: false,
          hasFront: true, frontier: durable, degraded: if (isFencedWrite(durable, inc)) true else rep.degraded,
        }),
      },
    }
  }

  // Renewal lapse, watchdog step-down, or SIGTERM cancels leaderCtx (ReleaseOnCancel = false).
  action cancelLeaderCtx(r: str): bool = {
    val rep = replicas.get(r)
    all {
      rep.phase.in(Set("Acquired", "Leading")), rep.ctxLive,
      replicas' = replicas.set(r, { ...rep, ctxLive: false, phase: if (rep.phase == "Leading") "Draining" else "Acquired" }),
      lease' = lease, durable' = durable, audit' = idleAudit,
    }
  }

  action tickerExit(r: str): bool = {
    val rep = replicas.get(r)
    all { rep.phase == "Draining", not(rep.ctxLive), rep.tickerActive,
          replicas' = replicas.set(r, { ...rep, tickerActive: false }), lease' = lease, durable' = durable, audit' = idleAudit }
  }

  action workerExit(r: str): bool = {
    val rep = replicas.get(r)
    all { rep.phase == "Draining", not(rep.ctxLive), rep.workerActive, not(rep.inFlight),
          replicas' = replicas.set(r, { ...rep, workerActive: false }), lease' = lease, durable' = durable, audit' = idleAudit }
  }

  // Scheduler.Run wg.Wait() + ClearDegradedGauge (#369) + coordinator <-leadDone barrier (#110).
  action drainFinish(r: str): bool = {
    val rep = replicas.get(r)
    all { rep.phase == "Draining", not(rep.workerActive), not(rep.tickerActive),
          replicas' = replicas.set(r, { ...rep, phase: "Standby", degraded: false }), lease' = lease, durable' = durable, audit' = idleAudit }
  }

  action step = any {
    leaseExpire,
    nondet r = REPLICAS.oneOf() any {
      acquire(r), startAndReset(r), workerDequeue(r), workerCommit(r),
      cancelLeaderCtx(r), tickerExit(r), workerExit(r), drainFinish(r),
      nondet adv = Set(true, false).oneOf()
      nondet cur = CURSORS.oneOf()
      tickCollectEnqueue(r, adv, cur),
    }
  }

  // --- Safety invariants ---
  val invDurableMonotonic =
    durable.epoch >= audit.prevDurable.epoch and durable.tm >= audit.prevDurable.tm and
    (durable == audit.prevDurable or durable.tm > audit.prevDurable.tm or durable.cursor != audit.prevDurable.cursor)
  val invNoStaleEpochCommit = not(audit.lastCommitFromStaleEpoch) and durable.epoch <= lease.epoch
  val invNoCommitAfterCtxCancel = audit.lastCommitCtxLive
  val invResetBarrierClean = not(audit.resetHadActiveWorker)
  val invNoStaleQueuedBatchEmitted = audit.lastEmittedEpoch == 0 or audit.lastEmittedBatchEpoch == audit.lastEmittedEpoch
  val invDistinctLiveEpochs = not(
    replicas.get(R1).phase.in(Set("Acquired", "Leading")) and
    replicas.get(R2).phase.in(Set("Acquired", "Leading")) and
    replicas.get(R1).epoch == replicas.get(R2).epoch)
  val invSingleFlightAndStandbyClean = REPLICAS.forall(r => {
    val rep = replicas.get(r)
    (not(rep.hasQueue or rep.inFlight) or rep.busy) and not(rep.hasQueue and rep.inFlight) and
    ((rep.phase != "Standby" and rep.phase != "Acquired") or (not(rep.workerActive) and not(rep.tickerActive) and not(rep.inFlight))) and
    (rep.phase != "Standby" or not(rep.degraded)) and
    (not(rep.hasFront) or (rep.frontier.tm <= durable.tm and rep.frontier.epoch <= durable.epoch))
  })
  val safetyInvariants =
    invDurableMonotonic and invNoStaleEpochCommit and invNoCommitAfterCtxCancel and
    invResetBarrierClean and invNoStaleQueuedBatchEmitted and invDistinctLiveEpochs and invSingleFlightAndStandbyClean

  // --- Deterministic scenario tests ---
  run splitBrainEpochFenceTest = init
    .then(acquire(R1)).then(startAndReset(R1))
    .then(tickCollectEnqueue(R1, true, "c1")).then(workerDequeue(R1)).then(workerCommit(R1))
    .then(tickCollectEnqueue(R1, true, "c1")).then(workerDequeue(R1))
    .then(leaseExpire).then(acquire(R2)).then(startAndReset(R2))
    .then(tickCollectEnqueue(R2, false, "c1")).then(workerDequeue(R2)).then(workerCommit(R2))
    .then(workerCommit(R1))
    .then(all { assert(durable == { tm: 1, cursor: "c1", epoch: 2 } and replicas.get(R1).degraded and
                       replicas.get(R1).frontier == durable and safetyInvariants), cancelLeaderCtx(R1) })
    .then(tickerExit(R1)).then(workerExit(R1)).then(drainFinish(R1))
    .then(all { assert(replicas.get(R1).phase == "Standby" and not(replicas.get(R1).degraded) and safetyInvariants), leaseExpire })

  run resetDrainBarrierAndReElectionTest = init
    .then(acquire(R1)).then(startAndReset(R1)).then(tickCollectEnqueue(R1, true, "c1"))
    .then(cancelLeaderCtx(R1)).then(tickerExit(R1)).then(workerExit(R1)).then(drainFinish(R1))
    .then(all { assert(replicas.get(R1).hasQueue and replicas.get(R1).busy and safetyInvariants), leaseExpire })
    .then(acquire(R2)).then(startAndReset(R2))
    .then(tickCollectEnqueue(R2, true, "c1")).then(workerDequeue(R2)).then(workerCommit(R2))
    .then(cancelLeaderCtx(R2)).then(tickerExit(R2)).then(workerExit(R2)).then(drainFinish(R2))
    .then(leaseExpire).then(acquire(R1)).then(startAndReset(R1))
    .then(all { assert(not(replicas.get(R1).hasQueue) and not(replicas.get(R1).busy) and
                       not(replicas.get(R1).hasFront) and safetyInvariants), tickCollectEnqueue(R1, true, "c1") })
    .then(workerDequeue(R1)).then(workerCommit(R1))
    .then(all { assert(durable == { tm: 2, cursor: "", epoch: 3 } and safetyInvariants), cancelLeaderCtx(R1) })

  run asyncAcquireCancelAndCursorStepTest = init
    .then(acquire(R1)).then(cancelLeaderCtx(R1)).then(startAndReset(R1)).then(drainFinish(R1))
    .then(all { assert(replicas.get(R1).phase == "Standby" and safetyInvariants), leaseExpire })
    .then(acquire(R2)).then(startAndReset(R2))
    .then(tickCollectEnqueue(R2, false, "c1")).then(workerDequeue(R2)).then(workerCommit(R2))
    .then(tickCollectEnqueue(R2, false, "c2")).then(workerDequeue(R2)).then(workerCommit(R2))
    .then(tickCollectEnqueue(R2, true, "c1")).then(workerDequeue(R2)).then(workerCommit(R2))
    .then(all { assert(durable == { tm: 1, cursor: "", epoch: 2 } and safetyInvariants), cancelLeaderCtx(R2) })
}
