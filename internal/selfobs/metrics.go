// SPDX-License-Identifier: Apache-2.0

package selfobs

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"runtime/debug"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/rknightion/genai-otel-bridge/internal/loopid"
	"github.com/rknightion/genai-otel-bridge/internal/telemetry/semconv"
)

// Metrics implements schedule.Metrics over the OTel-Go SDK (its sweet spot — instrumenting live
// code), distinct from the hand-encoded emitter used for republished external series.
type Metrics struct {
	emitted, emittedLogs, skipped, emitErr, guardDropped, revised, newLabel, capped, sourceCapability, sourceDataIncomplete, authErr metric.Int64Counter
	metadataSelectedBytes, metadataFieldsOmitted                                                                                     metric.Int64Counter
	partialRejected                                                                                                                  metric.Int64Counter
	scopeAssertion, scopeMatchWriteFailures                                                                                          metric.Int64Counter
	lastSuccess, windowLag, queueDepth, loopDegraded, leader, scopeState, tenantBlocked                                              metric.Float64Gauge
	upstreamDur, revisedAge, emitDur, collectDur                                                                                     metric.Float64Histogram
	collectErr                                                                                                                       metric.Int64Counter
	// extra are the pipeline labels (tenant, pipeline) a With copy appends to every per-pipeline series
	// [#521]. Empty on the value NewMetrics returns and on With("", ""), so the legacy label sets hold.
	extra []attribute.KeyValue
}

