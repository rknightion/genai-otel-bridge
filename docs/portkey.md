---
title: Portkey
description: How genai-otel-bridge collects and emits telemetry from the Portkey LLM gateway.
kind: reference
reader: operator
---

# Portkey

genai-otel-bridge collects operational telemetry from [Portkey](https://portkey.ai) via three
independent loops: **`analytics`** (bucketed workspace-aggregate metrics), **`groups`** (per-dimension
snapshot metrics), and **`logs_export`** (per-request operational log records). Each loop is
independently enabled. In [Portkey configuration v2](portkey-configuration.md) a present
collection block defaults to enabled. Omit the block or set `enabled: false` to stop it.
The examples below use the unversioned format, where `loops.<name>` requires explicit
`enabled: true`. The default Helm configuration collects analytics alone.

!!! info "Content checks"
    The bridge never requests prompt text, completion text or message bodies.
    The groups loop uses a **saved-prompt ID** for the `prompt` label. Keep free text
    out of producer metadata. See [Content Governance](./governance.md).

---

## Analytics loop

The analytics loop polls Portkey's graph API and emits workspace-aggregate gauges for each
configured graph. Metrics are **per-bucket gauges** — each data point represents the total for
one 1-minute bucket.

### Emitted metrics

With the default `metric_prefix: portkey_api`, the analytics loop emits:

| Metric | Unit | Description |
|--------|------|-------------|
| `portkey_api_requests` | — | Request count per 1-minute bucket |
| `portkey_api_cost_usd` | USD | Request cost per bucket |
| `portkey_api_tokens` | — | Token units per bucket (split by `token_type`: total/input/output) |
| `portkey_api_latency_seconds` | s | Latency per bucket (per `quantile`: avg/p50/p90/p99) |
| `portkey_api_errors` | — | Error count per bucket |
| `portkey_api_users` | — | Distinct user count per bucket |

Which metrics are collected is controlled by the `graphs` setting. The default set is five —
`requests`, `cost`, `tokens`, `latency`, `errors`; `users` is opt-in (add it explicitly).

!!! warning "Use `sum_over_time`, not `rate` or `increase`"
    These are gauges, not counters. To aggregate over a time range use
    `sum_over_time(portkey_api_requests[5m])`. Using `rate()` or `increase()` on gauges
    produces meaningless or negative values. The bundled recording rules encode the correct
    patterns — see [Dashboards](./dashboards.md).

### Label dimensions

The `quantile` label on latency metrics and the `token_type` label on token metrics are
**only visible if they are allow-listed** in the governance config. The composition root
allow-lists them by default. See [Content Governance](./governance.md) for the
default-deny label model.

Use-case segmentation is available via `api_key_use_cases`: when configured, each pass
stamps an `api_key_use_case` label on its metrics so different uses of the gateway are
distinguishable.

### Bucket settle and watermark

The analytics loop is time-bucketed. A bucket is only emitted once
`bucket_end ≤ now − bucket_settle` to avoid emitting incomplete (still-updating) buckets.
The `bucket_settle` setting (default 10 minutes — live-measured; 3 minutes was found insufficient)
should be tuned to the measured late-arrival
lag for your workspace. The loop detects post-settle revisions and records
`genai_otel_bridge_bucket_revised_after_settle_total` so you can tune `bucket_settle` to
the p95 of observed revision ages rather than guessing.

### Example analytics config

```yaml
sources:
  - type: portkey
    enabled: true
    base_url: https://api.portkey.ai/v1
    source_instance: portkey-${ENV}
    auth: { header: x-portkey-api-key, value: ${PORTKEY_API_KEY} }
    loops:
      analytics:
        enabled: true
        cadence: 60s
        window: 55m
        bucket_settle: 10m
        bootstrap_lookback: 50m
        max_backfill: 90m
        metric_prefix: portkey_api
        graphs:            # default: requests, cost, tokens, latency, errors
          - requests
          - cost
          - tokens
          - latency
          - errors
          - users          # opt-in: distinct-user count (not in the default set)
```

---

## Groups loop

The groups loop polls Portkey's dimension-aggregate endpoints and emits per-dimension snapshot
gauges. Unlike the analytics loop it is **not time-bucketed** — each poll takes a trailing-window
snapshot of totals. Timestamps are truncated to the minute so two polls in the same wall-clock
minute share a timestamp (1 data point per series per minute regardless of cadence).

### Emitted metrics

The groups loop emits metrics whose names follow the pattern `{metric_prefix}_{metric}_by_{dimension}`:

| Metric | Dimension labels | Gated by |
|--------|-----------------|----------|
| `portkey_api_requests_by_model` | `ai_model` | groups enabled |
| `portkey_api_cost_usd_by_model` | `ai_model` | `settings.emit_cost: true` (default) |
| `portkey_api_requests_by_metadata` | `metadata_key`, `metadata_value` | `settings.metadata_keys` configured |
| `portkey_api_cost_usd_by_metadata` | `metadata_key`, `metadata_value` | `settings.metadata_keys` configured + `settings.emit_cost: true` (default) |
| `portkey_api_requests_by_prompt` | `prompt` | `settings.emit_prompts: true` (default) |

The `prompt` label value is a **saved-prompt ID** (an opaque slug like `pp-my-prompt-abc123`),
not prompt text. It is content-free.

!!! note
    Metadata dimension values become label values. The per-series cardinality budget in
    `governance.per_metric_cardinality_budget` is the primary guard. Leave `metadata_keys`
    empty (the default) unless you have low-cardinality metadata keys to segment on.

Before upgrading, check `metadata_keys` for duplicate, wildcard or hard-denied names.
Remove them or use distinct, exact permitted names. The groups loop rejects the
configuration otherwise. Unknown `metadata_*` settings are also rejected by the
groups and logs export loops; correct or remove them before upgrading.

### Workspace scope guardrail

Set `settings.expected_workspace` to your workspace slug to prevent a too-broad API key
from silently emitting cross-workspace aggregates. When set, the loop asserts on its first
collection that the API key is scoped to exactly that workspace; a mismatch causes the loop
to refuse to emit until corrected.

### Example groups config

```yaml
loops:
  groups:
    enabled: true
    cadence: 60s
    settings:
      window_span: 1h
      settle: 10m
      emit_cost: true
      emit_prompts: true
      metadata_keys: ""
      expected_workspace: ""
```

---

## Logs export loop

The bridge creates an export job and streams the JSONL file into OTLP logs. Enable
`loops.logs_export.enabled` only with an export-capable key and the permitted download host.
Existing installations that only poll analytics or groups continue to do so.

!!! warning "Upgrade changes which fields leave the workspace"
    Review each tenant's enabled exports before upgrading. By default, the bridge
    requests the full metadata column and sends eligible scalar fields to your log
    destination, even when `metadata_record_fields` already lists some names.
    Set `settings.metadata_mode: "named"` to limit what the bridge sends. Set it to
    `"off"` to omit the column from new export requests. Remove wildcard selectors,
    duplicate names and output name collisions before validating the configuration.
    Keep arbitrary text, personal data and credentials out of producer metadata.

### What each log record contains

The bridge leaves the log body empty. It adds `source="portkey"`, the configured use case
when present, and operational fields such as request ID, latency, tokens and cost. It sets
`ai_org`, `ai_model` and `response_status_code` as resource attributes. Your stack decides
which resource attributes become indexed stream labels.

### Request metadata

In `all` and `named` modes, the bridge asks Portkey for the full `metadata` column
even when you supply a custom `requested_data` list. Leave `metadata` out of that
list. The bridge manages the column and rejects a manual entry.

The bridge selects fields from each row locally. `all` discovers eligible first-level
scalars. `named` keeps only the keys you select for records, indexing or trace
correlation. Both modes apply exclusions and size limits. Neither sends the raw
object or headers to your destination. With `"off"`, the bridge omits the column
from its request and ignores any metadata Portkey includes anyway.

If you see grouped metrics but no matching log fields, check the
[export and tenant settings](./troubleshooting.md#missing-portkey-metadata).
Group queries use a separate API and cannot supply values for an individual log.

| Goal | Where to configure it | Result for `team=payments` |
|---|---|---|
| Search logs | Enabled `logs_export`, no extra settings | `portkey_meta_team` on the record |
| Index a stable dimension | `logs_export.settings.metadata_indexed_fields: "team"` plus [stack promotion](#grafana-staff-prerequisites) | Also adds `portkey_meta_team` to the resource |
| Track request or cost totals | `groups.settings.metadata_keys: "team"` on an enabled groups loop | Portkey group snapshots labelled `metadata_key="team"` and `metadata_value="payments"` |

For example, search for a new `feature` after the next successful export reaches Loki.
Substitute a stream selector from your stack.

```logql
{service_name="genai-otel-bridge"} | source="portkey" | portkey_meta_feature="search"
```

After promoting `team` on the bridge and configuring the destination to index the
`portkey_meta_team` resource attribute, you can narrow the stream selector.

```logql
{service_name="genai-otel-bridge", portkey_meta_team="payments"} | portkey_meta_feature="search"
```

Use [LogQL filters on structured metadata](https://grafana.com/docs/loki/latest/get-started/labels/structured-metadata/)
for exploration. A unique request ID costs bytes per record. Promoting it can create a
stream per request. Grouping by it can create a series per value and extra upstream queries.
Log downloads can repeat, so use the [groups loop](#groups-loop) for request and cost
gauges. Disabling or excluding a field in log settings leaves group queries unchanged.

#### Selection and limits

All settings below are strings under `loops.logs_export.settings`. Lists take exact,
case-sensitive names separated by commas. An empty string clears an inherited list.

| Setting | Default | Behaviour |
|---|---|---|
| `metadata_mode` | `all` | `named` keeps only declared record, index and metadata trace keys. `off` skips the object. |
| `metadata_exclude_fields` | empty | Suppresses names and their normalised aliases, including trace and index copies. |
| `metadata_record_fields` | empty | Keeps existing names as bare attributes, such as `correlation_id`. |
| `metadata_indexed_fields` | empty | Copies selected fields to prefixed resource attributes. The stream-label budget includes them. |
| `metadata_trace_id_field` | empty | Selects one bare field for UUID trace correlation. |
| `metadata_max_fields` | `64` | 1 to 96 distinct selected keys per row. |
| `metadata_max_value_bytes` | `512` | 1 to 2048 UTF-8 bytes per value. Longer values are omitted in full. |
| `metadata_max_total_bytes` | `16384` | 1 to 49152 UTF-8 bytes for added names and values, including both copies of a promoted field. |

Strings, numbers and booleans qualify. Objects, arrays and nulls do not. The bridge
reserves `portkey_meta_` and replaces characters outside `A-Z`, `a-z`, `0-9` and `_`
with underscores. A declared name takes precedence over an alias. Ambiguous discovered
names such as `build.id` and `build-id` are both omitted. The bridge processes explicitly
selected keys first, then other keys, sorting each set by the original name. A skipped
field leaves room for smaller fields. Ordinary log fields survive selection limits.

The [content rules](./governance.md) still apply. Automatic selection skips `owner`,
`ritm_number`, `data_classification`, `_user` and free-text fields such as `name` and
`error`. The bridge cannot tell whether an otherwise valid string contains private text.
Review producer fields and use named mode when the allowed set is small.

[Grafana Cloud's OTLP limits](https://grafana.com/docs/grafana-cloud/send-data/otlp/otlp-format-considerations/)
apply to the whole event. Allow space for the other attributes within 128 structured
attributes and 64 KB per log, and for identity within the 15 indexed labels per stream.
Confirm your effective stack limits before raising any budget. The bridge limits only
the added metadata and cannot guarantee acceptance of an already large record.

### Trace correlation

Set `settings.metadata_trace_id_field` (or `settings.trace_id_field`) to the field name
that carries a UUID trace ID in your export. When set, the UUID is promoted to the OTLP
`trace_id` field, enabling logs-to-traces correlation. The two settings are mutually
exclusive.

### Required settings

Set `signed_url_allow_hosts` to the permitted export host. In a single-source configuration
set `workspace_id`. In the [tenant shape](./multi-tenancy.md) omit that setting entirely.
Each target supplies its own `scope.id`.

### Memory and payload size

`chunk_max_records` (default `5000`, a positive integer) sets how many records one `Collect` emits
at a time. A chunk also ends after the row that takes selected metadata to 1 MiB.
A wide page can therefore take more ticks. Allow for decoding, encoding, the final row
and concurrent pipelines when sizing memory. Lower the row limit if the emitter reports
`payload_too_large` (see [Alerts](./alerts.md)).

### Other settings

This page describes the settings that need explanation, not every key. The complete set for each
loop, with defaults and a one-line description each, is the generated example block in
[`deploy/helm/values.yaml`](https://github.com/rknightion/genai-otel-bridge/blob/main/deploy/helm/values.yaml).

### Example logs export config

```yaml
loops:
  logs_export:
    enabled: false   # opt in: set true; needs workspace_id, signed_url_allow_hosts and a key allowed to export logs
    cadence: 60s
    settings:
      workspace_id: example-workspace-id  # Replace before enabling. References resolve even in disabled blocks.
      signed_url_allow_hosts: "your-export-host.example.com"
      window: 1h
      settle: 10m
      max_backfill: 24h
      page_size: 50000
      max_pages_per_window: 50
```

### Throughput ceiling

The [shared download limit](portkey-configuration.md#limit-work-across-tenants)
controls how many log chunks can be processed concurrently across targets. Waiting for a
slot or a [ConfigMap save](high-availability.md#backends) can reduce the per-loop
throughput below the estimate here.

The logs export loop performs one lifecycle step per tick. Each export page costs a create step, a
start step, at least one poll step while Portkey generates the file (often 10 to 20 minutes), and
then one download step per chunk (up to 5,000 records by default). Only a download step
that emits records and leaves the page unfinished asks for the 2-second catch-up interval, so the
loop downloads up to `governance.max_catchup_per_tick` chunks per `cadence`; the lifecycle steps
still run once per cadence. The ceiling is therefore about
`chunk_max_records × max_catchup_per_tick / cadence` records while downloading, less the lifecycle
ticks: with the defaults and a 60s cadence a full 50,000-record page takes at least 13 ticks, about
100,000 to 230,000 records an hour per use-case instance. Above that the loop falls further behind
every window, `window_lag_seconds` rises, and once the lag passes `max_backfill` the oldest span is
skipped with a counted gap.

The levers are `governance.max_catchup_per_tick` (chunks per cadence; the source's `rate_limit`
still bounds the request rate), `chunk_max_records` (records per download step, at the cost of memory
per step) and a shorter `cadence`. Shrinking `window` or raising `max_pages_per_window` does not
raise the ceiling.

On a resumed download, the bridge checks that a partial response starts at the saved byte offset
and covers the rest of the object when its length is known. If a partial response ends early, or a
server that ignores the range ends before the saved line count or byte offset, the download fails and
the loop retries from its saved position. Check the export object and download service if these errors
persist; the window cannot advance until the download succeeds.

---

## Content governance

The source allow-lists top-level fields and applies a separate bounded policy to request
metadata. The outbound guard checks derived names again, including normalised content
aliases. See [Content governance](./governance.md).

Opt-in record fields (safe operational fields that are not emitted by default) can be added
via `settings.extra_record_fields`. Hard-denied content fields (`inputs`, `outputs`,
`messages`, `metadata`, `portkeyHeaders`, `gen_ai.*`) cannot be opted in and are rejected
at config load time.

---

## Tenant shape

In the tenant shape a target's `scope` (`name` and `id`) replaces `settings.expected_workspace`,
which is refused. With a scope the source sends `workspace_slug=<scope name>` on every analytics and
groups request and asserts the scope before its first collect and every ten minutes, by reading the
workspace grouping over the last seven days. Use a workspace-level key with analytics read permission and, for log exports, export
permission. Organisation keys are unsupported. See the [slug limitation](./multi-tenancy.md#the-slug-residual-risk).

For logs, the bridge creates each job with the target's `scope.id` and saves the candidate
job ID without advancing the window. It verifies the
[Portkey job detail](https://portkey.ai/docs/api-reference/admin-api/data-plane/logs/log-exports-beta/retrieve-a-log-export)
against that ID and workspace before starting, polling, cancelling a timed-out job, accepting
an empty result or requesting a signed URL. Every resume obtains fresh proof and a new URL.
Missing or conflicting proof prevents that step. Check the workspace ID, slug, key and
the fields returned by your Portkey edition before enabling tenant logs.

Portkey must serve the object for the verified job. Rows need no workspace marker.
A conflicting top-level `workspace_id` or `workspace_slug` rejects the entire current
chunk. Earlier committed chunks remain delivered. Request metadata cannot establish
ownership. Each target writes to its own configured destination. The six-day scoped
lookback also applies on resume. A stale cursor returns to the normal backfill clamp,
which counts skipped history and leaves time to complete the job at the six-day boundary.
A parked window is exempt from the resume age check, so age alone does not clear it or
create another draft. See the [parked window runbook](alerts.md#genaiotelbridgeexportpipelinedataincomplete).

Changing the indexed key set or target scope starts a new export checkpoint and can
replay a bootstrap window. Other selection changes apply from the next processed chunk.
Replaying an uncommitted chunk can therefore produce different fields. Older logs stay as
ingested. See [failover](./high-availability.md).

---

## Grafana-staff prerequisites

The indexed attributes on `logs_export` records (`ai_org`, `ai_model`, `response_status_code`)
land as Loki structured metadata until **GS1** (Loki stream-label promotion) is completed on
the target stack. Until then they are filterable via `| ai_model="gpt-4o"` but are not
queryable as `{ai_model="gpt-4o"}`.

---

## See also

- [Telemetry reference](./telemetry.md) — full signal catalogue with config dependencies
- [Content Governance](./governance.md) — field allow/deny model
- [Dashboards](./dashboards.md) — bundled recording rules and dashboard
- [Alerts & Runbooks](./alerts.md) — self-obs alert rules
- [Troubleshooting](./troubleshooting.md) — common failure modes
