---
title: Troubleshooting
description: Diagnose genai-otel-bridge leadership, polling, authentication, configuration, and OpenTelemetry export failures.
kind: guide
reader: operator
---

# Troubleshooting

This page covers the most common failure modes. For the full engineering-level failure
taxonomy (F1–F47), see [`docs/DESIGN.md §6`](DESIGN.md).

---

## Missing Portkey metadata

1. Check the [effective tenant settings](portkey-configuration.md#tenant-overrides).
   `"off"` skips request metadata. In `named` mode, check that the key is selected.
   Adding `metadata` to `requested_data` yourself fails validation.
2. Check a job created after the settings took effect. In `all` or `named` mode, the
   export request should include `metadata`. Check whether the exported JSONL row
   contains the object and expected key. Keep raw rows and values out of diagnostics.
   If the key is absent, check the producer and export with Portkey. A grouped metric
   for that key does not establish that it was present on this row.
3. Search for the [right field name](./portkey.md#request-metadata). A discovered
   `feature` becomes `portkey_meta_feature`. A field listed under `metadata.record`
   in Portkey v2 or `metadata_record_fields` in unversioned configuration keeps its
   bare name. Check exclusions and limits if the key is still missing.

Two counters in **Cardinality & governance** give cumulative totals on current replicas.
To inspect recent omissions use the following query.

```promql
sum by (tenant, pipeline, source, io_m7kni_exporter_collector_name, reason) (
  increase(genai_otel_bridge_metadata_fields_omitted_total[15m])
)
```

- `excluded` and `denied` identify policy decisions. Check the key against the exclusion
  list and content rules. `non_scalar`, `invalid` and `collision` point to input shape
  or names. Resolve aliases with the producer.
- `value_bytes`, `field_limit` and `total_bytes` identify the budget that ran out.
  Review the whole event and destination limits before increasing that budget.
- `genai_otel_bridge_metadata_selected_bytes_total` counts the UTF-8 bytes of selected
  names and values, including promoted copies. It measures selection work before delivery.
  Retries can count again. Use the destination for ingestion and billing figures.

If tenant logs stop entirely, check the target scope and the job detail returned by
Portkey. Missing or conflicting identity holds that export back. Fix the workspace,
credential or API compatibility before retrying. Do not add a static workspace ID.

## Auth errors (401/403)

**Symptom:** `GenaiOtelBridgeAuthErrors` fires. `genai_otel_bridge_auth_errors_total{source="portkey"}` or
`{source="langsmith"}` is non-zero.

**Cause:** the upstream source API returned a 401 (unauthenticated) or 403 (forbidden).
Common reasons:

- API key expired or rotated without updating the secret.
- The secret environment variable or Kubernetes Secret is not mounted correctly.
- The API key lacks the required permissions for the configured graphs or workspace.
- The API key is workspace-scoped but `analytics.expected_workspace` or `groups.expected_workspace`
  in Portkey v2, or `settings.expected_workspace` in unversioned configuration, references a
  different workspace slug.

**How to diagnose:**

1. Check pod logs: `kubectl logs -l app=genai-otel-bridge | grep -i auth`
2. Confirm the secret is present: `kubectl get secret <name>` and verify the key name matches
   the `${ENV}` reference in your config.
3. For Portkey: try the API key against the Portkey dashboard or API to confirm it is valid.
4. For LangSmith: verify the key is a valid API key for the target instance.

---

## Stale watermark and window lag

**Symptom:** `GenaiOtelBridgePollerStale` fires. `genai_otel_bridge_window_lag_seconds` is rising
for one or more loops. `io_m7kni_exporter_collector_last_success_timestamp_seconds` is not advancing.

**Cause:** the loop is not successfully collecting and emitting. Possible causes:

- **OTLP emit failing:** the OTLP endpoint is unreachable or returning errors. Check
  `genai_otel_bridge_emit_errors_total` by `kind`. The `retryable_exhausted` reason means the
  retry budget was exhausted.
- **Source API slow or unavailable:** `genai_otel_bridge_upstream_request_duration_seconds` shows
  elevated latency or errors.
- **Checkpoint save failing:** `genai_otel_bridge_emit_errors_total{kind=~"checkpoint_(load|save|fenced)"}`
  is non-zero. The loop cannot load or advance its watermark. Check access to the configured
  checkpoint store, including ConfigMap RBAC if applicable.
- **Batch stuck in flight:** `genai_otel_bridge_queue_depth_ratio > 0` sustained — see
  [Queue backpressure](#queue-backpressure).

Emit failure and checkpoint warnings include `error.type` instead of raw gateway or backend error
details. For an emit that exhausts its retries, the value is an HTTP class such as `4xx` or `5xx`,
`transport` when there was no response, or `unknown`. A terminal emit rejection degrades the loop
with `bad_encoding` or `unknown_4xx`. Check the destination for details.

For checkpoint load or save failures, `error.type` is `unencodable`, `timeout`, `canceled` or
`backend`. A fenced forward write reports `fenced`. When tracing is enabled, a failed checkpoint load
also sets `error.type` and error status `checkpoint_load` on the `loop.tick` span. Check the checkpoint
store for backend details.

If the log says `checkpoint write refused and the stored position could not be read; not advancing`,
check for `error.type=stale_write_reload_failed` and restore access to the checkpoint store. The bridge
cannot tell whether the write was fenced or the stored position had already advanced. It counts
`checkpoint_save`, keeps its in-memory position and retries on the next tick. This failure alone does not degrade the loop.
The warning is limited to one per minute per loop; the counter records each failure.

When upgrading, update log queries that use `err` or `load_err` on checkpoint failure warnings to
use `error.type`. Those fields no longer appear on these warnings, so the old queries will not match.

**For the log-export loops** (`logs_export`, `runs`): these loops legitimately take longer
than snapshot loops because they process windowed data page by page. The
`GenaiOtelBridgePollerStale` rule is self-relative and will not fire on a healthy slow loop.

---

## Queue backpressure

**Symptom:** `GenaiOtelBridgeQueueBackpressure` fires. `genai_otel_bridge_queue_depth_ratio`
is non-zero for more than 15 minutes.

**Cause:** one batch has been in flight for the whole period: its emit is slow or failing.
Collection is single-flight with the emit, so at most one batch is ever queued or in flight per
loop and the gauge reads 1 while it is emitted and committed. This is almost always caused by a
slow or failing OTLP endpoint. No backlog is buffered meanwhile: the loop skips its ticks.

On recovery from a sustained outage, the loop
resumes from its last checkpointed watermark — bounded by `max_backfill`. Samples older than
the Mimir `out_of_order_time_window` are skipped with a counted gap
(`samples_skipped_total{reason="backfill_unstorable"}`).

---

## Source capability and incomplete data

**Symptom:** `genai_otel_bridge_source_capability_total` or
`genai_otel_bridge_source_data_incomplete_total` increases for a loop.

**Cause:** capability outcomes and data gaps are now distinct. For capability, inspect `graph` and
`state`; `graph="workspace_scope",state="permission-denied"` means the configured credential and
expected workspace scope disagree, so the loop refuses to emit. For incomplete data, inspect `reason`:
`window_truncated` is a counted page-cap gap, while `export_failed` and `export_stuck` mean the export
pipeline cannot produce the target's data.

`endpoint-absent` and `plan-unsupported` are valid capability states but currently producerless, so no
series distinguishes them. A single 404 cannot distinguish those outcomes; assess steady versus
intermittent observed capability increments at query time. If all configured graphs fail in one collect
cycle, the loop errors loudly and does not advance its watermark.

**How to diagnose:**

1. Check pod logs for the reported capability outcome or incomplete-data reason.
2. For `workspace_scope` permission denial, compare the credential's workspace scope with the configured expectation.
3. For export failure or a stuck export, inspect the export-job status plus retry/backoff behaviour.
4. For `window_truncated` (LangSmith `runs` only), increase `settings.max_pages_per_window` or reduce `settings.window`.
5. For `window_oversize` (Portkey `logs_export`), follow the [parked window runbook](alerts.md#genaiotelbridgeexportpipelinedataincomplete).

---

## Leader absent / no emission

**Symptom:** `GenaiOtelBridgeLeaderAbsent` fires. The last-success series is absent for 15 minutes,
or no replica reports leadership. Data may be absent from Mimir/Loki.

**Possible causes:**

- **Pod not running:** the Deployment has 0 ready replicas.
- **OTLP egress blocked:** the pod can reach the source APIs but not the OTLP endpoint.
  Check NetworkPolicy egress rules — the product OTLP endpoint uses port 443 to the
  configured OTLP host.
- **Leader election failing:** the pod cannot reach the Kubernetes API to acquire the Lease.
  Check NetworkPolicy `apiServerCIDR` egress and RBAC.
- **First-run:** on a fresh deployment, the absence condition clears after the first commit with a
  non-zero watermark. Check pod logs for startup errors.

See [High Availability](./high-availability.md) for the leader election model.

---

## No standby replica

**Symptom:** `GenaiOtelBridgeNoStandby` fires.

This alert warns when fewer than 2 replicas are self-reporting `genai_otel_bridge_leader_ratio`
(every replica records it from startup, 0 standby and 1 leader) — there is no failover
headroom. Expected on single-replica dev deployments.

In production, check for crash-looping pods or a Deployment with `replicas: 1`. Raise to 2
(or 3) and confirm the pod topology spread constraints are satisfiable on your cluster.

---

## Records dropped (window truncated)

**Symptom:** `GenaiOtelBridgeWindowTruncatedDroppingRecords` fires.

The LangSmith `runs` loop hit its `max_pages_per_window` limit before draining all records in a
window. Records beyond the page cap were dropped with a counted gap. The dropped count is not known
precisely (the loop stops at the cap).

**Fix:** raise `settings.max_pages_per_window`, or reduce `settings.window` to process smaller
windows per cycle.

The Portkey `logs_export` loop never emits `window_truncated`. When a window needs more pages than
`max_pages_per_window` it parks the window (`reason="window_oversize"`, alerting through
`GenaiOtelBridgeExportPipelineDataIncomplete`) and stops advancing. **Fix:** follow the
[parked window runbook](alerts.md#genaiotelbridgeexportpipelinedataincomplete).

---

## Samples skipped (too old)

**Symptom:** `GenaiOtelBridgeDataLoss` fires with `reason="too_old"`.

Samples from long-outage backfill are older than Mimir's `out_of_order_time_window` (default
2 hours on Grafana Cloud). The bridge cannot emit them and skips them with a counted gap.

**Fix:** request Grafana Support to raise `out_of_order_time_window` on your Mimir tenant
to match the intended max downtime SLA (GS2). Until then, data from outages longer than the
current window cannot be recovered.

---

## Buckets revised after settle

**Symptom:** `GenaiOtelBridgeBucketRevisedAfterSettle` fires. `genai_otel_bridge_bucket_revised_after_settle_total`
is growing.

Portkey analytics buckets are still changing value after the configured `bucket_settle`
window. Because Mimir cannot overwrite an already-emitted `(series, timestamp, value)`, the
revisions cannot be corrected — they are counted but not re-emitted.

**Fix:** check `genai_otel_bridge_bucket_revised_after_settle_age_seconds` histogram for the p95
of observed revision ages. Increase `analytics.settle_delay` in Portkey v2 or `bucket_settle`
on the unversioned `analytics` loop to cover at least
the p95 age. This delays the reporting horizon slightly but eliminates under-counting.

---

## Content governance rejection at startup

**Symptom:** the bridge exits at startup with an error about a field being hard-denied.

A `logs_export.extra_record_fields` or `logs_export.extra_indexed_fields` entry in Portkey v2,
or the corresponding `settings` entry on an unversioned loop, contains
a field from the hard-denied content floor: `gen_ai.*`, `input.value`, `output.value`,
`request`, `response`, `inputs`, `outputs`, `messages`, `prompts`, `completion`, `completions`, `inputs_preview`, `outputs_preview`, `metadata`, or `portkeyHeaders`.

For [LangSmith runs](langsmith.md#optional-record-fields), both opt-in lists also reject
`share_token`, `inputs_s3_urls`, `outputs_s3_urls` and the `*_or_signed_url` fields.

**Fix:** remove the field named in the error from the opt-in list. These fields cannot be emitted.

See [Content Governance](./governance.md) for the full model.

---

## Checkpoint corruption

**Symptom:** a corrupt file checkpoint prevents startup, or a loop reports a checkpoint load failure
and inspection of its ConfigMap entry confirms corruption. A runtime `error.type=backend` alone does
not identify corruption.

**For the ConfigMap backend:** if a loop cannot read its watermark, it skips that tick without
stopping the bridge. The bridge does not overwrite a corrupt watermark. Delete only the affected
data key from the `genai-otel-bridge-checkpoints` ConfigMap. When the loop next loads that key,
it starts without a saved watermark. Other loops keep their checkpoints.

**For the file backend:** a corrupt checkpoint file prevents startup. Stop the bridge if it is
running. Move the corrupt file at the path set by `-checkpoint-file` aside, then restart the
bridge with the same settings. Check that `/readyz` returns HTTP 200. The response body is empty,
so check the status code. Every loop using the file starts without a saved watermark. Do not
use the file backend in production HA mode.

**After either reset:** affected loops follow their first-run behaviour. Portkey analytics
looks back by `bootstrap_lookback`. Portkey `logs_export` and LangSmith `runs` look back one
configured window instead. These lookbacks are subject to backfill limits. Data older than a
loop's new starting point is not recovered.

---

## Self-obs metrics absent

**Symptom:** `genai_otel_bridge_*` metrics are absent from the self-obs stack.

Confirm `emit.self` (optional — when unset it falls back to `emit.telemetry`) points to the
correct OTLP endpoint. The self-obs resource identity uses a distinct `service.namespace` from
the product telemetry, so they can be routed to different stacks. If only the self-obs endpoint
is missing data, check its OTLP endpoint, port, and credentials separately from the product
endpoint.

---

## Tenant blocked

**Symptom:** [GenaiOtelBridgeTenantBlocked](./alerts.md#genaiotelbridgetenantblocked) fires, or
`genai_otel_bridge_tenant_blocked{tenant, reason}` is 1.

- `reason="secret_unreadable"`: a file named by the tenant's `token_file` or `value_file` is missing,
  empty or too large in `genai-otel-bridge-tenant-<tenant id>`. The log line names the tenant and the
  file, never a value.
- `reason="duplicate_key"`: two targets share a source API key. The log line names their pipeline ids.

Fix the Secret, then restart the pods: a Secret change does not restart them
([Secrets and the restart command](./multi-tenancy.md#secrets-and-the-restart-command)). A blocked tenant has no
loops, so it has no lag series.

---

## Scope mismatched or unverified

**Symptom:** a tenant's pipeline emits nothing and `genai_otel_bridge_scope_state` shows
`mismatched` or `unverified`.

- **Mismatched:** the key reads a workspace other than the configured scope. Correct the key in the
  tenant's Secret and restart the pods. Data older than the lookback when it ends is counted as
  skipped.
- **Unverified:** the workspace has had no traffic in seven days under this key. It starts by itself
  when traffic arrives.
- **Leader absent on a new install:** [GenaiOtelBridgeLeaderAbsent](./alerts.md#genaiotelbridgeleaderabsent)
  fires while no tenant has matched yet. It clears after the first match.

See [Idle and mismatched tenants](./multi-tenancy.md#idle-and-mismatched-tenants).

---

## See also

- [Alerts & Runbooks](./alerts.md) — alert rule runbooks
- [High Availability](./high-availability.md) — leader election and failover
- [Content Governance](./governance.md) — field governance model
- [Configuration](./configuration.md) — config reference
- [`docs/DESIGN.md §6`](DESIGN.md) — full F1–F47 failure taxonomy
