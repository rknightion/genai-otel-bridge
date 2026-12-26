# internal/source/langsmith

Eval-platform source (`sessions`, `runs`, `usage` loops), sharing one `httpx` client under LangSmith's
~10 req/10s tenant-wide budget. Paths are relative to `base_url` (`/api/v1`).

`api.go` is the only place that sends a request (`api.do`), pages `GET /sessions` (`listProjects`) or maps
a failed status (`statusError`). Each loop passes in its own narrow struct, limits and error wording.

## Snapshot loops (`sessions`, `usage`)

- **Rolling snapshot, not time-bucketed:** samples stamp `now.Truncate(1m)`. Backend rejects changed
  values at an existing timestamp (`duplicate_timestamp`), so `Collect` checks committed `since.Time`
  and skips vendor calls in an already-committed minute (advancing liveness `Watermark.Time = now`
  only). No settle, revision hook, or backfill applies.
- **Content/cardinality:** `feedback_stats` mixes numeric scores with id keys (`portkey_trace_id`,
  `request_id`, etc.) — emit only when `avg != null` and keep decode structs narrow (omit `values`,
  `extra`, `description`). `session_label_value` defaults to `id`; `session_filter` uses LangSmith's
  filter grammar (`eq(name, "my-project")`).
- **API quirks:** latency/first-token are SECONDS; `cost` can be number (0.13.5) or string (0.16.5);
  nullable stats distinguish `nil` (skip) from `0`; pagination stops on short page, `max_sessions` or
  no-progress page (offset-ignoring server guard); `data_source_type` is omitted (inert on 0.13.5).
- Config knobs live in `settings.go`/`runs_settings.go` + `ExampleSource()` (`just gen`).

## `runs` loop

Synchronous paginated `POST /runs/query` using `Watermark.Cursor` (`Window == 0`; `Cursor != ""` +
`len(Logs) > 0` drives catch-up #374; at-least-once delivery).

- **Scope required (`runs/query` 400s unscoped):** `settings.session_ids` wins, else bounded
  `GET /sessions` + `session_filter` cached for `session_refresh`. LangSmith "session" = project UUID.
- **`select` enum:** `validLangsmithSelectEnum` (captured from server 422) validates opt-ins at load;
  `execution_order` is absent.
- **Content strip:** `runs_strip.go` default-denies (`Body` empty, nested objects/arrays skipped, null
  dropped, scalar arrays as csv, `error` dropped by default, `source="langsmith"` in `RecordAttributes`).
  Both opt-in lists reject `hardDeniedRunsFields` at startup: the shared `source.AbsoluteNeverDenyKeys()`
  floor plus `share_token`, `inputs_s3_urls`, `outputs_s3_urls` and the `*_or_signed_url` select fields.
  End-to-end gates live in `internal/app` (`*_content_gate_test.go`).
- Naive `start_time` parsed as UTC; `cost` emitted as raw string; `max_pages_per_window` /
  `max_backfill` skips advance past via `OnDataIncomplete`.
- Read `reference/runs-fields.md` before changing projection/opt-in fields.

## `usage` loop

- `{prefix}_usage_traces` (root `run_count`) and `{prefix}_usage_spans` (1 `runs/stats` call/project
  when `emit_span_counts` is on), labelled with `retention_tier` (`longlived|shortlived|unknown`).
- `spanFanoutBreaker` (5 consecutive failures or 429 mid-fan-out) keeps trace counts + partial spans
  and fires `span_stats_unavailable`. Align `cadence` = `stats_window` so `sum_over_time` tiles cleanly.
