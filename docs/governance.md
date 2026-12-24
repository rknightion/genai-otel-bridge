---
title: Content Governance
description: How genai-otel-bridge enforces content-free telemetry — field allow/deny lists, label governance, and cardinality controls.
kind: explanation
reader: operator
---

# Content Governance

The bridge never asks for prompts or completions. Product logs have an empty body.
Enabled Portkey exports request the metadata column by default. Keep producer-supplied
metadata operational. A name and size check cannot detect private text inside a string.

---

## The three layers

```text
Source loop
    │  produces model.Batch (Samples + LogRecords)
    │
    ▼
[1] Source strip (per source)
    │  selects allowed top-level fields and eligible Portkey metadata scalars
    │  hard-denied content fields (inputs/outputs/messages/metadata/…) cannot be opted in
    │
    ▼
[2] source.Guard (composition-root denylist + label allow-list)
    │  defence-in-depth backstop — denies content fields regardless of the strip
    │  enforces the per-series label cardinality budget
    │
    ▼
model.Batch emitted via OTLP
```

### Layer 1 — source strip (per-source, default-deny)

The source allow-lists top-level fields. On enabled Portkey exports, the bridge also
selects eligible first-level scalars from the `metadata` object. The raw object and
`portkeyHeaders` stay blocked from output. See [request metadata](./portkey.md#request-metadata)
for how each mode controls retrieval and local selection.

Automatic selection skips known personal fields and the free-text keys `events`,
`extra`, `serialized`, `manifest`, `s3_urls`, `error` and `name`. An operator may still
approve individual non-prohibited keys as bare record fields. The guard independently
checks prefixed keys after normalisation. A log promotion grants only that loop permission
to index the declared key. It grants no metric label permission.

The bridge sends two kinds of log attribute.

- **Indexed attributes** — low-cardinality identity/routing fields (e.g. `run_type`,
  `status`, `ai_model`). These map to `model.LogRecord.IndexedAttributes` and, when
  [GS1 is complete](#grafana-staff-action-gs1), become Loki stream labels.
- **Record attributes** — per-record operational context (IDs, timestamps, token counts,
  cost). These map to `model.LogRecord.RecordAttributes` and land as Loki structured
  metadata.

The `Body` field is **never set** by any source. Nested objects and arrays not explicitly
handled are dropped, never stringified.

### Layer 2 — source.Guard (shared, default-deny)

The composition root wires a single `*source.Guard` instance across all loop runners.
The Guard enforces two things:

**Label allow-list (default-deny for metrics).** An empty `AllowLabelKeys` list denies
**all** metric labels — no label can appear on a metric sample unless it is explicitly
listed. The composition root allow-lists the labels each source loop declares. This
prevents any new label from accidentally reaching Grafana Cloud even if a source bug
or schema change introduces one.

Configure additional label keys via:

```yaml
governance:
  allow_label_keys:
    - my_custom_key
```

**Content denylist (defence-in-depth).** The Guard holds the `AbsoluteNeverDenyKeys`
floor — a fixed set of message-body and PII fields that are denied regardless of
any opt-in:

```text
gen_ai.*  input.value  output.value  request   response
inputs    outputs      messages      prompts   completion
completions  metadata  portkeyHeaders  inputs_preview  outputs_preview
```

These fields **cannot** be released by `extra_record_fields` opt-ins. Attempting to
opt in a floor field is rejected at config load time with an error.

Before upgrading, remove `prompts`, `completion` and `completions` from
`governance.allow_label_keys` and any explicit field selections. Configurations that retain
them fail validation. Automatically selected Portkey metadata with these names is omitted.

Beyond the floor, a configurable gray tier is on the denylist by default but can be
released per deployment via `extra_record_fields` for specific loops. See [Opt-in fields](#opt-in-fields).

### Layer 3 — content-leak conformance gate

`TestLogsExportContentLeakConformanceGate` (Portkey) and
`TestLangsmithRunsContentLeakConformanceGate` (LangSmith) are **release gate tests**
in the `internal/app` package. They assert that the full wired pipeline — strip, guard,
and emitter — produces zero content fields in the outbound OTLP payload. These tests
must stay green before shipping any logs-plane change.

---

## Cardinality governance

Use `limits.max_series_per_metric` in [Portkey configuration v2](portkey-configuration.md)
or `governance.per_metric_cardinality_budget` in unversioned YAML to cap
distinct label-value combinations (default: 10,000). This is a per-metric cap, not a global
one — total cardinality across all metrics is the sum.

The cap counts **active** label sets. A label set stops counting once it has not been emitted
for an hour, so a churning dimension such as per-experiment sessions keeps admitting new values
as old ones go quiet. Only more than the budget active within the same hour are dropped. The
same budget, with the same rule, caps the distinct stream label sets of each logs loop.

```yaml
governance:
  per_metric_cardinality_budget: 10000
```

When a series is over budget, it is **dropped and counted** via
`genai_otel_bridge_guard_dropped_total`. The `GenaiOtelBridgeCardinalitySpike` alert fires when
new label-value combinations are being created at a sustained rate — see
[Alerts & Runbooks](./alerts.md).

!!! note "The real cardinality ceiling is downstream"
    The `per_metric_cardinality_budget` is the in-process guard. The real ceiling is the
    Mimir / Adaptive Metrics limit on the target stack. See the
    [Grafana-staff prerequisites](dashboards.md#grafana-staff-prerequisites) for health signals.

---

## Opt-in fields

Some operational fields are not emitted by default but are safe to opt in. Use
`logs_export.extra_record_fields` in [Portkey v2](portkey-configuration.md), or
`settings.extra_record_fields` on the relevant loop in unversioned configuration, to add
them to the strip's record allow-list.

**Portkey examples (safe to opt in):** `request_id`, `trace_id` (top-level field),
`response_latency`.

**LangSmith examples (safe to opt in):** `app_path`, `tags` (rendered as CSV),
`reference_example_id`, `in_dataset`.

Opting in a hard-denied content field (`inputs`, `outputs`, `messages`, `metadata`,
`portkeyHeaders`, `gen_ai.*`) is rejected at config load time with a clear error message.

---

## Grafana-staff action GS1

The indexed attributes on log records land as Loki **structured metadata** until the target
Loki stack promotes them to stream labels. Until GS1 is applied on the target stack, these
attributes are filterable via `| key="value"` syntax but are **not** queryable as
`{key="value"}` (stream-label syntax).

This is a stack-side configuration action; it is not something genai-otel-bridge can configure
itself.

---

## See also

- [Portkey](./portkey.md) — Portkey-specific content controls
- [LangSmith](./langsmith.md) — LangSmith-specific content controls
- [Security](./security.md) — SSRF guard, secret handling, and the Apache-2.0 license
- [Telemetry reference](./telemetry.md) — the full signal catalogue
