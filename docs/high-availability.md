---
title: High Availability
description: Leader election, single-emit safety, checkpoint fencing, and failover behaviour in genai-otel-bridge.
kind: explanation
reader: operator
---

# High Availability

genai-otel-bridge is designed to run as a **highly available, leader-elected** service. Multiple
replicas can be deployed, but only the elected leader runs the collection and emission scheduler
at any time. Standby replicas wait and are ready to take over within one lease duration.

The default Helm chart deploys two replicas (one active, one standby). Raise to three for a
second standby — a `PodDisruptionBudget` serialises node drains at three replicas.

---

## Leader election

Leader election uses a **Kubernetes Lease** (`coordination.k8s.io/leases`). The leader holds
the Lease and renews it on a configurable interval; standby replicas watch and attempt to
acquire it when it expires.

The Lease **reduces overlap but is not the write fence** on its own. Single-emit safety comes
from three cooperating mechanisms:

1. **`leaderCtx` cancellation** — when a replica loses the Lease, its leader context is
   cancelled, aborting in-flight collect and emit work.
2. **Monotonic checkpoint fence** — the `CheckMonotonic` function rejects any watermark write
   where `incoming.Epoch < stored.Epoch`, where `incoming.Time < stored.Time`, or where the time
   is unchanged and the cursor is too (an unchanged time with a new cursor is how the log loops
   save progress inside a window). A demoted leader cannot move the frontier backward or
   double-advance it.
3. **Lease epoch** — the Lease's `LeaseTransitions` count plus one is threaded into the leader
   context as an epoch integer, so the first leader on a fresh Lease runs at epoch 1, the same
   epoch a single-replica (`coordinator: none`) deployment writes. Enabling HA over that
   deployment's checkpoint therefore does not fence the first leader. Every checkpoint write
   carries the epoch; a stale-epoch write is rejected by `CheckMonotonic`. The epoch is read
   from the Lease once at election: if that read fails, the leader keeps retrying and does not
   start its loops until the read succeeds or it loses the Lease, so it never runs at a guessed
   epoch. Before accepting `LeaseTransitions`, the read verifies `HolderIdentity` still matches
   this replica; if another replica has already taken the Lease, the stale leader aborts without
   adopting the successor's epoch or starting its loops.

```text
new leader elected (epoch N+1)
    │
    ▼
leaderCtx carries epoch N+1
    │
    ▼
Collect → Emit → CheckMonotonic (epoch N+1 > stored epoch N → accepted)
                                (epoch N+1 == stored epoch N+1, time advances → accepted)
                                (old leader writes epoch N → rejected)
```

### Async-elected barrier

client-go runs `OnStartedLeading` in a goroutine that `Run()` does not join. To prevent a
re-election race, `elected.Store(true)` is set inside the callback and `leadDone` is closed
when the callback exits. After `Run()` returns, the coordinator waits on `leadDone` before
allowing re-election — ensuring the old leader's drain completes before a new leader starts.

### SIGTERM behaviour

On SIGTERM, the leader **does not release the Lease** — it lets the Lease expire, so a standby
can't acquire it mid-drain. This does **not** mean the leader keeps working during the grace
window: `leaderCtx` is cancelled immediately, in-flight collect/emit is aborted, any queued
batches are dropped, and the checkpoint commit path refuses any write after cancellation. Nothing
new is persisted after SIGTERM — the grace window only bounds how long the process has before
SIGKILL, not a drain-to-completion period. The Helm chart sets `terminationGracePeriod: 300s`
to comfortably exceed the emit-retry budget before the container is killed.

**Leadership lost while running is different from a SIGTERM shutdown.** If a coordinator loses
leadership (for example a renewal lapse) while the process's root context is still alive, the
process does not exit. Both the lease-based coordinator and the DynamoDB coordinator (ECS) stop
the loops and campaign again in process; the lease-based one logs
`leadership lost (renewal lapse); loops stopped` at warning level. The process exits only on
SIGTERM or when a coordinator cannot be constructed.

