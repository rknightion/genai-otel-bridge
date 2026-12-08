# internal/emit

`Emitter` seam and reject/retry taxonomy; `otlp/` hand-encodes OTLP/HTTP via `protowire` (no
`collector/*` import, `depguard`-enforced).

## Reject & retry taxonomy

- `RejectError.AdvancesPast()` is true for `DuplicateTimestamp`, `TooOld`, `PayloadTooLarge` (advance
  watermark with counted gap) and false for `BadEncoding`, `Unknown` (halt, degrade, back off).
- `RetryableError`: 429/502/503/504 retry inline; other 5xx (500/501) re-pull next cadence. 429
  honours `Retry-After` and returns immediately if it exceeds remaining budget.
- Any 2xx succeeds (Grafana Cloud returns 200 on `/v1/metrics`, 204 on `/v1/logs`).

## Determinism & traps

- `Encode` sorts by name, unit (keeps differing units contiguous), length-prefixed label key (prevents
  delimiter collisions) and timestamp. Rejects `Delta` temporality (GC gateway is cumulative-only).
- Recursive midpoint split runs proactively over `MaxBytes` and reactively on 413 (single-sample 413
  becomes `ReasonPayloadTooLarge`).
- `redactSecrets` strips token, `instance_id` and Basic auth from error bodies before logging.
- 200 `partial_success` fires `Config.OnPartialReject` (wired by `internal/app` to
  `emit_partial_success_rejected_total` + rate-limited warn).
- `CoalesceDPM` (`coalesce.go`): stateless per-(series, minute) last-write-wins before `splitByBucket`;
  preserves survivor timestamps (never re-aligns to minute boundaries).
