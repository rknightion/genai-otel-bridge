"""Generate the genai-otel-bridge self-observability dashboard as a gcx v2 Dashboard manifest.

Tracked generator (committed). Emits deploy/grafana/self-obs/dashboard-self-obs.yaml.
Run from the repository root: uv run --locked python deploy/grafana/self-obs/gen_dashboard.py

v2 schema: dashboard.grafana.app/v2 with a TabsLayout (one tab per signal group) and
AutoGridLayout inside each tab (responsive — no hand-placed x/y). Per-loop staleness is
shown self-relative via the genai_otel_bridge:freshness_ratio recording rule (>1 = staler than the
loop's own trailing-6h baseline) so a single colour scale serves every loop regardless of
its natural cadence. Multi-datasource: Prometheus (${datasource}), Loki (${loki}, the
poller's own stdout) and Pyroscope (${pyroscope}, the poller's own profiles).
"""

import json
import sys

PROM = "${datasource}"
LOKI = "${loki}"
PYRO = "${pyroscope}"

# [#387] $loop offers BASE loop names: its regex keeps the part before a comma, so a fan-out
# logs_export instance ("logs_export,api_key_use_case=<slug>" on the runner-fed metrics) is offered
# as "logs_export". Runner-fed metrics match the base name plus an optional ",..." suffix (LOOP);
# hook-fed instruments (bucket_revised_after_settle*, source_capability, source_data_incomplete,
# metadata_*, auth_errors) keep the bare Key().Loop and match it exactly (HOOK_LOOP). Selecting a loop therefore
# shows both kinds. TestDashboardLoopFilterMatchesEveryInstrument (internal/selfobs) checks every
# selector against the label each metric really carries.
LOOP = '{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"}'
HOOK_LOOP = '{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop"}'
# Only the leader's lag counts: a replica that loses the lease keeps exporting the last lag it recorded.
LAG = (
    "genai_otel_bridge_window_lag_seconds"
    + LOOP
    + " and on (service_instance_id) (genai_otel_bridge_leader_ratio == 1)"
)
RI = "$__rate_interval"
# The poller's OWN operational logs (Go slog -> stdout -> Alloy -> Loki). This is the
# integrator process, NOT the high-volume republished product logs (service_namespace=genai-otel-bridge).
SELF_LOGS = (
    '{namespace=~"$namespace", service_name="genai-otel-bridge", container="genai-otel-bridge"}'
)


# --------------------------------------------------------------------------- queries
def q(expr, legend="__auto", refid="A", instant=False, fmt="time_series"):
    return {
        "kind": "PanelQuery",
        "spec": {
            "hidden": False,
            "refId": refid,
            "query": {
                "kind": "DataQuery",
                "group": "prometheus",
                "version": "v0",
                "datasource": {"name": PROM},
                "spec": {
                    "editorMode": "code",
                    "expr": expr,
                    "legendFormat": legend,
                    "range": not instant,
                    "instant": instant,
                    "exemplar": False,
                    "format": fmt,
                },
            },
        },
    }


def lq(expr, refid="A", queryType="range"):
    return {
        "kind": "PanelQuery",
        "spec": {
            "hidden": False,
            "refId": refid,
            "query": {
                "kind": "DataQuery",
                "group": "loki",
                "version": "v0",
                "datasource": {"name": LOKI},
                "spec": {
                    "editorMode": "code",
                    "expr": expr,
                    "queryType": queryType,
                    "maxLines": 1000,
                },
            },
        },
    }


def pq(
    profile_type,
    refid="A",
    queryType="metrics",
    label_selector='{service_name="genai-otel-bridge"}',
    group_by=None,
):
    return {
        "kind": "PanelQuery",
        "spec": {
            "hidden": False,
            "refId": refid,
            "query": {
                "kind": "DataQuery",
                "group": "grafana-pyroscope-datasource",
                "version": "v0",
                "datasource": {"name": PYRO},
                "spec": {
                    "profileTypeId": profile_type,
                    "labelSelector": label_selector,
                    "groupBy": group_by or [],
                    "queryType": queryType,
                },
            },
        },
    }


# --------------------------------------------------------------------------- panels
def _ts_fieldconfig(unit, fillop, thresholds=None):
    custom = {
        "drawStyle": "line",
        "lineInterpolation": "linear",
        "lineWidth": 1,
        "fillOpacity": fillop,
        "showPoints": "never",
        "spanNulls": False,
        "axisPlacement": "auto",
    }
    defaults = {"unit": unit, "custom": custom}
    if thresholds:
        custom["thresholdsStyle"] = {"mode": "line"}
        defaults["thresholds"] = {"mode": "absolute", "steps": thresholds}
        defaults["color"] = {"mode": "thresholds"}
    return {"defaults": defaults, "overrides": []}


def ts(
    pid, title, desc, unit, targets, *, fillop=10, placement="bottom", calcs=None, thresholds=None
):
    calcs = calcs or ["lastNotNull", "max"]
    qs = [q(expr, legend, chr(ord("A") + i)) for i, (expr, legend) in enumerate(targets)]
    return {
        "kind": "Panel",
        "spec": {
            "id": pid,
            "title": title,
            "description": desc,
            "links": [],
            "data": {
                "kind": "QueryGroup",
                "spec": {"queries": qs, "queryOptions": {}, "transformations": []},
            },
            "vizConfig": {
                "kind": "VizConfig",
                "group": "timeseries",
                "spec": {
                    "options": {
                        "legend": {
                            "displayMode": "table",
                            "placement": placement,
                            "showLegend": True,
                            "calcs": calcs,
                        },
                        "tooltip": {"mode": "multi", "sort": "desc"},
                    },
                    "fieldConfig": _ts_fieldconfig(unit, fillop, thresholds),
                },
            },
        },
    }