---

## Checkpointing

The checkpointer stores each loop's watermark durably so the leader (or a new leader after
failover) knows where to resume collection.

### Backends

**ConfigMap backend (default, Kubernetes)** — a single Kubernetes ConfigMap holds all
watermarks as JSON values, one key per loop. Writes use optimistic concurrency
(resource-version checks); on a conflict (409) the backend re-reads and retries up to five
times. If a concurrent writer's newer watermark trips `CheckMonotonic`, the write is
rejected (never overwritten with a stale value). Data keys are sanitized and hash-suffixed
for stability.

```yaml
ha:
  coordinator: lease
  checkpoint: configmap
  checkpoint_batch_interval: 750ms
```

The first pending save starts a timer. Other keys from the same leader can join the
write until the timer expires. Each caller waits for Kubernetes to confirm its save.
The writer reads the latest ConfigMap and checks the epoch, watermark and size limit
for each key on every attempt. A stale key can fail while other keys advance. A failed
API write fails every pending change in that request.

On election, the leader can share a ConfigMap read across distinct keys for up to one
second. A repeat read of a key, a write attempt or a new leadership term invalidates
the snapshot. The ConfigMap still has a 900 KiB checkpoint budget.

The wait applies to individual saves too, including each historical analytics bucket
and export cursor step. Shorten the interval if catch-up takes too long. Use `0s` to
restore immediate writes and independent reads. This can increase Kubernetes traffic.
Longer intervals leave more delivered work awaiting a checkpoint. A crash can replay
that work even if the destination already accepted it.

**File backend (dev/test only)** — a local YAML file. Uses atomic temp-then-rename writes.
**Not suitable for production HA** — it is per-pod and not shared across replicas. Config
validation rejects `file` + `coordinator: lease` in combination.

```yaml
ha:
  coordinator: none
  checkpoint: file
```

**DynamoDB backend (AWS ECS deployment target)** — a single DynamoDB item per checkpoint key.
`Save` mirrors the ConfigMap RMW: `GetItem` → `CheckMonotonic` → a conditional `PutItem` gated on
a `version` attribute, retried up to five times on a condition failure. The same table also backs
the leader lock (`ha.dynamodb.table`, CAS acquire + a monotonic `fence` epoch — the DynamoDB
analogue of `LeaseTransitions`). Requires `coordinator: dynamodb` (they share the table).
The leader steps down once `renew_deadline` has passed since the start of its last successful
acquire or renew request, so a slow renew cannot keep it leading past the lock expiry that
request wrote.

```yaml
ha:
  coordinator: dynamodb
  checkpoint: dynamodb
  dynamodb:
    table: genai-otel-bridge-ha
    region: eu-west-1
```