func NewMetrics(mp metric.MeterProvider) (*Metrics, error) {
	me := mp.Meter("genai-otel-bridge/selfobs")
	var err error
	m := &Metrics{}
	mk := func(n, desc string) metric.Int64Counter {
		c, e := me.Int64Counter(n, metric.WithDescription(desc))
		if e != nil {
			err = e
		}
		return c
	}
	mu := func(n, desc, unit string) metric.Int64Counter { // a counter with a unit
		c, e := me.Int64Counter(n, metric.WithDescription(desc), metric.WithUnit(unit))
		if e != nil {
			err = e
		}
		return c
	}
	mg := func(n, desc, unit string) metric.Float64Gauge {
		g, e := me.Float64Gauge(n, metric.WithDescription(desc), metric.WithUnit(unit))
		if e != nil {
			err = e
		}
		return g
	}
	mo := func(n, desc, unit string, read func() float64) {
		_, e := me.Float64ObservableGauge(n, metric.WithDescription(desc), metric.WithUnit(unit),
			metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
				o.Observe(read())
				return nil
			}))
		if e != nil {
			err = e
		}
	}
	mh := func(n, desc, unit string) metric.Float64Histogram {
		h, e := me.Float64Histogram(n, metric.WithDescription(desc), metric.WithUnit(unit))
		if e != nil {
			err = e
		}
		return h
	}
	m.emitted = mk(semconv.EmittedTotalName, semconv.EmittedTotalDescription)
	m.emittedLogs = mk(semconv.EmittedLogsTotalName, semconv.EmittedLogsTotalDescription)
	m.skipped = mk(semconv.SamplesSkippedTotalName, semconv.SamplesSkippedTotalDescription)
	m.emitErr = mk(semconv.EmitErrorsTotalName, semconv.EmitErrorsTotalDescription)
	m.guardDropped = mk(semconv.GuardDroppedTotalName, semconv.GuardDroppedTotalDescription)
	m.revised = mk(semconv.BucketRevisedAfterSettleTotalName, semconv.BucketRevisedAfterSettleTotalDescription)
	m.newLabel = mk(semconv.NewLabelValuesTotalName, semconv.NewLabelValuesTotalDescription)
	m.capped = mk(semconv.SamplesCappedTotalName, semconv.SamplesCappedTotalDescription)
	m.sourceCapability = mk(semconv.SourceCapabilityTotalName, semconv.SourceCapabilityTotalDescription)
	m.sourceDataIncomplete = mk(semconv.SourceDataIncompleteTotalName, semconv.SourceDataIncompleteTotalDescription)
	m.metadataSelectedBytes = mk(semconv.MetadataSelectedBytesTotalName, semconv.MetadataSelectedBytesTotalDescription)
	m.metadataFieldsOmitted = mk(semconv.MetadataFieldsOmittedTotalName, semconv.MetadataFieldsOmittedTotalDescription)
	m.authErr = mk(semconv.AuthErrorsTotalName, semconv.AuthErrorsTotalDescription)
	m.partialRejected = mk(semconv.EmitPartialSuccessRejectedTotalName, semconv.EmitPartialSuccessRejectedTotalDescription)
	// Create both plane series at 0: GenaiOtelBridgePartialSuccessRejected uses increase(), which needs a
	// prior sample to measure a rise from, so a series born at its first rejection would never alert.
	// The label set is unchanged ({plane} only) and the plane values are the two OTLP emit legs.
	for _, plane := range []attribute.KeyValue{semconv.PlaneMetrics, semconv.PlaneLogs} {
		m.partialRejected.Add(context.Background(), 0, metric.WithAttributes(plane))
	}
	// The collector names are shared by every exporter. last_success is absent until a collector first
	// succeeds; nothing creates it at 0.
	m.lastSuccess = mg(semconv.IoM7kniExporterCollectorLastSuccessTimestampName, semconv.IoM7kniExporterCollectorLastSuccessTimestampDescription, semconv.IoM7kniExporterCollectorLastSuccessTimestampUnit)
	m.collectDur = mh(semconv.IoM7kniExporterCollectorDurationName, semconv.IoM7kniExporterCollectorDurationDescription, semconv.IoM7kniExporterCollectorDurationUnit)
	m.collectErr = mu(semconv.IoM7kniExporterCollectorErrorsName, semconv.IoM7kniExporterCollectorErrorsDescription, semconv.IoM7kniExporterCollectorErrorsUnit)
	m.windowLag = mg(semconv.WindowLagSecondsName, semconv.WindowLagSecondsDescription, semconv.WindowLagSecondsUnit)
	m.queueDepth = mg(semconv.QueueDepthName, semconv.QueueDepthDescription, semconv.QueueDepthUnit)
	// [#120] Degraded-state gauge: 1 while a loop is in the degraded state (with the degrade reason as an
	// attribute), 0 after the clearing commit. The state machine previously only logged + flipped an
	// internal bool, so "which loop has been degraded, since when, for what reason" was inferable only by
	// correlating log lines — and the 10m DegradedBackoff meant the triggering error counter ticked ≤1 per
	// 10m, making an increase[10m] alert flap. A 0/1 gauge answers it in one query and supports a
	// non-flapping `== 1 for 15m` alert. Bounded cardinality: the reason attr is the fixed enterDegraded set.
	m.loopDegraded = mg(semconv.LoopDegradedName, semconv.LoopDegradedDescription, semconv.LoopDegradedUnit)
	// Scope signals are recorded through a pipeline's With copy. The gate exists only in the tenant
	// shape, so a legacy install exports none. scope_state has no unit, so its exported name has no suffix.
	m.scopeState = mg(semconv.ScopeStateName, semconv.ScopeStateDescription, semconv.ScopeStateUnit)
	m.scopeAssertion = mk(semconv.ScopeAssertionTotalName, semconv.ScopeAssertionTotalDescription)
	m.scopeMatchWriteFailures = mk(semconv.ScopeMatchWriteFailuresTotalName, semconv.ScopeMatchWriteFailuresTotalDescription)
	// Whether a tenant was left unbuilt at assembly, by reason (design §8, §9). No unit, so its exported name
	// has no suffix. Recorded only for a tenant-shape plan, so a legacy install exports none; every replica
	// records it from its own read of the secrets.
	m.tenantBlocked = mg(semconv.TenantBlockedName, semconv.TenantBlockedDescription, semconv.TenantBlockedUnit)
	// Per-replica leadership (0 standby, 1 leader), recorded by every replica from startup so a
	// standby is observable; the gauges above exist only on a replica that has led.
	m.leader = mg(semconv.LeaderName, semconv.LeaderDescription, semconv.LeaderUnit)
	m.leader.Record(context.Background(), 0)
	// Runtime memory, no labels: observed at each collection. heap_inuse against the GC memory limit
	// (GOMEMLIMIT, 0 when unset) is the "approaching the limit" signal.
	mo(semconv.GoHeapInuseBytesName, semconv.GoHeapInuseBytesDescription, semconv.GoHeapInuseBytesUnit, func() float64 {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return float64(ms.HeapInuse)
	})
	mo(semconv.GoMemoryLimitBytesName, semconv.GoMemoryLimitBytesDescription, semconv.GoMemoryLimitBytesUnit, func() float64 {
		l := debug.SetMemoryLimit(-1)
		if l == math.MaxInt64 {
			return 0
		}
		return float64(l)
	})
	// Histograms use the provider's base2 exponential view; no fixed upper latency boundary.
	m.upstreamDur = mh(semconv.UpstreamRequestDurationSecondsName, semconv.UpstreamRequestDurationSecondsDescription, semconv.UpstreamRequestDurationSecondsUnit)
	m.emitDur = mh(semconv.EmitRequestDurationSecondsName, semconv.EmitRequestDurationSecondsDescription, semconv.EmitRequestDurationSecondsUnit)
	// Revision age pairs with the revision counter to support tuning bucket_settle.
	m.revisedAge = mh(semconv.BucketRevisedAfterSettleAgeSecondsName, semconv.BucketRevisedAfterSettleAgeSecondsDescription, semconv.BucketRevisedAfterSettleAgeSecondsUnit)
	return m, err
}