def stat(
    pid,
    title,
    desc,
    expr,
    unit,
    *,
    color="value",
    graph="none",
    steps_=None,
    mappings=None,
    viz="stat",
):
    fd = {
        "unit": unit,
        "color": {"mode": "thresholds"},
        "thresholds": {"mode": "absolute", "steps": steps_ or [{"color": "text", "value": None}]},
    }
    if mappings:
        fd["mappings"] = mappings
    opts = {
        "colorMode": color,
        "graphMode": graph,
        "justifyMode": "auto",
        "textMode": "auto",
        "reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
        "wideLayout": True,
        "showPercentChange": False,
    }
    if viz == "gauge":
        opts = {
            "reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False},
            "showThresholdLabels": False,
            "showThresholdMarkers": True,
        }
    return {
        "kind": "Panel",
        "spec": {
            "id": pid,
            "title": title,
            "description": desc,
            "links": [],
            "data": {
                "kind": "QueryGroup",
                "spec": {
                    "queries": [q(expr, "", "A", instant=True)],
                    "queryOptions": {},
                    "transformations": [],
                },
            },
            "vizConfig": {
                "kind": "VizConfig",
                "group": viz,
                "spec": {"options": opts, "fieldConfig": {"defaults": fd, "overrides": []}},
            },
        },
    }


def logs_panel(pid, title, desc, expr):
    return {
        "kind": "Panel",
        "spec": {
            "id": pid,
            "title": title,
            "description": desc,
            "links": [],
            "data": {
                "kind": "QueryGroup",
                "spec": {"queries": [lq(expr)], "queryOptions": {}, "transformations": []},
            },
            "vizConfig": {
                "kind": "VizConfig",
                "group": "logs",
                "spec": {
                    "options": {
                        "showTime": True,
                        "showLabels": False,
                        "wrapLogMessage": True,
                        "prettifyLogMessage": False,
                        "enableLogDetails": True,
                        "dedupStrategy": "none",
                        "sortOrder": "Descending",
                    },
                    "fieldConfig": {"defaults": {}, "overrides": []},
                },
            },
        },
    }


def loki_ts(pid, title, desc, unit, targets, *, placement="bottom"):
    qs = [lq(expr, chr(ord("A") + i)) for i, (expr, _legend) in enumerate(targets)]
    # legend comes from the LogQL aggregation labels
    return {
        "kind": "Panel",
        "spec": {
            "id": pid,
            "title": title,
            "description": desc,
            "links": [],
            "data": {
                "kind": "QueryGroup",
                "spec": {"queries": qs, "queryOptions": {}, "transformations": []},
            },
            "vizConfig": {
                "kind": "VizConfig",
                "group": "timeseries",
                "spec": {
                    "options": {
                        "legend": {
                            "displayMode": "table",
                            "placement": placement,
                            "showLegend": True,
                            "calcs": ["lastNotNull", "max"],
                        },
                        "tooltip": {"mode": "multi", "sort": "desc"},
                    },
                    "fieldConfig": _ts_fieldconfig(unit, 30),
                },
            },
        },
    }


def pyro_ts(pid, title, desc, unit, profile_type):
    return {
        "kind": "Panel",
        "spec": {
            "id": pid,
            "title": title,
            "description": desc,
            "links": [],
            "data": {
                "kind": "QueryGroup",
                "spec": {
                    "queries": [pq(profile_type, queryType="metrics")],
                    "queryOptions": {},
                    "transformations": [],
                },
            },
            "vizConfig": {
                "kind": "VizConfig",
                "group": "timeseries",
                "spec": {
                    "options": {
                        "legend": {
                            "displayMode": "list",
                            "placement": "bottom",
                            "showLegend": True,
                        },
                        "tooltip": {"mode": "multi", "sort": "desc"},
                    },
                    "fieldConfig": _ts_fieldconfig(unit, 20),
                },
            },
        },
    }


def pyro_flame(pid, title, desc, profile_type):
    return {
        "kind": "Panel",
        "spec": {
            "id": pid,
            "title": title,
            "description": desc,
            "links": [],
            "data": {
                "kind": "QueryGroup",
                "spec": {
                    "queries": [pq(profile_type, queryType="profile")],
                    "queryOptions": {},
                    "transformations": [],
                },
            },
            "vizConfig": {
                "kind": "VizConfig",
                "group": "flamegraph",
                "spec": {"options": {}, "fieldConfig": {"defaults": {}, "overrides": []}},
            },
        },
    }


# --------------------------------------------------------------------------- helpers
def steps(*pairs):
    return [{"color": c, "value": v} for v, c in pairs]


HEALTHY_MAP = [
    {
        "type": "value",
        "options": {
            "1": {"text": "HEALTHY", "color": "green", "index": 1},
            "0": {"text": "STALE", "color": "red", "index": 0},
        },
    }
]
PRESENT_MAP = [
    {"type": "value", "options": {"1": {"text": "PRESENT", "color": "green", "index": 0}}},
    {
        "type": "special",
        "options": {"match": "null", "result": {"text": "ABSENT", "color": "red", "index": 1}},
    },
]
RATIO_STEPS = steps((None, "green"), (1.5, "yellow"), (2, "red"))
RATIO_LINES = steps((None, "green"), (1, "blue"), (2, "red"))

