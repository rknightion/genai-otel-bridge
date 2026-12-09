# internal/coordinate

Single-active-replica leader election (`lease/` k8s, `dynamodb/` ECS, `Noop` single-replica/dev).
Lease epoch rides in `leaderCtx` (`WithEpoch` / `EpochFromContext`); `Noop` stamps `max(1, Epoch)`.
`RequireIdentity` must be fatal when non-nil (empty identity crash-loops client-go or collides
self-telemetry).

## `coordinator=none` over surviving checkpoint

Switching from `lease`/`dynamodb` (epoch >= 2) to `none` permanently fences writes (`ErrStaleWrite` ->
`checkpoint_fenced` + 10m degraded backoff). `app.BuildFromPlan` auto-heals `Noop` via
`NoopWithEpoch(maxStored)` instead of stamping a sentinel max epoch (which would break `none` -> `lease`).

## Backends

- **`lease/`:** `OnStartedLeading` drain barrier (`leadDone` / `barrier_test.go`) prevents re-election
  racing old leader drain. `ReleaseOnCancel = false` lets the lease expire on SIGTERM while
  `leaderCtx` cancels immediately (grace only bounds SIGKILL). `epoch()` verifies
  `HolderIdentity == c.identity` before accepting `LeaseTransitions + 1` (#663; returns 0 and aborts
  the term without starting loops if another replica holds the lease) so fresh leases start at epoch 1
  (#375); failed `Get` retries until read/cancel (#376; note renew fast-path updates without Get).
  Re-campaigns in-process on renewal lapse. Needs `coordination.k8s.io/leases` create/get/update on
  the named lease.
- **`dynamodb/`:** CAS lock item with monotonic `fence` and **no DynamoDB TTL** (TTL deletion would
  reset `fence` below surviving checkpoints). `renew_deadline` is measured from request START (#377).
  Failover compares wall clocks (`expiresAtMs`) so it requires NTP-synced hosts. Needs
  `dynamodb:UpdateItem`/`GetItem`.
