# logs_export: knobs, download path and failure handling

Read before setting or adding a `logs_export` knob. Defaults live in `defaultLogsSettings()`
(`logs_settings.go`) and are rendered into the Helm example, so this file covers only what the
defaults do not tell you.

## Required, no default

Always set `signed_url_allow_hosts`. For a legacy source supply `workspace_id`. For
a tenant target omit it, even when it matches. Use the target's `scope.id` and `scope.name`.
Verify the analytics scope and the export detail's job and workspace before start,
each poll, cancellation, empty completion and a fresh download URL, including resumes.
Check any returned workspace slug. If present, `filters.workspace_slug` must be the
`scope.name` string or an array containing only that string once.
The verified object is authoritative. A conflicting workspace marker in a row rejects
its whole uncommitted chunk. The six-day lookback also covers persisted window bounds,
except those of a parked window, which has no job to resume.

In unversioned configuration, set `enabled: true` to build the loop. In
[Portkey v2](../../../../docs/portkey-configuration.md), a `logs_export` block enables
the loop unless you set `enabled: false`. The API key must be allowed to export logs.

Minimal block:

```yaml
loops.logs_export:
  enabled: true
  cadence: 60s
  settings:
    workspace_id: ws-...
    signed_url_allow_hosts: signed-url-host.example.com
    window: 1h
    settle: 10m
```

## Export columns and output fields