elements = {}


def add(p):
    elements[f"panel-{p['spec']['id']}"] = p


# === Tab: Overview / SLO =====================================================
add(
    stat(
        100,
        "Loops healthy",
        "HEALTHY when no selected loop is staler than 2x its OWN 6h baseline (max freshness_ratio < 2) AND none is older than the 3h absolute ceiling of GenaiOtelBridgePollerStale (a long stall absorbs the self-relative baseline, so the ratio alone turns green again). Self-relative — won't read STALE just because a slow log-export loop is legitimately tens of minutes behind. Needs the recording rules pushed.",
        '(max(genai_otel_bridge:freshness_ratio{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"}) < bool 2) * (max(time() - max by (tenant, pipeline, source, io_m7kni_exporter_collector_name) (io_m7kni_exporter_collector_last_success_timestamp_seconds{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"})) < bool 10800)',
        "none",
        color="background",
        steps_=steps((None, "red"), (1, "green")),
        mappings=HEALTHY_MAP,
    )
)
add(
    stat(
        101,
        "Leader present",
        "1 (PRESENT) if any selected loop exported a timestamp in the last 15m. ABSENT => leader gone / never emitted (distinct from stale). Inline — no recording rule required.",
        'max(present_over_time(io_m7kni_exporter_collector_last_success_timestamp_seconds{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"}[15m]))',
        "none",
        color="background",
        steps_=steps((None, "red"), (1, "green")),
        mappings=PRESENT_MAP,
    )
)
add(
    stat(
        102,
        "Replicas emitting",
        "Distinct service_instance_id self-reporting genai_otel_bridge_leader_ratio (every replica records it from startup). <2 => no standby (GenaiOtelBridgeNoStandby). 2 is the healthy HA steady state.",
        "count(max by (service_instance_id) (last_over_time(genai_otel_bridge_leader_ratio[5m])))",
        "short",
        color="value",
        steps_=steps((None, "red"), (2, "green")),
    )
)
add(
    stat(
        103,
        "Worst freshness ratio",
        "max(genai_otel_bridge:freshness_ratio): each loop's staleness over its OWN trailing-6h p90 baseline. <1.5 normal, >2 = much staler than this loop's normal. Uniform scale across loops of any cadence. Needs the recording rules pushed.",
        'max(genai_otel_bridge:freshness_ratio{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"})',
        "none",
        color="background",
        graph="area",
        steps_=RATIO_STEPS,
    )
)
add(
    stat(
        104,
        "Max window lag",
        "now - watermark frontier on the leader, worst loop. Floors at ~bucket_settle+cadence by design; a sustained rise = a loop falling behind.",
        f"max({LAG})",
        "s",
        color="value",
        graph="area",
        steps_=steps((None, "green"), (1800, "yellow"), (3600, "red")),
    )
)
add(
    stat(
        105,
        "Fatal emit errors (1h)",
        "sum(increase(genai_otel_bridge_emit_errors_total{kind!='collect'}[1h])) — fatal kinds only (retryable_exhausted / checkpoint_* / bad_encoding); the benign upstream-fetch 'collect' retries are excluded. >0 => emit/commit is failing.",
        '(sum(increase(genai_otel_bridge_emit_errors_total{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?",kind!="collect"}[1h])) or vector(0))',
        "short",
        color="background",
        steps_=steps((None, "green"), (1, "red")),
    )
)
add(
    ts(
        110,
        "Freshness ratio by loop (self-relative staleness)",
        "genai_otel_bridge:freshness_ratio per loop. 1.0 = exactly the loop's own 6h-p90 staleness; the lines mark 1 (baseline) and 2 (alert). This is the decoupled, per-loop staleness view — a flat 15m threshold can't serve loops whose normal ranges from ~2m (sessions) to tens of minutes (runs).",
        "none",
        [
            (
                'genai_otel_bridge:freshness_ratio{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"}',
                "{{source}} / {{io_m7kni_exporter_collector_name}}",
            )
        ],
        thresholds=RATIO_LINES,
    )
)
add(
    ts(
        111,
        "Emitted throughput by loop",
        "rate of metric samples (genai_otel_bridge_emitted_total) and log records (genai_otel_bridge_emitted_logs_total) successfully emitted, per loop. Zero across all while data exists upstream => emit broken.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_emitted_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}} samples",
            ),
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_emitted_logs_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}} logs",
            ),
        ],
    )
)

