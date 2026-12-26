---
title: Alerts & Runbooks
description: Bundled self-observability alert rules for genai-otel-bridge, with runbooks for each.
kind: guide
reader: operator
---

# Alerts & Runbooks

genai-otel-bridge ships 21 self-observability alert rules under
`deploy/grafana/self-obs/alertrule-*.yaml`. The rules query self-observability metrics
directly (no recording-rule dependency) and use `noDataState: Ok` so the healthy case (no
series at all) never fires spuriously.

Push the entire `self-obs/` directory to apply them:

```bash
gcx resources push -p deploy/grafana/self-obs --context self-obs-stack
```

---

## Alert summary

| Alert | Severity | When it fires |
|-------|----------|---------------|
| [GenaiOtelBridgeLeaderAbsent](#genaiotelbridgeleaderabsent) | critical | No last-success series for 15m, or no replica reports leadership |
| [GenaiOtelBridgePollerStale](#genaiotelbridgepollerstale) | warning | A loop is staler than 2× its own 6h baseline AND > 300s, or older than 3h |
| [GenaiOtelBridgeEmitFailing](#genaiotelbridgeemitfailing) | critical | Fatal emit errors in the last 10m |
| [GenaiOtelBridgeAuthErrors](#genaiotelbridgeautherrors) | critical | Upstream returned 401/403 (credential failure) |
| [GenaiOtelBridgeUpstreamErrorBudget](#genaiotelbridgeupstreamerrorbudget) | warning | > 20% of requests to an upstream target are errors |
| [GenaiOtelBridgeWindowTruncatedDroppingRecords](#genaiotelbridgewindowtruncateddroppingrecords) | warning | The LangSmith `runs` loop truncated a window; records were dropped |
| [GenaiOtelBridgeExportPipelineDataIncomplete](#genaiotelbridgeexportpipelinedataincomplete) | critical | A Portkey export job failed or remained stuck, or a `logs_export` window is parked as oversize |
| [GenaiOtelBridgeWorkspaceScopePermissionDenied](#genaiotelbridgeworkspacescopepermissiondenied) | critical | A credential does not match the configured workspace scope |
| [GenaiOtelBridgeDataLoss](#genaiotelbridgedataloss) | warning | Samples skipped for a real-loss reason (too-old / duplicate) |
| [GenaiOtelBridgeBucketRevisedAfterSettle](#genaiotelbridgebucketrevisedaftersettle) | warning | > 30 settled buckets/h still changing after the settle delay |
| [GenaiOtelBridgeQueueBackpressure](#genaiotelbridgequeuebackpressure) | warning | Emit cannot keep up with collect (queue depth > 0 for 15m) |
| [GenaiOtelBridgeWindowLagGrowing](#genaiotelbridgewindowlaggrowing) | warning | A loop still commits but its window lag has grown more than 30m above its own best of the last 7d |
| [GenaiOtelBridgeCardinalitySpike](#genaiotelbridgecardinalityspike) | warning | Sustained creation of new label-value combinations on a series |
| [GenaiOtelBridgeLoopDegraded](#genaiotelbridgeloopdegraded) | warning | A loop has been held in the degraded state for 15m |
| [GenaiOtelBridgePartialSuccessRejected](#genaiotelbridgepartialsuccessrejected) | warning | The gateway rejected records inside a 200 `partial_success` response |
| [GenaiOtelBridgeNoStandby](#genaiotelbridgenostandby) | warning | Fewer than 2 replicas self-reporting |
| [GenaiOtelBridgeMemoryNearLimit](#genaiotelbridgememorynearlimit) | warning | Heap in use above 85% of the Go memory limit for 15m |
| [GenaiOtelBridgeScopeMismatched](#genaiotelbridgescopemismatched) | critical | A pipeline's credential belongs to a different upstream scope than its target's |
| [GenaiOtelBridgeTenantBlocked](#genaiotelbridgetenantblocked) | critical | A tenant cannot run: unreadable secret or a duplicate API key |
| [GenaiOtelBridgeScopeAssertionErrors](#genaiotelbridgescopeassertionerrors) | warning | Every scope assertion for a pipeline has ended in an error for 30m |
| [GenaiOtelBridgeScopeUnverified](#genaiotelbridgescopeunverified) | info | A pipeline has been unverified for 24h |

`GenaiOtelBridgeLeaderAbsent` and `GenaiOtelBridgePollerStale` are complementary:
*absent* means no series at all (leader gone); *stale* means the series is present but
ageing past its own normal baseline (leader wedged or loop stuck).

---

## Runbooks

### GenaiOtelBridgeLeaderAbsent

**Severity:** critical

**Fires when:** `absent_over_time(io_m7kni_exporter_collector_last_success_timestamp_seconds[15m])` is true,
or no replica reports leadership in the last 5 minutes, for 10 minutes.

**What to check:**

1. Check that the Deployment is running: `kubectl get pods -l app=genai-otel-bridge`
2. Check pod logs for startup errors: `kubectl logs -l app=genai-otel-bridge`
3. Check that the Kubernetes Lease exists: `kubectl get lease genai-otel-bridge-leader`
4. Check OTLP egress — the pod must reach the configured OTLP endpoint on port 443. If
   `genai_otel_bridge_emit_errors_total` is non-zero, the source APIs may be reachable but
   the OTLP endpoint is blocked.
5. Check RBAC — the pod's ServiceAccount must be able to `get`/`update` the Lease and
   the `genai-otel-bridge-checkpoints` ConfigMap.

**Note:** the absence condition does not require the loop to have run previously. On a fresh deployment,
it clears after the first commit with a non-zero watermark.

See also: [Troubleshooting](./troubleshooting.md), [High Availability](./high-availability.md).

---

### GenaiOtelBridgePollerStale

**Severity:** warning

**Fires when:** either arm holds for 15 minutes:

- **Relative arm:** a loop's last-success age exceeds **2× its own trailing-6h p90 baseline AND
  > 300 seconds**.
- **Absolute arm:** a loop's last-success age exceeds **10800 seconds (3 hours)**.

This rule is **self-relative** — each loop's threshold is derived from its own recent behaviour.
Log-export loops (`logs_export`, `runs`) legitimately take tens of minutes per cycle; the
self-relative threshold avoids false positives on those loops while remaining sensitive to
a genuinely stuck snapshot loop (`sessions`). The relative arm cannot hold through a long stall:
after about 36 minutes the trailing p90 is itself a stalled sample and the condition turns false at
about 72 minutes of stall. The 3-hour absolute arm sits above the slowest healthy sawtooth and keeps the
alert firing until the loop recovers. It also catches a parked `logs_export` window
(`window_oversize`), where the counter fires only once.

**What to check:**

1. Which loop is stale? Check `genai_otel_bridge_window_lag_seconds` labelled by `source` (the
   configured `source_instance`) and `io_m7kni_exporter_collector_name`. A fan-out `logs_export` instance carries its use case in
   `io_m7kni_exporter_collector_name` (`logs_export,api_key_use_case=<slug>`).
2. Check `genai_otel_bridge_emit_errors_total` for that loop — failed emits prevent watermark advancement.
3. Check `genai_otel_bridge_upstream_request_duration_seconds` — slow source API responses increase
   collect time, which can cause the window lag to grow.
4. Check `genai_otel_bridge_queue_depth_ratio` — 1 means a batch is in flight; held at 1 the emit is
   slow or failing, and the loop collects nothing new until it finishes.
5. For `runs` or `logs_export` with no errors but a steadily rising lag, the loop may be at its
   throughput ceiling: raise `limits.max_catchup_per_tick` or shorten `logs_export.interval` in
   Portkey v2; in unversioned configuration, raise `governance.max_catchup_per_tick` or shorten `cadence` (shrinking
   `window` does not help). See [LangSmith](./langsmith.md#throughput-ceiling) and
   [Portkey](./portkey.md#throughput-ceiling).
6. For Portkey exports, check whether the [shared download limit](portkey-configuration.md#limit-work-across-tenants)
   or the [ConfigMap save interval](high-availability.md#backends) is slowing progress.

See also: [Troubleshooting — stale watermark](./troubleshooting.md#stale-watermark-and-window-lag).

---

### GenaiOtelBridgeEmitFailing

**Severity:** critical

**Fires when:** fatal emit errors (`retryable_exhausted`, `checkpoint_*`, `bad_encoding`,
`unknown_4xx`) appear in the last 10 minutes. Benign upstream-collect retries are excluded.
(`unknown_4xx` is the terminal-halt kind for an unrecognised request-level 4xx such as a bad
token — the loop halts+degrades rather than silently re-pulling forever, so it must alert.)

**What to check:**

1. Check pod logs for OTLP error messages.
2. Check that the OTLP endpoint is reachable and accepting data.
3. If `bad_encoding` errors appear, this indicates a bug in the OTLP encoder — file an issue.
4. If `checkpoint_*` errors appear, check access to the checkpoint store and whether its data is corrupt. See
   [checkpoint failures](troubleshooting.md#stale-watermark-and-window-lag).
5. If `unknown_4xx` errors appear, the gateway is rejecting requests at the request level (e.g. an
   invalid/expired token or a permission problem) — check the emit credentials and endpoint.

See also: [Troubleshooting](./troubleshooting.md).

---

### GenaiOtelBridgeAuthErrors

**Severity:** critical

**Fires when:** `increase(genai_otel_bridge_auth_errors_total[10m]) > 0` — the upstream source API
returned a 401 or 403 response.

**What to check:**

1. Check which `source` label is on the metric — it identifies which source's credential is failing.
2. Verify the API key / secret for that source is correct and not expired.
3. Check that the Kubernetes Secret or environment variable containing the credential is mounted
   correctly in the pod.
4. If the error started recently after a deployment, check for a config change that may have
   altered the credential reference.

See also: [Troubleshooting — auth errors](./troubleshooting.md#auth-errors-401403).

---

### GenaiOtelBridgeUpstreamErrorBudget

**Severity:** warning

**Fires when:** more than 20% of requests to an upstream `target` are 4xx/5xx or errors
(including timeouts) over 10 minutes.

**What to check:**

1. Check `genai_otel_bridge_upstream_request_duration_seconds` labelled by `target` and
   `status_class` for the error distribution.
2. Distinguish between 401/403 (credential failure → `GenaiOtelBridgeAuthErrors` fires too),
   429 (quota exceeded — the loop backs off automatically), and 5xx (upstream outage).
3. Check the upstream platform status page for incidents.
4. If the errors are sustained, check that the configured `base_url` is correct.

---

### GenaiOtelBridgeWindowTruncatedDroppingRecords

**Severity:** warning

**Fires when:** a source loop truncates a window, for example when LangSmith `runs` reaches
its page cap. The loop advances past undrained records with a counted gap. A Portkey `logs_export`
window that is too large is parked instead (see
[GenaiOtelBridgeExportPipelineDataIncomplete](#genaiotelbridgeexportpipelinedataincomplete)).

**Query:** see the [bundled window-truncation rule](https://github.com/rknightion/genai-otel-bridge/blob/main/deploy/grafana/self-obs/alertrule-window-truncated.yaml).
It groups by source and loop and keeps tenant and pipeline when present.

**What to check:** find the affected `source` and `io_m7kni_exporter_collector_name`. Raise the loop's page cap or narrow
its scope or window. The number of undrained records is unknown because the loop stops at the cap.

---

### GenaiOtelBridgeExportPipelineDataIncomplete

**Severity:** critical

**Fires when:** `genai_otel_bridge_source_data_incomplete_total` increases for `reason=export_failed`,
`reason=export_stuck` or `reason=window_oversize`. For the first two the export-job lifecycle cannot
produce the target's data. `window_oversize` means a Portkey `logs_export` window needed more pages
than `logs_export.max_pages_per_window` in Portkey v2 or `settings.max_pages_per_window` in
unversioned configuration: the loop fires the counter once, parks the window and stops
advancing until a setting changes the window. The parked logs keep ageing. On recovery, logs older than
`max_backfill` are skipped and reported as `backfill_skipped`. If the first window is parked, there is
no saved position: recovery plans a new window from the current time and also reports the span before
its new start as `backfill_skipped`, even if that span is within `max_backfill`.
With a saved position, raising `max_backfill` can also clear a block if it brings an earlier start
within reach. The new window can still exceed the page limit.

**Query:** see the [bundled incomplete-export rule](https://github.com/rknightion/genai-otel-bridge/blob/main/deploy/grafana/self-obs/alertrule-export-pipeline-data-incomplete.yaml).
It groups by tenant, pipeline, source, loop and reason. A metadata field omitted by
policy or a byte limit does not fire this alert. Use the
[metadata counters](./troubleshooting.md#missing-portkey-metadata) for that diagnosis.

**What to check:** inspect the export-job status, then its retry and backoff behaviour. The `io_m7kni_exporter_collector_name` and
`reason` labels distinguish a failed export from a stuck one.

For `reason=window_oversize`, shrink `logs_export.window` in Portkey v2 or `settings.window`
on the unversioned `logs_export` loop to less than the length given in the error. Raising
`max_pages_per_window` is not the remedy here. If the reported length is no greater than `settle`, also
reduce `settle` to less than the new `window`, or validation rejects the configuration. A shorter settle
delay can miss late-arriving logs. The counter fires once per park, so use `GenaiOtelBridgePollerStale`
for the lasting signal that the loop is not advancing.

---

### GenaiOtelBridgeWorkspaceScopePermissionDenied

**Severity:** critical

**Fires when:** `genai_otel_bridge_source_capability_total` increases with
`graph="workspace_scope",state="permission-denied"`. The loop refuses to emit until the configured
credential and expected workspace scope agree.

**Query:** see the [bundled workspace-scope rule](https://github.com/rknightion/genai-otel-bridge/blob/main/deploy/grafana/self-obs/alertrule-workspace-scope-permission-denied.yaml).
It groups by source and loop.

**What to check:** compare the configured expected workspace scope with the credential, especially
after a key rotation. `endpoint-absent` and `plan-unsupported` are valid capability states but currently
producerless; a single 404 cannot distinguish them, so use the observed capability series and its
steady versus intermittent pattern as query-time judgement.

---

### GenaiOtelBridgeDataLoss

**Severity:** warning

**Fires when:** samples are being skipped for a real-loss reason: `too_old` (sample outside
Mimir's accept window), `payload_too_large` (413 on a minimal chunk), or
`duplicate_timestamp`. Benign reasons are excluded.

**What to check:**

1. **`too_old`:** the sample is outside Mimir's `out_of_order_time_window`. Either the
   loop's `max_backfill` exceeds the Mimir window, or the stack's OOO window is too small
   for the intended max downtime. Request Grafana Support to raise it (GS2).
2. **`payload_too_large`:** the minimum emit chunk exceeds the gateway's payload limit.
   Reduce `chunk_max_records` on the relevant logs loop.
3. **`duplicate_timestamp`:** two sources are writing to the same `(series, timestamp)`.
   Check for overlapping series names across sources — this is caught at startup but can
   appear after config changes.

---

### GenaiOtelBridgeBucketRevisedAfterSettle

**Severity:** warning

**Fires when:** more than 30 settled buckets per hour are still changing value after
the settle delay - the late-arrival lag for the analytics loop exceeds the current setting.

**What to check:**

1. Check `genai_otel_bridge_bucket_revised_after_settle_age_seconds` histogram for the p95
   of observed revision ages. Set `analytics.settle_delay` in Portkey v2 or `bucket_settle` in
   unversioned configuration to at least the p95 value.
2. Increasing the settle delay delays the reporting horizon slightly but eliminates
   under-counting. Metrics cannot be re-emitted once settled.

See also: [Portkey — bucket settle](./portkey.md#bucket-settle-and-watermark).

---

### GenaiOtelBridgeWindowLagGrowing

**Severity:** warning

**Fires when:** the lowest `genai_otel_bridge_window_lag_seconds` of a loop over the last 2 hours is more
than 30 minutes above its lowest over the last 7 days, for 15 minutes.

The loop still commits, so its last success stays fresh, but it is slower than the data arrives. The
exporter does not publish each loop's settle time, window or cadence, so the rule compares a loop with
itself. The rule selects the leader by joining on `service_instance_id`, because a replica that loses
leadership keeps exporting its last value. Your backend must expose that label on both the lag and leader
series for the selection to distinguish replicas. A long `bucket_settle` cancels out. Disabled loops and
tenant pipelines without a matched scope are left out.

**Limits:** a window or cadence longer than 2 hours needs a longer short range in the rule. Raising a loop's
settle time by more than 30 minutes fires the alert until the old low point is 7 days old, so silence it.

**What to check:** upstream request latency, `genai_otel_bridge_queue_depth_ratio` and the loop's
throughput ceiling (`max_catchup_per_tick`, `cadence`). Data older than `max_backfill` is skipped.

---

### GenaiOtelBridgeQueueBackpressure

**Severity:** warning

**Fires when:** `genai_otel_bridge_queue_depth_ratio > 0` is sustained for 15 minutes — one
batch has been in flight for the whole period, so its emit is slow or failing. Collection is
single-flight with the emit: at most one batch is ever queued or in flight per loop, so the gauge
is 1 while that batch is emitted and committed, else 0. `queue.max_batches` buffers nothing.

**What to check:**

1. Check `genai_otel_bridge_emit_errors_total` — repeated emit errors (OTLP 5xx / timeout)
   hold the batch in flight while the emitter retries.
2. Check the OTLP endpoint latency — slow responses reduce emit throughput.
3. Under sustained outage, `window_lag` rises and `GenaiOtelBridgePollerStale` will eventually
   fire. On recovery, the loop resumes from its watermark — bounded by `max_backfill`.

---

### GenaiOtelBridgeCardinalitySpike

**Severity:** warning

**Fires when:** new label-value combinations are being created at a sustained rate on a
series — a cardinality early warning.

**What to check:**

1. Check `genai_otel_bridge_new_label_values_total` labelled by `series` to identify which
   metric is growing.
2. Check whether a high-cardinality field was added to `fields.allow_label_keys` or
   `logs_export.extra_indexed_fields` in Portkey v2, or to `governance.allow_label_keys`
   or `settings.extra_indexed_fields` in unversioned configuration.
3. For the LangSmith `session` label: check that `session_filter` is set to bound the number
   of sessions in scope.
4. Review the [cardinality budget](governance.md#cardinality-governance) - the guard drops over-budget series
   (counted via `genai_otel_bridge_guard_dropped_total`).

See also: [Content Governance](./governance.md#cardinality-governance).

---

### GenaiOtelBridgeLoopDegraded

**Severity:** warning

**Fires when:** `max by (io_m7kni_exporter_collector_name, reason) (genai_otel_bridge_loop_degraded_ratio) == 1` holds for 15 minutes — a
loop has been in the degraded state, with the degrade `reason` label saying why. The gauge has OTLP
unit `1`, so the gateway exposes it as `genai_otel_bridge_loop_degraded_ratio` (the same `_ratio` suffix as
`queue_depth`). It returns to 0 after the clearing commit.

**What to check:**

1. The `reason` label names the degrade cause; match it to the pod logs for that loop.
2. Check `genai_otel_bridge_emit_errors_total` for that loop: an `unknown_4xx` or repeated
   non-retryable emit failure halts and degrades the loop.
3. A degraded loop backs off (10 minutes between attempts), so the error counter ticks rarely;
   this gauge is the non-flapping signal.

---

### GenaiOtelBridgePartialSuccessRejected

**Severity:** warning

**Fires when:** `sum by (plane) (increase(genai_otel_bridge_emit_partial_success_rejected_total[10m])) > 0`.
The OTLP gateway answered 200 but rejected some data points or log records through a `partial_success`
response. The request returned success, so the 4xx reject handling never saw it; this counter is the
alertable signal. The `plane` label says whether metrics or logs were rejected.

**What to check:** the gateway's limits (series cardinality, label length, sample age) and its own
diagnostics for the rejection details. The rate-limited pod warning has `error.type=partial_success`,
`plane` and `rejected`, but does not include the gateway's message. Rejected records are not stored.
The loop advances past them if the rest of the bucket or page is delivered or skipped; a later retryable
failure can cause the whole unit to be retried.
See [delivery counts](telemetry.md#delivery-counts).

When upgrading, update log queries that use `gateway_message` on this warning to use `error.type`,
`plane` or `rejected`. The warning no longer contains `gateway_message`, so those queries will not match.

---

### GenaiOtelBridgeNoStandby

**Severity:** warning

**Fires when:** fewer than 2 replicas are self-reporting `genai_otel_bridge_leader_ratio` (i.e. only 1 replica visible, or none).
Every replica records that gauge from startup (0 standby, 1 leader), so a standby that has never led is still counted.

This alert is expected to fire on intentionally single-replica dev stacks. In production,
fewer than 2 replicas means there is no failover headroom.

**What to check:**

1. Check the Deployment replica count: `kubectl get deploy genai-otel-bridge`
2. Check for pending or crash-looping pods: `kubectl get pods -l app=genai-otel-bridge`
3. On multi-AZ deployments, check that the pod topology spread constraints are satisfiable
   (the chart uses `ScheduleAnyway`, so this should not block scheduling, but it is worth
   verifying).

---

### GenaiOtelBridgeMemoryNearLimit

**Severity:** warning

**Fires when:** `genai_otel_bridge_go_heap_inuse_bytes` is above 85% of `genai_otel_bridge_go_memory_limit_bytes`
(GOMEMLIMIT, set to 0.9 x the container limit) for 15m on any replica. A limit of 0 means none is set and is ignored.

GOMEMLIMIT is a soft target: the container is still OOM-killed at its hard limit.

**What to check:**

1. The LangSmith decode buffers: a page decodes at roughly 2-3x its wire size, one per loop. Lower `page_size` or `max_response_bytes`.
2. The container memory limit (Helm `resources.limits.memory`, ECS task memory) against the number of loops.
3. The [shared Portkey download limit](portkey-configuration.md#limit-work-across-tenants) and chunk size. Lower either to reduce concurrent memory use.

---

## Tenant and pipeline alerts

In the tenant shape the per-pipeline rules group by `tenant, pipeline` as well as `source, io_m7kni_exporter_collector_name`, so each pipeline alerts on its own and the alert labels name the tenant and pipeline. A series with no `tenant` label (a legacy install) is judged exactly as before. `GenaiOtelBridgePollerStale` judges a tenant-shape pipeline only while its scope state is matched; `GenaiOtelBridgeLeaderAbsent` is unchanged, so a new install whose tenants have never matched fires it. The four alerts below are inert until a tenant exists, take the max across replicas and treat no data as healthy.

### GenaiOtelBridgeScopeMismatched

**Severity:** critical (pages)

**Fires when:** `genai_otel_bridge_scope_state{state="mismatched"}` is 1 for a pipeline for 5 minutes.

The pipeline's credential resolves to a different upstream scope than the one configured for its target. The pipeline's loops are degraded (`scope_mismatch`) and nothing is collected or emitted for it. Correct the tenant's credential or target scope; the gate re-asserts every 10 minutes.

### GenaiOtelBridgeTenantBlocked

**Severity:** critical (pages)

**Fires when:** `genai_otel_bridge_tenant_blocked` is 1 for a tenant for 5 minutes.

`reason="secret_unreadable"` means a credential file of the tenant is missing or empty; `reason="duplicate_key"` means two tenants share an API key. None of the tenant's pipelines run until it is fixed.

### GenaiOtelBridgeScopeAssertionErrors

**Severity:** warning

**Fires when:** every scope assertion call for a pipeline ended in `result="error"` (no matched, mismatch or unverifiable result) for 30 minutes.

This covers a pipeline stuck with no result, which the state gauge shows only as unverified. Check the upstream status and the pod logs.

### GenaiOtelBridgeScopeUnverified

**Severity:** info (low)

**Fires when:** `genai_otel_bridge_scope_state{state="unverified"}` is 1 for a pipeline for 24 hours.

A short unverified spell is normal at start-up or during an upstream outage. A full day means the pipeline has not collected; check the credential and the assertion alerts above.

---

## See also

- [Dashboards](./dashboards.md) — the self-obs dashboard and recording rules
- [Telemetry reference](./telemetry.md) - self-observability metric definitions
- [Troubleshooting](./troubleshooting.md) — detailed failure mode guidance
- [High Availability](./high-availability.md) — leader election and failover
