---
title: Telemetry reference
description: Every metric, log, and trace genai-otel-bridge can emit, and which config each depends on.
kind: reference
reader: user
---
# Telemetry reference

genai-otel-bridge emits two planes of telemetry: **product** (operational signals republished from
the upstream AI platforms — Portkey, LangSmith) and **self-observability** (the bridge's own health).
It is content-free by design: no prompts, completions, inputs, or outputs ever leave the bridge.

Product metric/log **names are config-derived** — the `{loops.*.metric_prefix}` and label-key
placeholders below resolve from your config. With the README's default config, `{loops.analytics.metric_prefix}`
is `portkey_api`, so `{loops.analytics.metric_prefix}_requests` becomes `portkey_api_requests`.

The catalogue below is **generated from the code** (`just gen`) and gate-checked in CI, so it
cannot drift from what the binary actually emits. The **Name** column is the OTLP instrument name.
Query the **Prometheus name** column instead: the gateway appends a unit suffix, so a unit-`1` gauge
such as `queue_depth` is exposed as `genai_otel_bridge_queue_depth_ratio`. The **Unit** column is the
unit the instrument is created with and is empty for the `genai_otel_bridge_` counters, which have none
(the gate test compares it with `internal/selfobs/metrics.go`). Product samples are emitted with an
empty wire unit, so their Prometheus name is their name; their Unit cell is descriptive only.

### Names shared with other exporters

The `io.m7kni.exporter.*` metrics and the `io.m7kni.exporter.collector.name` attribute are the names every
exporter uses to report on itself. A collector is one polling loop. They are defined in the shared
registry that `telemetry/registry/manifest.yaml` pins.

- `collector.last_success.timestamp` is stamped with the wall clock after a batch is handled and its
  non-zero watermark is saved. This includes empty batches and counted skips. It is absent until the
  first such commit. Use `genai_otel_bridge_window_lag_seconds` to see how far behind the data is.
- `collector.duration` times the fetch from the upstream, not the emit. Failed fetches carry `error.type`.
  A failed fetch cut short by shutdown or leadership loss is not recorded.
- `collector.errors` counts failures on the collection side: `_OTHER`, `auth`, `timeout`,
  `quota_exceeded`, `granularity_unexpected`, `scope_assertion` and `checkpoint_load`. Emit and checkpoint
  save failures stay in `genai_otel_bridge_emit_errors_total`.

#### Upgrading to the shared names

This is a breaking change with no period in which both names exist. Import the new dashboard, alert
rules and recording rules when you upgrade, and update your own queries, routes and silences.

| Old Prometheus name | New Prometheus name | Old OTLP name | New OTLP name |
|---|---|---|---|
| `genai_otel_bridge_last_success_timestamp_seconds` | `io_m7kni_exporter_collector_last_success_timestamp_seconds` | `genai_otel_bridge_last_success_timestamp_seconds` | `io.m7kni.exporter.collector.last_success.timestamp` |
| label `loop` | label `io_m7kni_exporter_collector_name` | attribute `loop` | attribute `io.m7kni.exporter.collector.name` |

The last success value also changes meaning: it was the end of the last handled window, and is now
the time the checkpoint is saved. Use the `GenaiOtelBridgeWindowLagGrowing` alert to detect a loop
that keeps committing while it falls behind. Old queries and rules will not match the new series.
Checkpoints hold no metric names, so they carry over unchanged.

### OTLP resource attributes and Prometheus labels

Product telemetry uses `ProductIdentity()` for its resource identity: it stamps
`service.name`, `service.namespace`, and `deployment.environment.name`. It deliberately does
not stamp `service.version`. The bridge sets `service.version` on the self-observability trace
resource, so a trace correlates to a build. The self-metrics resource omits it, so `target_info`
carries no build version for those metrics. No other metric attribute replaces it.

When upgrading, remove `service_version` filters from self-metric queries, alerts and dashboards.
Otherwise they will not match the new samples. Use the trace resource to correlate a build version.

The resulting Prometheus labels are determined by the receiving OTLP gateway, not by this
catalogue alone. With Mimir's default OTLP mapping, `service.name` and `service.namespace` are
combined into the `job` label, `service.instance.id` becomes `instance`, and other resource
attributes are represented on `target_info`. A per-series label such as `service_version` requires
the tenant to opt in through `promote_resource_attributes`; it is not a default convention.
This documents the receiver convention, not a claim that this path has been deployed or observed
live.

The self-observability labels `tenant` and `pipeline` appear only in the tenant shape, where each
pipeline's self-metrics carry them; a legacy install's series have neither.

On self-metrics that carry `source`, it names the configured source instance, not the vendor
or a value from the upstream API. The three hook-fed counters for bucket revisions, capability
and incomplete data now separate same-named loops from different sources. Earlier samples of
these counters have no `source` label. To compare totals across an upgrade, apply `rate()` or
`increase()` to the individual series before summing without `source`. The bucket revision age
histogram is unchanged.

### Delivery counts

For a split metric bucket or log page, the emitted counters count accepted chunks even if a later
chunk fails and the unit is retried. Those accepted records can be counted again on retry. Known
rejected chunks count towards `genai_otel_bridge_samples_skipped_total` by reason only if the unit
advances; a retry or halt leaves it pending. A partial-success response has its own rejection counter.
For an unsplit request, the emitted counter includes records rejected in a partial-success response,
so it is not an exact count of accepted records.

<!-- >>> BEGIN generated telemetry catalogue — do not edit by hand; run `just gen` <<< -->

### Product telemetry

#### Metrics

| Name | Prometheus name | Kind | Unit | Labels / attributes | Depends on | Description |
|------|-----------------|------|------|---------------------|-----------|-------------|
| `{loops.analytics.metric_prefix}_cost_usd` | `{loops.analytics.metric_prefix}_cost_usd` | gauge | USD | — | loops.analytics.graphs includes 'cost' | request cost per bucket (US dollars) |
| `{loops.analytics.metric_prefix}_cost_usd_by_metadata` | `{loops.analytics.metric_prefix}_cost_usd_by_metadata` | gauge | USD | metadata_key, metadata_value | loops.groups enabled with settings.metadata_keys and settings.emit_cost=true | cost per explicitly configured metadata value (US dollars) |
| `{loops.analytics.metric_prefix}_cost_usd_by_model` | `{loops.analytics.metric_prefix}_cost_usd_by_model` | gauge | USD | ai_model | loops.groups settings.emit_cost=true | cost per AI model (÷100 from Portkey cents) |
| `{loops.analytics.metric_prefix}_errors` | `{loops.analytics.metric_prefix}_errors` | gauge | 1 | — | loops.analytics.graphs includes 'errors' | error count per bucket |
| `{loops.analytics.metric_prefix}_latency_seconds` | `{loops.analytics.metric_prefix}_latency_seconds` | gauge | s | quantile | loops.analytics.graphs includes 'latency' | request latency statistic per bucket; one series per quantile (avg/p50/p90/p99) |
| `{loops.analytics.metric_prefix}_requests` | `{loops.analytics.metric_prefix}_requests` | gauge | 1 | — | loops.analytics.graphs includes 'requests' | request count per bucket |
| `{loops.analytics.metric_prefix}_requests_by_metadata` | `{loops.analytics.metric_prefix}_requests_by_metadata` | gauge | 1 | metadata_key, metadata_value | loops.groups enabled with settings.metadata_keys | request count per explicitly configured metadata value |
| `{loops.analytics.metric_prefix}_requests_by_model` | `{loops.analytics.metric_prefix}_requests_by_model` | gauge | 1 | ai_model | loops.groups.enabled=true | request count per AI model (groups ai-models dimension) |
| `{loops.analytics.metric_prefix}_requests_by_prompt` | `{loops.analytics.metric_prefix}_requests_by_prompt` | gauge | 1 | prompt | loops.groups settings.emit_prompts=true | request count per saved-prompt id (content-free — the label is a prompt ID, not text) |
| `{loops.analytics.metric_prefix}_tokens` | `{loops.analytics.metric_prefix}_tokens` | gauge | 1 | token_type | loops.analytics.graphs includes 'tokens' | token units per bucket; split by token_type (total/input/output) — do NOT bare-sum across token_type |
| `{loops.analytics.metric_prefix}_users` | `{loops.analytics.metric_prefix}_users` | gauge | 1 | — | loops.analytics.graphs includes 'users' | distinct-user count per bucket |
| `{loops.sessions.metric_prefix}_completion_cost_usd` | `{loops.sessions.metric_prefix}_completion_cost_usd` | gauge | USD | session | loops.sessions.enabled=true | per-session completion cost (US dollars) |
| `{loops.sessions.metric_prefix}_completion_tokens` | `{loops.sessions.metric_prefix}_completion_tokens` | gauge | 1 | session | loops.sessions.enabled=true | per-session completion (output) token count |
| `{loops.sessions.metric_prefix}_cost_usd` | `{loops.sessions.metric_prefix}_cost_usd` | gauge | USD | session | loops.sessions.enabled=true | per-session total cost (US dollars) |
| `{loops.sessions.metric_prefix}_error_rate` | `{loops.sessions.metric_prefix}_error_rate` | gauge | 1 | session | loops.sessions.enabled=true | per-session error rate (ratio) |
| `{loops.sessions.metric_prefix}_feedback_count` | `{loops.sessions.metric_prefix}_feedback_count` | gauge | 1 | session, feedback_key | loops.sessions settings.emit_feedback=true | per-session numeric feedback sample count; one series per feedback_key |
| `{loops.sessions.metric_prefix}_feedback_score` | `{loops.sessions.metric_prefix}_feedback_score` | gauge | 1 | session, feedback_key | loops.sessions settings.emit_feedback=true | per-session numeric feedback aggregate; one series per feedback_key |
| `{loops.sessions.metric_prefix}_first_token_seconds` | `{loops.sessions.metric_prefix}_first_token_seconds` | gauge | s | session, quantile | loops.sessions.enabled=true | per-session time-to-first-token; one series per quantile (p50/p99); absent when not streaming |
| `{loops.sessions.metric_prefix}_latency_seconds` | `{loops.sessions.metric_prefix}_latency_seconds` | gauge | s | session, quantile | loops.sessions.enabled=true | per-session run latency; one series per quantile (p50/p99) |
| `{loops.sessions.metric_prefix}_prompt_cost_usd` | `{loops.sessions.metric_prefix}_prompt_cost_usd` | gauge | USD | session | loops.sessions.enabled=true | per-session prompt cost (US dollars) |
| `{loops.sessions.metric_prefix}_prompt_tokens` | `{loops.sessions.metric_prefix}_prompt_tokens` | gauge | 1 | session | loops.sessions.enabled=true | per-session prompt (input) token count |
| `{loops.sessions.metric_prefix}_runs` | `{loops.sessions.metric_prefix}_runs` | gauge | 1 | session | loops.sessions.enabled=true | per-session run count (aggregate-now snapshot) |
| `{loops.sessions.metric_prefix}_streaming_rate` | `{loops.sessions.metric_prefix}_streaming_rate` | gauge | 1 | session | loops.sessions.enabled=true | per-session streaming rate (ratio) |
| `{loops.sessions.metric_prefix}_tokens` | `{loops.sessions.metric_prefix}_tokens` | gauge | 1 | session | loops.sessions.enabled=true | per-session total token count |
| `{loops.usage.metric_prefix}_usage_spans` | `{loops.usage.metric_prefix}_usage_spans` | gauge | 1 | session, retention_tier | loops.usage settings.emit_span_counts=true | PLATFORM cost driver: spans (all runs) ingested per project = the storage/volume driver; one series per retention_tier |
| `{loops.usage.metric_prefix}_usage_traces` | `{loops.usage.metric_prefix}_usage_traces` | gauge | 1 | session, retention_tier | loops.usage.enabled=true | PLATFORM cost driver: traces (root runs) ingested per project = the LangSmith billing unit; one series per retention_tier |

#### Logs

| Name | Prometheus name | Kind | Unit | Labels / attributes | Depends on | Description |
|------|-----------------|------|------|---------------------|-----------|-------------|
| `langsmith runs record` | — | — | — | run_type, status | loops.runs.enabled=true | one content-free OTLP log per run: type/status/latency/tokens/cost as structured metadata; no inputs/outputs |
| `portkey logs_export record` | — | — | — | ai_org, ai_model, response_status_code, api_key_use_case, portkey_meta_{key} | loops.logs_export.enabled=true | one log per request with status, latency, tokens and cost. By default eligible scalar metadata appears as portkey_meta_{key}. Explicit record and trace keys keep bare names. Only metadata_indexed_fields adds metadata resource attributes. |

### Self-observability

#### Metrics

| Name | Prometheus name | Kind | Unit | Labels / attributes | Depends on | Description |
|------|-----------------|------|------|---------------------|-----------|-------------|
| `genai_otel_bridge_auth_errors_total` | `genai_otel_bridge_auth_errors_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | upstream source API responded 401/403 - a credential failure (wrong/expired key, missing scope) distinct from a slow/erroring endpoint; alert on rate(...) > 0 |
| `genai_otel_bridge_bucket_revised_after_settle_age_seconds` | `genai_otel_bridge_bucket_revised_after_settle_age_seconds` | histogram | s | io.m7kni.exporter.collector.name, pipeline, tenant | — | base2 exponential histogram: age (now minus bucketEnd) of a settled bucket observed to change after bucket_settle |
| `genai_otel_bridge_bucket_revised_after_settle_total` | `genai_otel_bridge_bucket_revised_after_settle_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | settled buckets observed to change value after settle (late arrival beyond bucket_settle) |
| `genai_otel_bridge_emit_errors_total` | `genai_otel_bridge_emit_errors_total` | counter | — | io.m7kni.exporter.collector.name, kind, pipeline, source, tenant | — | emit errors by kind |
| `genai_otel_bridge_emit_partial_success_rejected_total` | `genai_otel_bridge_emit_partial_success_rejected_total` | counter | — | pipeline, plane, tenant | — | data points or log records the gateway rejected via an OTLP 200 partial_success response (rejected_data_points/rejected_log_records) - bypasses the 4xx reject taxonomy (emit returned success), so this is its only alertable signal; alert on rate(...) > 0 |
| `genai_otel_bridge_emit_request_duration_seconds` | `genai_otel_bridge_emit_request_duration_seconds` | histogram | s | pipeline, plane, status_class, tenant | — | base2 exponential histogram: outbound OTLP emit request latency (per POST attempt to /v1/metrics or /v1/logs) |
| `genai_otel_bridge_emitted_logs_total` | `genai_otel_bridge_emitted_logs_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | log records emitted (logs-export loop) |
| `genai_otel_bridge_emitted_total` | `genai_otel_bridge_emitted_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | samples emitted |
| `genai_otel_bridge_go_heap_inuse_bytes` | `genai_otel_bridge_go_heap_inuse_bytes` | gauge | By | — | — | bytes in in-use heap spans (runtime.MemStats.HeapInuse) |
| `genai_otel_bridge_go_memory_limit_bytes` | `genai_otel_bridge_go_memory_limit_bytes` | gauge | By | — | — | the Go runtime soft memory limit (GOMEMLIMIT); 0 when no limit is set |
| `genai_otel_bridge_guard_dropped_total` | `genai_otel_bridge_guard_dropped_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | data points or log records dropped by the governance guard |
| `genai_otel_bridge_leader` | `genai_otel_bridge_leader_ratio` | gauge | 1 | — | — | 1 while this replica holds leadership, 0 while it is a standby; recorded by every replica from startup |
| `genai_otel_bridge_loop_degraded` | `genai_otel_bridge_loop_degraded_ratio` | gauge | 1 | io.m7kni.exporter.collector.name, pipeline, reason, source, tenant | — | 1 while a loop is degraded (reason attribute), 0 after the clearing commit or when leadership ends |
| `genai_otel_bridge_metadata_fields_omitted_total` | `genai_otel_bridge_metadata_fields_omitted_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, reason, source, tenant | — | Request metadata fields omitted from processed log chunks, grouped by reason. Reprocessing a chunk counts its omissions again. Allowed reason values: denied, excluded, non_scalar, collision, invalid, value_bytes, field_limit, total_bytes. |
| `genai_otel_bridge_metadata_selected_bytes_total` | `genai_otel_bridge_metadata_selected_bytes_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | UTF-8 bytes of request metadata names and values selected before delivery, including each record and resource copy. Reprocessing a chunk counts its bytes again. |
| `genai_otel_bridge_new_label_values_total` | `genai_otel_bridge_new_label_values_total` | counter | — | pipeline, series, tenant | — | new label-value combinations seen per series |
| `genai_otel_bridge_queue_depth` | `genai_otel_bridge_queue_depth_ratio` | gauge | 1 | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | 1 while a batch is queued or being emitted, else 0 |
| `genai_otel_bridge_samples_capped_total` | `genai_otel_bridge_samples_capped_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, reason, source, tenant | — | samples suppressed by the DPM cap (coalesced last-write-wins per series-minute) |
| `genai_otel_bridge_samples_skipped_total` | `genai_otel_bridge_samples_skipped_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, reason, source, tenant | — | data points or log records skipped with a counted gap |
| `genai_otel_bridge_scope_assertion_total` | `genai_otel_bridge_scope_assertion_total` | counter | — | pipeline, result, tenant | — | Scope assertion calls by result (tenant shape only). Allowed result values: matched, mismatch, unverifiable, error. |
| `genai_otel_bridge_scope_match_write_failures_total` | `genai_otel_bridge_scope_match_write_failures_total` | counter | — | pipeline, tenant | — | Failed checkpoint saves of a pipeline's remembered scope match, including clears and retry attempts. A failed clear may leave a stale match for the next leader to restore. Tenant shape only. |
| `genai_otel_bridge_scope_state` | `genai_otel_bridge_scope_state` | gauge | — | pipeline, state, tenant | — | 1 for the scope gate's current state and 0 for the others. All are 0 with no result, which is what a replica that is not leading reports. Tenant shape only. Allowed state values: matched, unverified, mismatched. |
| `genai_otel_bridge_source_capability_total` | `genai_otel_bridge_source_capability_total` | counter | — | graph, io.m7kni.exporter.collector.name, pipeline, source, state, tenant | — | Source capability or permission condition by graph and closed state: endpoint-absent, plan-unsupported, permission-denied, no-data, transient-404, or schema-changed. Nothing reports endpoint-absent or plan-unsupported today because one 404 cannot distinguish them from a transient failure. Distinguish steady from intermittent increments at query time. |
| `genai_otel_bridge_source_data_incomplete_total` | `genai_otel_bridge_source_data_incomplete_total` | counter | — | io.m7kni.exporter.collector.name, pipeline, reason, source, tenant | — | Source data was incomplete for a closed reason: window_truncated, sessions_truncated, backfill_skipped, window_oversize, span_stats_unavailable, duplicate_dimension, trace_id_unparsed, line_oversize, line_unparseable, export_stuck, export_failed, or endpoint_unavailable. |
| `genai_otel_bridge_tenant_blocked` | `genai_otel_bridge_tenant_blocked` | gauge | — | reason, tenant | — | 1 while a tenant is not built for the reason (secret_unreadable: a secret file could not be read; duplicate_key: a target's source API key is also another target's), else 0. Recorded at assembly by every replica from its own read of the secrets. Tenant shape only, never labelled with pipeline. |
| `genai_otel_bridge_upstream_request_duration_seconds` | `genai_otel_bridge_upstream_request_duration_seconds` | histogram | s | method, pipeline, status_class, target, tenant | — | base2 exponential histogram: outbound request latency to upstream source APIs (time to response headers) |
| `genai_otel_bridge_window_lag_seconds` | `genai_otel_bridge_window_lag_seconds` | gauge | s | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | now minus the watermark frontier |
| `io.m7kni.exporter.collector.duration` | `io_m7kni_exporter_collector_duration_seconds` | histogram | s | error.type, io.m7kni.exporter.collector.name, pipeline, source, tenant | — | base2 exponential histogram: Time one collection took, whether it succeeded or failed. |
| `io.m7kni.exporter.collector.errors` | `io_m7kni_exporter_collector_errors_total` | counter | {error} | error.type, io.m7kni.exporter.collector.name, pipeline, source, tenant | — | Errors a collector met, including those that did not fail the whole collection. |
| `io.m7kni.exporter.collector.last_success.timestamp` | `io_m7kni_exporter_collector_last_success_timestamp_seconds` | gauge | s | io.m7kni.exporter.collector.name, pipeline, source, tenant | — | Unix time at which the collector last finished a collection without failing. |

#### Traces

| Name | Prometheus name | Kind | Unit | Labels / attributes | Depends on | Description |
|------|-----------------|------|------|---------------------|-----------|-------------|
| `genai-otel-bridge/selfobs (tracer scope)` | — | — | — | — | self-observability tracing enabled in config | the bridge's own internal spans, exported via the self-observability OTLP TracerProvider (internal/selfobs/tracing.go) |

<!-- >>> END generated telemetry catalogue <<< -->