# === Tab: Liveness & leadership ==============================================
add(
    ts(
        120,
        "Window lag by loop",
        "genai_otel_bridge_window_lag_seconds per loop (now - watermark frontier), from the leader only. Flat-low is healthy; a sustained climb means the loop is not advancing its watermark.",
        "s",
        [
            (
                LAG,
                "{{source}} / {{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        121,
        "Last-success age vs each loop's baseline",
        "Solid = time() - last success (age). Dashed = genai_otel_bridge:last_success_age:baseline6h (the loop's own 6h-p90 normal). Age sawtoothing under its baseline is healthy; age pulling away above the baseline is the staleness signal GenaiOtelBridgePollerStale fires on.",
        "s",
        [
            (
                'time() - max by (tenant, pipeline, source, io_m7kni_exporter_collector_name) (io_m7kni_exporter_collector_last_success_timestamp_seconds{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"})',
                "{{source}} / {{io_m7kni_exporter_collector_name}} age",
            ),
            (
                'genai_otel_bridge:last_success_age:baseline6h{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"}',
                "{{source}} / {{io_m7kni_exporter_collector_name}} baseline",
            ),
        ],
    )
)
add(
    ts(
        122,
        "Replicas self-reporting over time",
        "Distinct service_instance_id. 2 = healthy active/passive HA; a drop to 1 = no standby (failover gap risk); a spike >2 sustained = leader overlap.",
        "short",
        [
            (
                "count(max by (service_instance_id) (last_over_time(genai_otel_bridge_leader_ratio[5m])))",
                "replicas",
            )
        ],
        calcs=["lastNotNull", "min"],
    )
)
add(
    stat(
        123,
        "Freshness ratio",
        "Per-loop staleness vs the loop's own 6h baseline (repeats once per selected loop). Green <1.5, red >2.",
        'genai_otel_bridge:freshness_ratio{tenant=~"$tenant",pipeline=~"$pipeline",io_m7kni_exporter_collector_name=~"$loop(,.*)?"}',
        "none",
        viz="gauge",
        steps_=RATIO_STEPS,
    )
)

# === Tab: Emit pipeline ======================================================
add(
    ts(
        130,
        "Emitted samples /s by loop",
        "rate(genai_otel_bridge_emitted_total). Metric data points successfully emitted.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_emitted_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        131,
        "Emitted logs /s by loop",
        "rate(genai_otel_bridge_emitted_logs_total). Log records emitted (logs loops: logs_export, runs).",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_emitted_logs_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        132,
        "Emit errors /s by loop & kind",
        "rate(genai_otel_bridge_emit_errors_total) by kind. 'collect' = benign upstream-fetch retry; retryable_exhausted / checkpoint_* / bad_encoding are fatal (GenaiOtelBridgeEmitFailing).",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name, kind) (rate(genai_otel_bridge_emit_errors_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}} / {{kind}}",
            )
        ],
    )
)
add(
    ts(
        147,
        "Collection duration by loop",
        "io_m7kni_exporter_collector_duration_seconds p95 by loop: the time one fetch from the upstream took, successful or not. Emit time is not included.",
        "s",
        [
            (
                f"histogram_quantile(0.95, sum by (tenant, pipeline, source, io_m7kni_exporter_collector_name) (rate(io_m7kni_exporter_collector_duration_seconds{LOOP}[{RI}])))",
                "{{source}} / {{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        148,
        "Collection errors /s by loop & type",
        "rate(io_m7kni_exporter_collector_errors_total) by error_type. Only the fetch side is counted here; emit and checkpoint failures are in emit errors.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, source, io_m7kni_exporter_collector_name, error_type) (rate(io_m7kni_exporter_collector_errors_total{LOOP}[{RI}]))",
                "{{source}} / {{io_m7kni_exporter_collector_name}} / {{error_type}}",
            )
        ],
    )
)
add(
    ts(
        133,
        "Queue depth by loop",
        "genai_otel_bridge_queue_depth_ratio (OTLP unit-1 gauge; '_ratio' is the OTLP->Prom suffix). 1 while a batch is in flight (collection is single-flight, so never more), else 0. Sustained 1 => the emit is slow or failing (GenaiOtelBridgeQueueBackpressure).",
        "short",
        [
            (
                f"max by (tenant, pipeline, source, io_m7kni_exporter_collector_name) (genai_otel_bridge_queue_depth_ratio{LOOP})",
                "{{source}} / {{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        134,
        "Samples skipped /s (counted gaps) by reason",
        "rate(genai_otel_bridge_samples_skipped_total) by reason. too_old / payload_too_large / duplicate_timestamp = real loss (GenaiOtelBridgeDataLoss); quota_exceeded / backfill_unstorable are benign. The loop advances past the bad bucket with a counted gap — never silent.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name, reason) (rate(genai_otel_bridge_samples_skipped_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}} / {{reason}}",
            )
        ],
    )
)
add(
    ts(
        135,
        "Samples capped /s (DPM)",
        "rate(genai_otel_bridge_samples_capped_total{reason=dpm}). Coalesced last-write-wins per series-minute to honour max_dpm. Expected non-zero when source resolution > cap — NOT data loss.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_samples_capped_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        136,
        "Guard dropped /s by loop (governance)",
        "rate(genai_otel_bridge_guard_dropped_total). Data points / logs dropped by the cardinality/content governance Guard (default-deny label allow-list, field denylist). Expected non-zero if a denylist is configured.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_guard_dropped_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        137,
        "Buckets revised after settle /s",
        "rate(genai_otel_bridge_bucket_revised_after_settle_total) by loop, summed across sources within each pipeline. A settled bucket changed value after bucket_settle (late arrivals). Persistent non-zero => widen the loop's bucket_settle (GenaiOtelBridgeBucketRevisedAfterSettle).",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_bucket_revised_after_settle_total{HOOK_LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        138,
        "Bucket revision lateness (age p50/p95)",
        "histogram_quantile over genai_otel_bridge_bucket_revised_after_settle_age_seconds — HOW LATE post-settle revisions are (now - bucketEnd), vs panel 137's how-often. Tune bucket_settle toward p95 to capture them (metrics can't be backfilled — Mimir rejects a changed value at an already-emitted timestamp). Floors at bucket_settle by construction.",
        "s",
        [
            (
                f"histogram_quantile(0.50, sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_bucket_revised_after_settle_age_seconds{HOOK_LOOP}[{RI}])))",
                "p50 {{io_m7kni_exporter_collector_name}}",
            ),
            (
                f"histogram_quantile(0.95, sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_bucket_revised_after_settle_age_seconds{HOOK_LOOP}[{RI}])))",
                "p95 {{io_m7kni_exporter_collector_name}}",
            ),
        ],
        fillop=0,
    )
)

add(
    ts(
        139,
        "Loops degraded (state gauge)",
        "genai_otel_bridge_loop_degraded_ratio (OTLP unit-1 gauge; '_ratio' is the OTLP->Prom suffix). 1 while a loop is held in the degraded state, labelled by the degrade reason; 0 after the clearing commit. Sustained 1 for 15m => GenaiOtelBridgeLoopDegraded.",
        "short",
        [
            (
                f"max by (tenant, pipeline, source, io_m7kni_exporter_collector_name, reason) (genai_otel_bridge_loop_degraded_ratio{LOOP})",
                "{{source}} / {{io_m7kni_exporter_collector_name}} / {{reason}}",
            )
        ],
        thresholds=steps((None, "green"), (1, "red")),
    )
)
add(
    ts(
        146,
        "Partial-success rejects (10m increase) by plane",
        "increase(genai_otel_bridge_emit_partial_success_rejected_total[10m]) by plane. Data points / log records the gateway rejected inside a 200 partial_success response: the emit looked successful, so this is the only signal. Any non-zero => GenaiOtelBridgePartialSuccessRejected.",
        "short",
        [
            (
                "sum by (plane) (increase(genai_otel_bridge_emit_partial_success_rejected_total[10m]))",
                "{{plane}}",
            )
        ],
        thresholds=steps((None, "green"), (1, "red")),
    )
)

# === Tab: Upstream source health =============================================
add(
    ts(
        140,
        "Upstream request rate by target & status",
        "histogram_count(rate(genai_otel_bridge_upstream_request_duration_seconds)) by target (source API host) & status_class. The poller's own pull traffic to vendor APIs.",
        "reqps",
        [
            (
                f"sum by (target, status_class) (histogram_count(rate(genai_otel_bridge_upstream_request_duration_seconds[{RI}])))",
                "{{target}} {{status_class}}",
            )
        ],
        calcs=["lastNotNull"],
    )
)
add(
    ts(
        141,
        "Upstream latency p50/p95/p99 by target",
        "histogram_quantile over genai_otel_bridge_upstream_request_duration_seconds (cumulative histogram — rate() correct). Time-to-response-headers, excludes limiter wait.",
        "s",
        [
            (
                f"histogram_quantile(0.50, sum by (target) (rate(genai_otel_bridge_upstream_request_duration_seconds[{RI}])))",
                "p50 {{target}}",
            ),
            (
                f"histogram_quantile(0.95, sum by (target) (rate(genai_otel_bridge_upstream_request_duration_seconds[{RI}])))",
                "p95 {{target}}",
            ),
            (
                f"histogram_quantile(0.99, sum by (target) (rate(genai_otel_bridge_upstream_request_duration_seconds[{RI}])))",
                "p99 {{target}}",
            ),
        ],
        fillop=0,
    )
)
add(
    ts(
        142,
        "Upstream error ratio by target",
        "genai_otel_bridge:upstream_error_ratio:5m — fraction of requests to each target with status_class 4xx/5xx/error (incl. timeouts). >0.2 sustained => GenaiOtelBridgeUpstreamErrorBudget. Needs the recording rules pushed.",
        "percentunit",
        [("genai_otel_bridge:upstream_error_ratio:5m", "{{target}}")],
        thresholds=steps((None, "green"), (0.2, "red")),
    )
)
add(
    ts(
        143,
        "Auth errors /s (401/403)",
        "rate(genai_otel_bridge_auth_errors_total) by loop & source. Credential failure (wrong/expired key, missing scope) — distinct from slow/erroring endpoints. GenaiOtelBridgeAuthErrors fires on > 0.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name, source) (rate(genai_otel_bridge_auth_errors_total{HOOK_LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}} / {{source}}",
            )
        ],
    )
)
add(
    ts(
        144,
        "Source capability outcomes /s",
        "rate(genai_otel_bridge_source_capability_total) by loop, graph, and state, summed across sources within each pipeline. permission-denied means the capability cannot be used; GenaiOtelBridgeWorkspaceScopePermissionDenied covers workspace_scope. endpoint-absent and plan-unsupported are valid reserved states but currently producerless, so no series distinguishes them; a single 404 remains ambiguous and steady versus intermittent increments require query-time judgement.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name, graph, state) (rate(genai_otel_bridge_source_capability_total{HOOK_LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}} / {{graph}} / {{state}}",
            )
        ],
    )
)
add(
    ts(
        145,
        "Source data incompleteness /s",
        "Incomplete data by pipeline, source, loop and reason. window_truncated is a counted gap. export_failed and export_stuck mean the export pipeline cannot produce data. window_oversize parks a Portkey logs_export window until you shrink settings.window. GenaiOtelBridgeWindowTruncatedDroppingRecords and GenaiOtelBridgeExportPipelineDataIncomplete alert on those reasons.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, source, io_m7kni_exporter_collector_name, reason) (rate(genai_otel_bridge_source_data_incomplete_total{HOOK_LOOP}[{RI}]))",
                "{{tenant}} / {{pipeline}} / {{source}} / {{io_m7kni_exporter_collector_name}} / {{reason}}",
            )
        ],
    )
)