// With returns a copy that shares every instrument and appends tenant and pipeline, each only when
// non-empty, to every per-pipeline series it records [#521]. With("", "") records exactly the receiver's
// label sets. leader and the two memory gauges are per process and never labelled. A copy with a
// pipeline creates its emit_partial_success_rejected_total series at 0 for both planes, as NewMetrics
// does for the unlabelled ones (#499), so the pipeline's first rejection is a measurable increase.
func (m *Metrics) With(tenant, pipeline string) *Metrics {
	c := *m
	c.extra = slices.Clone(m.extra)
	if tenant != "" {
		c.extra = append(c.extra, semconv.TenantKey.String(tenant))
	}
	if pipeline != "" {
		c.extra = append(c.extra, semconv.PipelineKey.String(pipeline))
		for _, plane := range []attribute.KeyValue{semconv.PlaneMetrics, semconv.PlaneLogs} {
			c.partialRejected.Add(context.Background(), 0, c.attrs(plane))
		}
	}
	return &c
}

// attrs is a measurement option of kv plus the copy's pipeline labels.
func (m *Metrics) attrs(kv ...attribute.KeyValue) metric.MeasurementOption {
	return metric.WithAttributes(append(kv, m.extra...)...)
}

// SetLeader records this replica's leadership: 1 while it holds the lease, 0 otherwise. Unlike the
// per-loop gauges (recorded only by the scheduler, which only a leader runs), every replica calls
// this, so a standby is visible. NewMetrics records the initial 0.
func (m *Metrics) SetLeader(leader bool) {
	v := 0.0
	if leader {
		v = 1.0
	}
	m.leader.Record(context.Background(), v)
}

// Reasons that a bundled alert under deploy/grafana/self-obs reads with increase(). A counter series
// born at its first event exports 1 as its first value, so increase() sees no rise and the alert
// misses that event; SeedLoop creates each series at 0 so the first event is a measurable step.
// TestSeededReasonsMatchBundledAlertRules derives the set from the rule files, so a rule that reads a
// reason absent here (or a seeded reason no rule reads) fails the build.
var (
	alertedIncompleteReasons = []string{"export_failed", "export_stuck", "window_oversize", "window_truncated"}
	alertedSkipReasons       = []string{"duplicate_timestamp", "payload_too_large", "too_old"}
	// alertedEmitKinds are the emit_errors_total kinds the emit-failing rule reads (#517).
	// alertedScopeResults are the scope_assertion_total results the scope-assertion-errors rule reads:
	// result="error" and result!="error" (every other result), all four the gate reports.
	alertedScopeResults = []string{"matched", "mismatch", "unverifiable", "error"}
	alertedEmitKinds    = []string{"bad_encoding", "checkpoint_fenced", "checkpoint_load", "checkpoint_save",
		"granularity_unexpected", "retryable_exhausted", "unknown_4xx"}
)