The bridge adds `metadata` to the export request in `all` and `named` modes, even with
a custom `requested_data` list. Manually listing `metadata` in the configuration fails
validation. The bridge applies its output allow-list to every row, including any fields
Portkey returns unsolicited. The raw object and `portkeyHeaders` never reach OTLP.
See [missing request metadata](../../../../docs/troubleshooting.md#missing-portkey-metadata)
if a successful export lacks a key.

## Field settings

- **`extra_record_fields`** (csv) appends content-free fields to the strip's RECORD allow-list and to
  `requested_data`. It is NOT empty by default: `cache_status` ships on.
- **`extra_indexed_fields`** (csv) routes a field into the INDEXED tier, is merged into
  `requested_data`, and is auto-allow-listed in the guard so a promotion cannot be silently dropped.
  A startup WARN flags the cardinality blast radius. GS1-gated to be queryable as `{label=...}`.
- **`metadata_mode`** defaults to `all` on every enabled export. `named` retrieves
  the full column and keeps only explicit record, trace and indexed keys. `off` omits
  the column from requests and ignores it if returned.
- **`metadata_record_fields`** retains bare names. Otherwise use `portkey_meta_` plus
  the normalised key. **`metadata_indexed_fields`** copies selected names into resource
  attributes. `IndexedKeys` feeds both the stream budget and the checkpoint fingerprint.
  The guard confines these promotions to the declaring loop and checks derived keys.
  **`metadata_exclude_fields`** wins over every log selection, including trace IDs.
- **`metadata_max_fields`**, **`metadata_max_value_bytes`** and **`metadata_max_total_bytes`**
  default to 64, 512 and 16384. Count each selected key once and the UTF-8 bytes of both
  name/value copies for a promotion. A chunk stops at the next row boundary at 1 MiB of
  selected metadata. The counters measure work before delivery. Reprocessing counts again.
  Keep `groups.settings.metadata_keys` independent. See the operator guide for the
  [selection order and upgrade contract](../../../../docs/portkey.md#request-metadata).
- **`metadata_trace_id_field`** / **`trace_id_field`** name the one key whose UUID populates
  `model.LogRecord.TraceID`, giving OTLP `trace_id` for logs-to-traces correlation (ledger #15). The
  first names a metadata sub-key and is auto-lifted into the record tier; the second names a
  top-level export field and is auto-unioned into the record allow-list and `requested_data`. **They
  are mutually exclusive** - both feed the single OTLP trace_id, and setting both is rejected
  fail-fast. Each takes a SINGLE key; a comma is rejected (use `metadata_record_fields` for several).

A non-UUID value leaves `TraceID` unset but still ships the attribute, and the record is counted via
`OnDataIncomplete(logs_export, IncompleteTraceIDUnparsed)` so a systematically broken upstream
format is alertable. Expect a non-trivial unparsed fraction where the native `trace_id` doubles as a
free-text caller label.

## Hard-denied everywhere

`isHardDeniedLogField` covers the shared floor, normalised aliases and Portkey content
keys. The guard checks the derived name again without the prefix. Treat automatic field
names and values as producer input. Do not use them in self-observation labels.

## Sizing

`page_size` is capped at Portkey's hard ceiling of 50000. `chunk_max_records` bounds memory per
`Collect` step, and `job_poll_timeout` must stay generous because a full 50k page takes on the order
of tens of minutes to generate server-side. Tune `chunk_max_records` and `window` together for
high-traffic windows: an over-size window parks in phase `blocked` rather than retrying.

Throughput is one lifecycle step per tick. A download step that emits records mid-page signals
catch-up (#374), so the loop downloads up to `governance.max_catchup_per_tick` chunks per `cadence`
(still bounded by the source rate limiter); create, start and poll run once per cadence. The ceiling is
about `chunk_max_records × max_catchup_per_tick / cadence` records while downloading, less the
lifecycle ticks. `cadence`, `chunk_max_records` and `max_catchup_per_tick` are the levers;
`window` and `max_pages_per_window` are not. `docs/portkey.md` has the arithmetic.

## Producer identity

`strip` stamps `RecordAttributes["source"] = "portkey"` at RECORD tier, so portkey and langsmith log
data are distinguishable in Loki with no stream-label budget cost. The langsmith runs strip mirrors
it with `"langsmith"`.

## GS1 is a ship prerequisite, not a code blocker

The indexed attrs (`ai_org`, `ai_model`, `response_status_code`) need stack-side Loki stream-label
promotion to be queryable as `{label=...}`. Until then they land as structured metadata.

## Download, strip and failure paths

- **Signed-URL SSRF (§7).** The download URL is a SERVER-controlled input. `validateSignedURLHost`
  exact-matches `settings.signed_url_allow_hosts` **and requires an `https` scheme** before any fetch.
  The dlClient egress guard uses the same host list but checks host and IP, NOT scheme - that is why
  both exist. A non-https signed URL is refused unless `http.allow_private` is set (the in-VPC
  carve-out), because otherwise the object and its embedded `X-Amz-Signature` credential transit
  cleartext.
- **Signed-URL secret redaction.** A transport error on the object download is a `*url.Error` whose
  string embeds the FULL URL, and the signed query is a live bearer credential. Every download
  transport and request-build error goes through `httpx.RedactURLError`, so the signature can never
  reach slog, stdout and Loki. The non-2xx path uses `httpx.ErrSnippet` (bounded body, no URL).
- **The chunker must not use `bufio.Scanner`.** `logs_download.go` uses a bounded `readLine` reader:
  the page file is never buffered whole, `page_offset_done` lines are skipped, and at most
  `chunk_max_records` are taken. `bufio.Scanner` aborts the WHOLE scan with `ErrTooLong` on one
  over-long line and cannot advance past it, which permanently stalled the window.
  `page_offset_done` counts LINES, and both a malformed line and an over-long line (>1 MiB) are
  skipped loudly yet still advance the offset, so the loop can never wedge re-reading the same bytes.
  An over-long line is drained and discarded, never parsed or stringified - it may be content-bearing.
- **HTTP Range resume.** The cursor carries a line-boundary `page_byte_offset` alongside
  `page_offset_done`, and `downloadChunk` sends `Range: bytes=<offset>-` so a `>chunk_max_records`
  page does not re-GET the whole object per chunk. A server or CDN that ignores Range is detected via
  the status and `Content-Range` and falls back to the line-skip, so correctness never depends on
  Range being honoured.
- **Failure honesty.** Failed, stopped and stuck jobs log at error level AND fire
  `Deps.OnDataIncomplete` (`IncompleteExportFailed`/`IncompleteExportStuck`); skipped lines and
  unparseable trace-id values use the same typed hook (`IncompleteLineOversize`,
  `IncompleteLineUnparseable`, `IncompleteTraceIDUnparsed`), so a systematic upstream format change
  that drops 100% of records is alertable rather than a warn line nobody sees. A download over the
  cap errors loudly rather than truncating silently. All of these land on
  `genai_otel_bridge_source_data_incomplete_total{loop="logs_export",reason=...}`.
- **An over-size window PARKS rather than retrying.** Exceeding `max_pages_per_window` moves the
  cursor to phase `blocked`: the draft export is created AT MOST ONCE, each later tick re-raises the
  loud error from cursor state without re-creating, and `window_oversize` fires once on entry.
  Portkey has no delete API and cancel is invalid on a draft, so re-creating every tick would spam
  orphaned drafts and burn rate tokens. The clock never clears it. With a saved position it clears once
  `window` is shorter than the parked span (the error gives that length; if it is no greater than
  `settle`, also reduce `settle` below the new `window` so validation passes), or once a raised
  `max_backfill` brings back older logs that the parked window had to skip.
- **A parked window can still lose logs to age.** Nothing is dropped while it is parked, but logs that
  pass `max_backfill` in that time are skipped on recovery, with one `backfill_skipped`. A first window
  has no saved position, so on recovery the logs before its new start are counted the same way.