# === Tab: Cardinality & governance ===========================================
add(
    ts(
        150,
        "New label-value combinations /s by series (top 15)",
        "rate(genai_otel_bridge_new_label_values_total) by series. Each is a never-before-seen label combo — a cardinality early-warning. A sustained climb on one series = unbounded labels (GenaiOtelBridgeCardinalitySpike).",
        "cps",
        [
            (
                f"topk(15, sum by (series) (rate(genai_otel_bridge_new_label_values_total[{RI}])))",
                "{{series}}",
            )
        ],
        placement="right",
    )
)
add(
    ts(
        151,
        "Guard dropped /s by loop",
        "rate(genai_otel_bridge_guard_dropped_total). Governance Guard drops (default-deny label allow-list / field denylist). The content-minimisation enforcement point.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_guard_dropped_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        152,
        "Samples capped /s (DPM)",
        "rate(genai_otel_bridge_samples_capped_total). DPM cap coalescing — the cardinality/cost guard on the metrics plane.",
        "cps",
        [
            (
                f"sum by (tenant, pipeline, io_m7kni_exporter_collector_name) (rate(genai_otel_bridge_samples_capped_total{LOOP}[{RI}]))",
                "{{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)

add(
    ts(
        153,
        "Selected metadata bytes",
        "UTF-8 bytes selected before delivery across current replicas since each started. Includes names, values, resource copies and reprocessed chunks. Use this to spot growth. Billing depends on what the destination ingests.",
        "bytes",
        [
            (
                f"sum by (tenant, pipeline, source, io_m7kni_exporter_collector_name) (genai_otel_bridge_metadata_selected_bytes_total{HOOK_LOOP})",
                "{{tenant}} / {{pipeline}} / {{source}} / {{io_m7kni_exporter_collector_name}}",
            )
        ],
    )
)
add(
    ts(
        154,
        "Omitted metadata fields by reason",
        "Fields left out of processed log chunks across current replicas since each started. Replayed chunks count again. Exclusions and denials can be intentional. Check field_limit, value_bytes and total_bytes against the configured limits.",
        "short",
        [
            (
                f"sum by (tenant, pipeline, source, io_m7kni_exporter_collector_name, reason) (genai_otel_bridge_metadata_fields_omitted_total{HOOK_LOOP})",
                "{{tenant}} / {{pipeline}} / {{source}} / {{io_m7kni_exporter_collector_name}} / {{reason}}",
            )
        ],
    )
)

add(
    ts(
        124,
        "Scope state by pipeline",
        "genai_otel_bridge_scope_state: 1 for the scope gate's current state of each pipeline (matched, unverified or mismatched), tenant shape only. A pipeline is collected only while matched. mismatched pages (GenaiOtelBridgeScopeMismatched); unverified for 24h alerts (GenaiOtelBridgeScopeUnverified); a legacy install has no series here.",
        "short",
        [
            (
                'max by (tenant, pipeline, state) (genai_otel_bridge_scope_state{tenant=~"$tenant",pipeline=~"$pipeline"}) == 1',
                "{{tenant}} / {{pipeline}} / {{state}}",
            )
        ],
        thresholds=steps((None, "green"), (1, "yellow")),
    )
)

# === Tab: Logs (the poller's own stdout) =====================================
add(
    loki_ts(
        160,
        "Log rate by level",
        "count_over_time of the poller's OWN stdout (namespace=$namespace, service_name=genai-otel-bridge), by detected level. A warn/error climb corroborates the metric-side signals (e.g. Portkey fetch timeouts). Uses Loki's $__auto range (NOT $__rate_interval — that is Prometheus-only).",
        "cps",
        [
            (
                f"sum by (detected_level) (count_over_time({SELF_LOGS} [$__auto]))",
                "{{detected_level}}",
            )
        ],
    )
)
add(
    stat(
        162,
        "Warn+error logs (15m)",
        "Count of the poller's own warn/error stdout lines in the last 15m. Inline LogQL — independent of the metric pipeline, so it still reports if emit is down.",
        "0",
        unit="short",
    )
)
add(
    logs_panel(
        161,
        "Poller logs (warn+error)",
        "The integrator's own warn/error stdout. NOT the republished product logs (those are service_namespace=genai-otel-bridge, high volume). Drill here when a metric signal fires.",
        f'{SELF_LOGS} | detected_level=~"warn|error"',
    )
)

# === Tab: Profiling (the poller's own runtime) ===============================
add(
    ts(
        174,
        "Heap in use vs Go memory limit",
        "genai_otel_bridge_go_heap_inuse_bytes against genai_otel_bridge_go_memory_limit_bytes (GOMEMLIMIT, 0.9 x the container limit; 0 = unset, not plotted). Heap approaching the limit is what GenaiOtelBridgeMemoryNearLimit fires on.",
        "bytes",
        [
            (
                "max by (service_instance_id) (genai_otel_bridge_go_heap_inuse_bytes)",
                "heap {{service_instance_id}}",
            ),
            (
                "max by (service_instance_id) (genai_otel_bridge_go_memory_limit_bytes) > 0",
                "limit {{service_instance_id}}",
            ),
        ],
    )
)
add(
    pyro_ts(
        170,
        "CPU usage (process_cpu)",
        "Continuous CPU profile of the integrator process (Pyroscope push). genai-otel-bridge is near-idle between ticks; spikes align with poll/emit cycles.",
        "short",
        "process_cpu:cpu:nanoseconds:cpu:nanoseconds",
    )
)
add(
    pyro_ts(
        171,
        "Heap in-use",
        "Live heap (memory:inuse_space). Watch for a sustained climb (leak) vs the sawtooth of normal GC.",
        "bytes",
        "memory:inuse_space:bytes:space:bytes",
    )
)
add(
    pyro_ts(
        172,
        "Goroutines",
        "Goroutine count. A monotonic climb = a goroutine leak (e.g. a stuck HTTP call to a wedged upstream).",
        "short",
        "goroutines:goroutine:count:goroutine:count",
    )
)
add(
    pyro_flame(
        173,
        "CPU flame graph",
        "Where the integrator spends CPU. Use to confirm time is in poll/encode/emit and not somewhere unexpected.",
        "process_cpu:cpu:nanoseconds:cpu:nanoseconds",
    )
)


# --------------------------------------------------------------------------- layout
def gi(name):
    return {
        "kind": "AutoGridLayoutItem",
        "spec": {"element": {"kind": "ElementReference", "name": name}},
    }


def gi_repeat(name, var="loop"):
    return {
        "kind": "AutoGridLayoutItem",
        "spec": {
            "element": {"kind": "ElementReference", "name": name},
            "repeat": {"mode": "variable", "value": var},
        },
    }


def auto_grid(items, *, cols=3, col_width="standard", row_height="standard"):
    return {
        "kind": "AutoGridLayout",
        "spec": {
            "maxColumnCount": cols,
            "columnWidthMode": col_width,
            "rowHeightMode": row_height,
            "fillScreen": False,
            "items": items,
        },
    }


def tab(title, layout):
    return {"kind": "TabsLayoutTab", "spec": {"title": title, "layout": layout}}


tabs = [
    tab(
        "Overview / SLO",
        auto_grid(
            [
                gi("panel-100"),
                gi("panel-101"),
                gi("panel-102"),
                gi("panel-103"),
                gi("panel-104"),
                gi("panel-105"),
                gi("panel-110"),
                gi("panel-111"),
            ],
            cols=6,
            row_height="short",
        ),
    ),
    tab(
        "Liveness & leadership",
        auto_grid(
            [
                gi("panel-120"),
                gi("panel-121"),
                gi("panel-122"),
                gi("panel-124"),
                gi_repeat("panel-123"),
            ],
            cols=2,
        ),
    ),
    tab(
        "Emit pipeline",
        auto_grid(
            [gi(f"panel-{i}") for i in range(130, 140)]
            + [gi(f"panel-{i}") for i in (146, 147, 148)],
            cols=3,
        ),
    ),
    tab("Upstream source health", auto_grid([gi(f"panel-{i}") for i in range(140, 146)], cols=2)),
    tab(
        "Cardinality & governance",
        auto_grid(
            [
                gi("panel-150"),
                gi("panel-151"),
                gi("panel-153"),
                gi("panel-154"),
                gi("panel-152"),
            ],
            cols=2,
        ),
    ),
    tab(
        "Logs",
        auto_grid(
            [
                gi("panel-160"),
                gi("panel-162"),
                gi("panel-161"),
            ],
            cols=2,
        ),
    ),
    tab(
        "Profiling",
        auto_grid(
            [
                gi("panel-170"),
                gi("panel-171"),
                gi("panel-172"),
                gi("panel-173"),
                gi("panel-174"),
            ],
            cols=2,
        ),
    ),
]

variables = [
    {
        "kind": "DatasourceVariable",
        "spec": {
            "name": "datasource",
            "label": "Prometheus",
            "pluginId": "prometheus",
            "current": {"text": "grafanacloud-prom", "value": "grafanacloud-prom"},
            "hide": "dontHide",
            "includeAll": False,
            "multi": False,
            "options": [],
            "regex": "",
            "refresh": "onDashboardLoad",
            "skipUrlSync": False,
            "allowCustomValue": True,
        },
    },
    {
        "kind": "DatasourceVariable",
        "spec": {
            "name": "loki",
            "label": "Loki",
            "pluginId": "loki",
            "current": {"text": "grafanacloud-logs", "value": "grafanacloud-logs"},
            "hide": "dontHide",
            "includeAll": False,
            "multi": False,
            "options": [],
            "regex": "",
            "refresh": "onDashboardLoad",
            "skipUrlSync": False,
            "allowCustomValue": True,
        },
    },
    {
        "kind": "DatasourceVariable",
        "spec": {
            "name": "pyroscope",
            "label": "Pyroscope",
            "pluginId": "grafana-pyroscope-datasource",
            "current": {"text": "grafanacloud-profiles", "value": "grafanacloud-profiles"},
            "hide": "dontHide",
            "includeAll": False,
            "multi": False,
            "options": [],
            "regex": "",
            "refresh": "onDashboardLoad",
            "skipUrlSync": False,
            "allowCustomValue": True,
        },
    },
    {
        "kind": "QueryVariable",
        "spec": {
            "name": "tenant",
            "label": "Tenant",
            "definition": "label_values(genai_otel_bridge_window_lag_seconds,tenant)",
            "current": {"text": ["All"], "value": ["$__all"]},
            "hide": "dontHide",
            "includeAll": True,
            "allValue": ".*",
            "multi": True,
            "options": [],
            "regex": "",
            "sort": "alphabeticalAsc",
            "refresh": "onDashboardLoad",
            "skipUrlSync": False,
            "allowCustomValue": True,
            "query": {
                "kind": "DataQuery",
                "group": "prometheus",
                "version": "v0",
                "datasource": {"name": PROM},
                "spec": {
                    "query": "label_values(genai_otel_bridge_window_lag_seconds,tenant)",
                    "refId": "PrometheusVariableQueryEditor-VariableQuery",
                },
            },
        },
    },
    {
        "kind": "QueryVariable",
        "spec": {
            "name": "pipeline",
            "label": "Pipeline",
            "definition": "label_values(genai_otel_bridge_window_lag_seconds,pipeline)",
            "current": {"text": ["All"], "value": ["$__all"]},
            "hide": "dontHide",
            "includeAll": True,
            "allValue": ".*",
            "multi": True,
            "options": [],
            "regex": "",
            "sort": "alphabeticalAsc",
            "refresh": "onDashboardLoad",
            "skipUrlSync": False,
            "allowCustomValue": True,
            "query": {
                "kind": "DataQuery",
                "group": "prometheus",
                "version": "v0",
                "datasource": {"name": PROM},
                "spec": {
                    "query": "label_values(genai_otel_bridge_window_lag_seconds,pipeline)",
                    "refId": "PrometheusVariableQueryEditor-VariableQuery",
                },
            },
        },
    },
    {
        "kind": "QueryVariable",
        "spec": {
            "name": "loop",
            "label": "Loop",
            "definition": "label_values(genai_otel_bridge_window_lag_seconds,io_m7kni_exporter_collector_name)",
            "current": {"text": ["All"], "value": ["$__all"]},
            "hide": "dontHide",
            "includeAll": True,
            "allValue": ".+",
            "multi": True,
            "options": [],
            "regex": "/^([^,]+)/",
            "sort": "alphabeticalAsc",
            "refresh": "onDashboardLoad",
            "skipUrlSync": False,
            "allowCustomValue": True,
            "query": {
                "kind": "DataQuery",
                "group": "prometheus",
                "version": "v0",
                "datasource": {"name": PROM},
                "spec": {
                    "query": "label_values(genai_otel_bridge_window_lag_seconds,io_m7kni_exporter_collector_name)",
                    "refId": "PrometheusVariableQueryEditor-VariableQuery",
                },
            },
        },
    },
    {
        "kind": "QueryVariable",
        "spec": {
            "name": "namespace",
            "label": "Namespace",
            "definition": 'label_values({service_name="genai-otel-bridge"}, namespace)',
            "current": {"text": ["All"], "value": ["$__all"]},
            "hide": "dontHide",
            "includeAll": True,
            "allValue": ".+",
            "multi": True,
            "options": [],
            "regex": "",
            "sort": "alphabeticalAsc",
            "refresh": "onDashboardLoad",
            "skipUrlSync": False,
            "allowCustomValue": True,
            "query": {
                "kind": "DataQuery",
                "group": "loki",
                "version": "v0",
                "datasource": {"name": LOKI},
                "spec": {
                    "query": 'label_values({service_name="genai-otel-bridge"}, namespace)',
                    "refId": "LokiVariableQueryEditor-VariableQuery",
                },
            },
        },
    },
]

spec = {
    "title": "genai-otel-bridge — self-observability",
    "description": (
        "Operational health of the genai-otel-bridge integrator itself (the genai_otel_bridge_* self-metrics, the "
        "poller's own stdout logs, and its runtime profiles). Tabbed top-down triage. Staleness "
        "is shown self-relative (genai_otel_bridge:freshness_ratio: >1 = staler than the loop's own 6h "
        "baseline) so one scale serves loops of any cadence. Stack-agnostic: pick the Prometheus/"
        "Loki/Pyroscope datasources via the variables. NOTE: emitted/last_success/window_lag are "
        "recorded only on a SUCCESSFUL emit (the watermark must leave zero) — empty there is a "
        "real signal that emit is failing, not a broken panel. The freshness/upstream-ratio panels "
        "need the self-obs recording rules pushed."
    ),
    "tags": ["genai-otel-bridge", "self-obs", "gcx"],
    "editable": True,
    "liveNow": False,
    "preload": False,
    "cursorSync": "Crosshair",
    "revision": 1,
    "links": [],
    "annotations": [
        {
            "kind": "AnnotationQuery",
            "spec": {
                "builtIn": True,
                "enable": True,
                "hide": True,
                "iconColor": "rgba(0, 211, 255, 1)",
                "legacyOptions": {"type": "dashboard"},
                "name": "Annotations & Alerts",
                "query": {
                    "kind": "DataQuery",
                    "group": "grafana",
                    "version": "v0",
                    "datasource": {"name": "-- Grafana --"},
                    "spec": {},
                },
            },
        }
    ],
    "timeSettings": {
        "from": "now-6h",
        "to": "now",
        "timezone": "browser",
        "autoRefresh": "1m",
        "autoRefreshIntervals": ["5s", "10s", "30s", "1m", "5m", "15m", "30m", "1h"],
        "fiscalYearStartMonth": 0,
        "hideTimepicker": False,
    },
    "variables": variables,
    "elements": elements,
    "layout": {"kind": "TabsLayout", "spec": {"tabs": tabs}},
}

manifest = {
    "apiVersion": "dashboard.grafana.app/v2",
    "kind": "Dashboard",
    "metadata": {
        "name": "genai-otel-bridge-self-obs",
        "annotations": {"grafana.app/folder": "genai-otel-bridge"},
        "labels": {"grafana.app/folder": "genai-otel-bridge"},
    },
    "spec": spec,
}

out = sys.argv[1] if len(sys.argv) > 1 else "deploy/grafana/self-obs/dashboard-self-obs.yaml"
with open(out, "w") as f:
    if out.endswith((".yaml", ".yml")):
        import yaml

        yaml.safe_dump(manifest, f, sort_keys=False, default_flow_style=False, width=4096)
    else:
        json.dump(manifest, f, indent=2)
        f.write("\n")
print(f"wrote {out} ({len(elements)} panels, {len(tabs)} tabs)")