// SeedLoop creates, at 0, every series a bundled alert reads with increase() for one configured loop.
// Call it once per configured loop at startup (after app.Build). It adds no series for any other reason,
// so the series count stays bounded by the alert rules. Each counter is seeded under the attribute set
// its producer records [#387]: samples_skipped under the runner's {source, loop, reason} (id), and
// source_data_incomplete under the hook's {source, loop, reason} (id.Source and the bare hookLoop).
// emit_errors_total is seeded under the runner's {source, loop, kind} for the kinds the emit-failing rule
// reads, and auth_errors_total under the hook's {loop, source} (#517; the auth rule has no label matcher,
// so every loop's series is read, and source is the runner identity's Source, as the hooks pass it).
// On a With copy every seed also carries the copy's tenant and pipeline [#521], the labels the copy's
// producers record under.
func (m *Metrics) SeedLoop(id loopid.ID, hookLoop string) {
	ctx := context.Background()
	hookID := loopid.ID{Source: id.Source, Loop: hookLoop}
	for _, reason := range alertedIncompleteReasons {
		m.sourceDataIncomplete.Add(ctx, 0, m.idAttrs(hookID, semconv.ReasonKey.String(reason)))
	}
	for _, reason := range alertedSkipReasons {
		m.skipped.Add(ctx, 0, m.idAttrs(id, semconv.ReasonKey.String(reason)))
	}
	for _, kind := range alertedEmitKinds {
		m.emitErr.Add(ctx, 0, m.idAttrs(id, semconv.KindKey.String(kind)))
	}
	m.authErr.Add(ctx, 0, m.attrs(
		semconv.IoM7kniExporterCollectorNameKey.String(hookLoop), semconv.SourceKey.String(id.Source)))
}

// SeedScope creates, at 0, every scope_assertion_total result for the pipeline this copy labels, so the
// first result after a run of errors is a measurable step for the scope-assertion-errors rule's increase().
// Call it once for each pipeline that has a scope gate and for no other: a legacy install exports no
// scope_assertion series. On a With copy every seed carries the copy's tenant and pipeline.
func (m *Metrics) SeedScope() {
	for _, result := range alertedScopeResults {
		m.scopeAssertion.Add(context.Background(), 0, m.attrs(semconv.ResultKey.String(result)))
	}
}

func (m *Metrics) loopAttr(loop string) metric.MeasurementOption {
	return m.attrs(semconv.IoM7kniExporterCollectorNameKey.String(loop))
}

// idAttrs are the per-loop-instance attributes [#387]: source (the configured source_instance) and
// the collector name (the loop). Both are configuration-bounded, so two same-named loop instances keep distinct series without
// opening the label set to data. A With copy's tenant and pipeline follow them [#521].
func (m *Metrics) idAttrs(id loopid.ID, extra ...attribute.KeyValue) metric.MeasurementOption {
	return m.attrs(append([]attribute.KeyValue{
		semconv.SourceKey.String(id.Source), semconv.IoM7kniExporterCollectorNameKey.String(id.Loop)}, extra...)...)
}

func (m *Metrics) EmittedSamples(id loopid.ID, n int) {
	m.emitted.Add(context.Background(), int64(n), m.idAttrs(id))
}
func (m *Metrics) EmittedLogs(id loopid.ID, n int) {
	m.emittedLogs.Add(context.Background(), int64(n), m.idAttrs(id))
}
func (m *Metrics) SamplesSkipped(id loopid.ID, reason string, n int) {
	m.skipped.Add(context.Background(), int64(n), m.idAttrs(id, semconv.ReasonKey.String(reason)))
}
func (m *Metrics) EmitError(id loopid.ID, kind string) {
	m.emitErr.Add(context.Background(), 1, m.idAttrs(id, semconv.KindKey.String(kind)))
}
func (m *Metrics) GuardDropped(id loopid.ID, n int) {
	m.guardDropped.Add(context.Background(), int64(n), m.idAttrs(id))
}
func (m *Metrics) BucketRevisedAfterSettle(loop, source string, age time.Duration) {
	m.revised.Add(context.Background(), 1, m.idAttrs(loopid.ID{Source: source, Loop: loop}))
	m.revisedAge.Record(context.Background(), age.Seconds(), m.loopAttr(loop))
}
func (m *Metrics) NewLabelValue(series string) {
	m.newLabel.Add(context.Background(), 1, m.attrs(semconv.SeriesKey.String(series)))
}
func (m *Metrics) SamplesCapped(id loopid.ID, n int) {
	m.capped.Add(context.Background(), int64(n), m.idAttrs(id, semconv.ReasonKey.String("dpm")))
}
func (m *Metrics) SourceCapability(loop, source, graph, state string) {
	m.sourceCapability.Add(context.Background(), 1, m.idAttrs(loopid.ID{Source: source, Loop: loop},
		semconv.GraphKey.String(graph), semconv.StateKey.String(state)))
}
func (m *Metrics) SourceDataIncomplete(loop, source, reason string) {
	m.sourceDataIncomplete.Add(context.Background(), 1, m.idAttrs(loopid.ID{Source: source, Loop: loop},
		semconv.ReasonKey.String(reason)))
}