See the [Configuration reference](./config-reference.md#ha) for every `ha.dynamodb.*` key and the
[ECS Terraform module](https://github.com/rknightion/genai-otel-bridge/blob/main/deploy/ecs/terraform/README.md)
for a full deployment example. Failover timing on this backend depends on inter-node clock
synchronisation (NTP) — see `ARCHITECTURE.md` decision ledger #17.

### Checkpoint key

Each loop has a unique `CheckpointKey` that includes:

- `SourceInstance` — the `source_instance:` field from the source config (e.g. `portkey-prod-eu`)
- `Loop` — the loop name (e.g. `analytics`, `runs`)
- `OutputFingerprint` — a hash of the emitted series set and naming config

The fingerprint means that adding a new graph or changing the `metric_prefix` creates a new
checkpoint key, so the new series bootstraps its own history instead of inheriting the
existing loop's already-current watermark.

---

## Failover behaviour

When the leader fails or loses the Lease:

1. `leaderCtx` is cancelled, aborting in-flight collect and emit.
2. The watermark is **not advanced** for any work that was not checkpointed.
3. A standby acquires the Lease (within one `LeaseDuration`).
4. The new leader loads the last saved watermark for each loop and resumes collection from
   that point.

**For metrics (analytics/groups):** collection is gap-free within the source retention and
the Mimir accept window. The new leader re-derives the same settled buckets from the source
API, producing byte-identical OTLP output. Mimir accepts re-emission of the same
`(series, timestamp, value)` tuple as a no-op.

**For logs (logs_export, runs):** delivery is **at-least-once**. An in-flight page that was
emitted but not checkpointed may be re-emitted by the new leader. For Portkey, a saved chunk
cursor resumes with a fresh signed URL. A tenant export must first pass a fresh job
identity check. The bridge can replay an uncommitted chunk with the current selection
policy, so its attributes may differ across attempts. Changing the indexed schema or
the target scope starts a separate checkpoint. Use [Portkey groups](./portkey.md#groups-loop)
for request and cost totals.

---

## RBAC

The Helm chart creates a **namespace-scoped Role** (not ClusterRole) with:

- `coordination.k8s.io/leases`: `get`, `create`, `update` on `genai-otel-bridge-leader`
- `configmaps`: `get`, `create`, `update` on `genai-otel-bridge-checkpoints`

The pod cannot read or modify its mounted [config revision](./installation.md#config-revisions)
ConfigMap. `delete` is not granted to the running pod; it is granted only to the post-delete
cleanup hook's ephemeral ServiceAccount.

---

## Noop mode (single replica / dev)

Set `coordinator: none` for a single-replica or dev deployment. The no-op coordinator always
leads and never contacts the Kubernetes API. It leads with epoch 1, or with the epoch already
stored in the checkpoint when that is higher (an HA deployment downgraded to `none`). Pair with `checkpoint: file`
for fully local operation.

---

## Monitoring HA health

The self-obs dashboard and the `GenaiOtelBridgeNoStandby` and `GenaiOtelBridgeLeaderAbsent`
alerts provide HA visibility:

- `genai_otel_bridge_leader_ratio` — recorded by every replica from startup, 1 on the leader and 0 on a standby
  (the per-loop gauges exist only on a replica that has led)
- `io_m7kni_exporter_collector_last_success_timestamp_seconds` absent for 15m, or no replica reporting leadership → `GenaiOtelBridgeLeaderAbsent` fires
- Replicas reporting the leader gauge below 2 → `GenaiOtelBridgeNoStandby` fires (warning)

See [Alerts & Runbooks](./alerts.md) for runbooks and [Dashboards](./dashboards.md) for the
self-obs dashboard.

---

## Tenant shape

From the version that enables the tenant shape, one install still has one leader and one hot standby
(`ha.coordinator: lease`, `ha.checkpoint: configmap`); every tenant's pipelines run on the leader.
The ECS and DynamoDB deployment does not support the tenant shape.

- **Checkpoint key.** The source instance is `mt.<tenant>.<target>`; the loop name and fingerprint are
  as above. The destination and the scope are not in the key, so changing either keeps the
  watermark.
- **Remembered scope match.** Each pipeline has one more key, `<source instance>/scope-match/v1`,
  written through the same store and fenced by leader number. It lets a new leader resume a matched
  pipeline without waiting for traffic.
- **Failover.** A leader change discards every pipeline's in-memory scope result and every pipeline
  resumes from its checkpoints. A handover takes about 20 to 30 seconds.
- **Evidence.** The leader logs the plan hash and row count when it becomes leader.

See [Multi-tenancy](./multi-tenancy.md) for rollouts, renames and orphaned keys.

---

## See also

- [Installation](./installation.md) — Helm chart HA options
- [Configuration](./configuration.md) — `ha:` config block
- [Alerts & Runbooks](./alerts.md) — leader-absent and no-standby runbooks
- [Troubleshooting](./troubleshooting.md) — common HA failure modes
