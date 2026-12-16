# internal/source/portkey

LLM-gateway source (`analytics`, `groups`, `logs_export` loops), sharing one `httpx` client.
Declare content-free label/indexed keys in `labels.go` `AllowedLabelKeys()`.

## `analytics` (time-bucketed)

- Pin 1m granularity and clamp window <= 55m (H5: >59m flips Portkey to 10m buckets; revision fetch
  shares this clamp). `startSemantics = true` (bucket-START converted to bucket-END); `until <= start`
  returns an empty batch with unchanged watermark (not a stall). Non-granularity gaps raise
  `ErrGranularityUnexpected`.
- Only `latency` emits `{quantile}`; **never bare-sum `tokens` across `token_type`** (`total` is
  included alongside `input`/`output`).
- Single graph 404 probes/skips; all-graph 404 errors loudly (CP-R3). `is_quota_exceeded=true`
  discards the whole batch (`ErrQuotaExceeded`). Unknown graph fails at `New`; 1 MiB body cap.
- `revision.go` detects post-settle changes (`OnBucketRevised`) via widened read without re-emitting.

## `api_key_use_cases`

- `analytics` / `groups`: ONE loop instance with N internal passes (`Key()` unchanged; fanning out
  fails `ValidateOwnership`). Per-slug `revisionHistory`.
- `logs_export`: fans out one loop per use case (safe via empty `SeriesNames()`; slug in `Key()` and
  `RecordAttributes["api_key_use_case"]`).

## `groups` (window-total snapshot)

- `Window == 0`; `settle >= window_span` rejected at `New`. Stamps `(now-settle).Truncate(1m)` and
  skips vendor calls in an already-committed `since.Time` minute.
- Per-endpoint 404 fires `OnCapability(CapabilityTransient404)` without blocking others; other
  failures fire `OnDataIncomplete(endpoint_unavailable)`; 429 stops the poll; `page_size > 1000`
  rejected. Pages are all-or-nothing (no early break on "no new dimension value").
- `cost` is USD cents (/ 100 -> `_cost_usd_by_*`). `metadata_keys` defaults empty (PII/cardinality);
  `users` dimension omitted.

## Scope & `expected_workspace` (`scope.go`)

- Workspace keys ignore workspace params on analytics/groups. Legacy `settings.expected_workspace`
  (read from `analytics` settings; set identically on `groups`) asserts `GET /analytics/groups/workspace`.
- With `SourceConfig.Scope`, `analytics` keeps `fmt.Sprintf` URL ordering (`TestLegacyRequestURLsUnchanged`)
  and appends `workspace_slug`; `New` returns `*scopedSource` (`source.ScopeAsserter`). `AssertScope`
  fails closed (`ScopeMatched` requires exactly one matching workspace; `ScopeMismatch` on any empty/null/other
  row; `ScopeUnverifiable` on empty; never logs foreign workspace names). Refuses `expected_workspace`
  or lookback > 6d (`scopeMaxLookback`).

## `logs_export`

- **Opt-in (#585):** keep disabled by default (`ExampleSource`, `values-eks.yaml`, `docs/portkey.md`).
- Stateful cursor in `Watermark.Cursor` (`Window == 0`, at-least-once S3 re-download, per-step
  self-APM spans). Set `useCase` on `fieldPolicy` AFTER `with*` builders (builders return fresh structs).
- Request the `metadata` column for `all` (default) and `named` because exports can omit it.
  In `off`, omit it and ignore unsolicited metadata. Reject manual `metadata` in `requested_data`.
  Never emit the raw object. Keep `Body` empty, record discovery, explicit index promotion and upstream
  grouping independent. Keep `TestLogsExportContentLeakConformanceGate` green.
- Require the analytics gate and a verified export job for tenant logs. Test missing identity,
  conflicting rows, stale cursors and range resumes. `TestCrossTenantLogExports` decodes
  operational and discovered fields at separate OTLP destinations.
- Read `reference/logs-export.md` before changing `logs_export` knobs or strip/download paths.