// MetadataSelectedBytes counts the metadata selected before delivery on each processing attempt.
func (m *Metrics) MetadataSelectedBytes(loop, source string, n int) {
	m.metadataSelectedBytes.Add(context.Background(), int64(n), m.idAttrs(loopid.ID{Source: source, Loop: loop}))
}

// MetadataFieldsOmitted counts omitted fields. Keep the reason bounded even if a source
// accidentally passes a request key or value.
func (m *Metrics) MetadataFieldsOmitted(loop, source, reason string, n int) {
	switch reason {
	case "denied", "excluded", "non_scalar", "collision", "invalid", "value_bytes", "field_limit", "total_bytes":
	default:
		reason = "invalid"
	}
	m.metadataFieldsOmitted.Add(context.Background(), int64(n), m.idAttrs(loopid.ID{Source: source, Loop: loop},
		semconv.ReasonKey.String(reason)))
}

func (m *Metrics) AuthError(loop, source string) {
	m.authErr.Add(context.Background(), 1, m.attrs(
		semconv.IoM7kniExporterCollectorNameKey.String(loop), semconv.SourceKey.String(source)))
}
func (m *Metrics) QueueDepth(id loopid.ID, depth int) {
	m.queueDepth.Record(context.Background(), float64(depth), m.idAttrs(id))
}
func (m *Metrics) LastSuccess(id loopid.ID, t time.Time) {
	m.lastSuccess.Record(context.Background(), float64(t.Unix()), m.idAttrs(id))
}

// CollectionDone records how long one collection took. errorType is empty for a success.
func (m *Metrics) CollectionDone(id loopid.ID, d time.Duration, errorType string) {
	var kv []attribute.KeyValue
	if errorType != "" {
		kv = append(kv, semconv.ErrorTypeKey.String(errorType))
	}
	m.collectDur.Record(context.Background(), d.Seconds(), m.idAttrs(id, kv...))
}

// CollectorError counts one error that a collector met while collecting.
func (m *Metrics) CollectorError(id loopid.ID, errorType string) {
	m.collectErr.Add(context.Background(), 1, m.idAttrs(id, semconv.ErrorTypeKey.String(errorType)))
}
func (m *Metrics) WindowLag(id loopid.ID, lag time.Duration) {
	m.windowLag.Record(context.Background(), lag.Seconds(), m.idAttrs(id))
}

// LoopDegraded reports the loop's degraded state as a 0/1 gauge with the degrade reason as an
// attribute. [#120] The caller (schedule.LoopRunner) records 1 with the reason on entering degraded
// and 0 with the SAME reason on the clearing commit or when leadership ends ([#369]), so the
// {source,loop,reason} series returns to 0 rather than sticking at 1. reason is the bounded set of fixed strings the runner and scheduler pass
// (terminal emit reject / checkpoint-save failures / checkpoint fenced / granularity_unexpected /
// scope_mismatch) —
// never unbounded free text.
func (m *Metrics) LoopDegraded(id loopid.ID, reason string, degraded bool) {
	v := 0.0
	if degraded {
		v = 1.0
	}
	m.loopDegraded.Record(context.Background(), v, m.idAttrs(id, semconv.ReasonKey.String(reason)))
}

// scopeStates are the scope_state gauge's state values. No result is all of them at 0.
var scopeStates = []string{"matched", "unverified", "mismatched"}

// ScopeState records the scope gate's state: 1 on the named state and 0 on the other two; an empty
// state (no result) records all three at 0. A With copy adds tenant and pipeline.
func (m *Metrics) ScopeState(state string) {
	for _, s := range scopeStates {
		v := 0.0
		if s == state {
			v = 1.0
		}
		m.scopeState.Record(context.Background(), v, m.attrs(semconv.StateKey.String(s)))
	}
}

// ScopeAssertion counts one scope assertion call by result: matched, mismatch, unverifiable or error.
// A With copy adds tenant and pipeline.
func (m *Metrics) ScopeAssertion(result string) {
	m.scopeAssertion.Add(context.Background(), 1, m.attrs(semconv.ResultKey.String(result)))
}

// ScopeMatchWriteFailed counts one failed Save of a remembered scope match. Call it on the
// pipeline's With copy. A failed clear may leave a stale match for a later leader to restore.
func (m *Metrics) ScopeMatchWriteFailed() {
	m.scopeMatchWriteFailures.Add(context.Background(), 1, m.attrs())
}

// TenantBlocked records whether reason blocks tenant at assembly: 1 when blocked, else 0, under exactly
// {tenant, reason}. It never carries a pipeline, not even on a With copy: a blocked tenant has no
// pipelines, and the gauge is per tenant (design §8). app.BuildFromPlan calls it, through
// Options.OnTenantBlocked, once for every tenant of a tenant-shape plan and every reason, so a tenant that
// is built records 0 under both reasons.
func (m *Metrics) TenantBlocked(tenant, reason string, blocked bool) {
	v := 0.0
	if blocked {
		v = 1.0
	}
	m.tenantBlocked.Record(context.Background(), v, metric.WithAttributes(
		semconv.TenantKey.String(tenant), semconv.ReasonKey.String(reason)))
}

// ObserveEmitRequest records one outbound emit POST attempt: its latency bucketed by {plane,
// status_class}. plane is "metrics" (/v1/metrics) or "logs" (/v1/logs). status_class is the response
// class (2xx/3xx/4xx/5xx), or "error" when no response was received — low-cardinality on purpose.
// [#60] Wired from the emitter via an injected observer at the composition root, mirroring
// ObserveUpstreamRequest, so emit and selfobs stay decoupled (neither imports the other).
func (m *Metrics) ObserveEmitRequest(plane string, statusCode int, err error, d time.Duration) {
	class := "error"
	if err == nil && statusCode > 0 {
		class = fmt.Sprintf("%dxx", statusCode/100)
	}
	m.emitDur.Record(context.Background(), d.Seconds(), m.attrs(
		semconv.PlaneKey.String(plane),
		semconv.StatusClassKey.String(class),
	))
}

// ObserveEmitPartialReject counts data points / log records the gateway rejected via an OTLP 200
// partial_success response (rejected_data_points / rejected_log_records), bucketed by {plane}. [#80]
// Wired from the emitter via an injected callback at the composition root (mirroring ObserveEmitRequest),
// so the loop-agnostic emitter stays decoupled from selfobs. The runner's per-loop skip/emit counters
// never see this reject (the emit POST returned 2xx success), so this is the ONLY alertable signal for it.
func (m *Metrics) ObserveEmitPartialReject(plane string, rejected int64) {
	m.partialRejected.Add(context.Background(), rejected, m.attrs(
		semconv.PlaneKey.String(plane)))
}

// ObserveUpstreamRequest records one outbound upstream-API request: its duration bucketed by
// {target host, method, status_class}. status_class is the response class (2xx/3xx/4xx/5xx), or
// "error" when no response was received — low-cardinality on purpose (never the raw code or path).
// Wired from httpx.Observer at the composition root, so selfobs stays decoupled from the HTTP client.
func (m *Metrics) ObserveUpstreamRequest(target, method string, statusCode int, err error, d time.Duration) {
	class := "error"
	if err == nil && statusCode > 0 {
		class = fmt.Sprintf("%dxx", statusCode/100)
	}
	m.upstreamDur.Record(context.Background(), d.Seconds(), m.attrs(
		semconv.TargetKey.String(target),
		semconv.MethodKey.String(method),
		semconv.StatusClassKey.String(class),
	))
}
