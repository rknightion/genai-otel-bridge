// SPDX-License-Identifier: Apache-2.0

// Package app is the composition root: wiring only, no logic.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/checkpoint"
	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/coordinate"
	"github.com/rknightion/genai-otel-bridge/internal/httpx"
	"github.com/rknightion/genai-otel-bridge/internal/logging"
	"github.com/rknightion/genai-otel-bridge/internal/schedule"
	"github.com/rknightion/genai-otel-bridge/internal/source"
	"github.com/rknightion/genai-otel-bridge/internal/source/langsmith"
	"github.com/rknightion/genai-otel-bridge/internal/source/portkey"
	"github.com/rknightion/genai-otel-bridge/internal/tenancy"
)

type App struct {
	sched *schedule.Scheduler
	coord coordinate.Coordinator
	specs []schedule.LoopSpec
	// planHash and planRows identify the plan the app was assembled from; Run logs both on every election.
	planHash string
	planRows int
}

func (a *App) Specs() []schedule.LoopSpec { return a.specs }

// authErrorHook is the default Deps.OnAuthError: count the AuthError metric (the alertable rate-of-truth)
// AND emit a rate-limited WARN so a credential failure (401/403) is visible on `kubectl logs`, not only
// in the self-o11y metrics stack. Rate-limited because a persistent bad/expired key fires every tick.
func authErrorHook(m schedule.Metrics, lim *logging.Limiter) func(loop, src string) {
	return func(loop, src string) {
		m.AuthError(loop, src)
		if lim.Allow("auth:" + loop + ":" + src) {
			slog.Warn("upstream auth failure (401/403); check source credentials", "loop", loop, "source", src)
		}
	}
}

// Prepare registers every source type, validates the config against them and resolves it into the plan
// the app is assembled from. main calls it before the startup summary; Build calls it first.
func Prepare(cfg *config.Config) (tenancy.Plan, error) {
	if err := ValidateConfig(cfg); err != nil {
		return tenancy.Plan{}, err
	}
	return tenancy.Resolve(cfg)
}

// Build is Prepare then BuildFromPlan: the composition root for a loaded config.
func Build(ctx context.Context, cfg *config.Config, cp checkpoint.Checkpointer, coord coordinate.Coordinator, ef EmitterFactory, tf TelemetryFactory, opts Options) (*App, error) {
	plan, err := Prepare(cfg)
	if err != nil {
		return nil, err
	}
	return BuildFromPlan(ctx, cfg, plan, cp, coord, ef, tf, opts)
}

// BuildFromPlan assembles the runtime from a resolved plan, one pipeline per row, in the three passes of
// the multi-tenancy design (§4). The checkpoint store and coordinator are injected, and each pipeline's
// emitter and self-telemetry come from the two factories, so cmd supplies the real OTLP/k8s/selfobs
// implementations and tests supply fakes. It does not validate cfg (Prepare does); cfg supplies only the
// install-wide settings (governance, queue). The release gate calls it with rows it constructs.
//
//  1. Every row's secret files read through opts.Secrets into a copy of the row, blocking a tenant with an
//     unreadable secret or a duplicate API key (readPlanSecrets). Then per row that is not blocked: the
//     row's telemetry from tf, its source hooks from that telemetry, its source and loops, its scope gate
//     and, for a tenant-shape row, the refusal of a loop that emits log records.
//  2. Per group of rows sharing a stack and an identity: the series-ownership check and one guard.
//  3. Per row (pipeline.go): the row's own emitter and one runner per loop.
//
// A legacy plan is one group whose rows carry no tenant or pipeline, so it assembles as before.
func BuildFromPlan(ctx context.Context, cfg *config.Config, plan tenancy.Plan, cp checkpoint.Checkpointer, coord coordinate.Coordinator, ef EmitterFactory, tf TelemetryFactory, opts Options) (*App, error) {
	reg := newRegistry()
	// Indexed/label allow-list (guard is default-deny, CP-C6): the UNCONDITIONAL union of EVERY registered
	// vendor package's declared content-free keys — quantile (latency/percentile gauges), ai_model/
	// metadata_key/metadata_value (groups), ai_org/response_status_code (portkey logs), session/feedback_key
	// (langsmith sessions), run_type/status (langsmith runs) — PLUS the operator's additive
	// governance.allow_label_keys opt-in. The union is NOT gated on which sources are enabled (#75): every
	// key here is content-free by declaration and each label key is chosen by SOURCE CODE, never derived
	// from upstream data, so a disabled vendor's keys widen the default-deny surface with no live leak path
	// (a Portkey-only deployment allow-lists langsmith's run_type/status etc., harmlessly). Keying it on
	// enabled sources would tighten the surface but needs a per-type registry hook; the union is accepted
	// as-is. The keys live in the vendor packages (portkey/langsmith AllowedLabelKeys), not hardcoded here,
	// per the decoupling hard rule. An un-listed indexed attr is dropped (a Sample) or drops the whole
	// LogRecord (okLog).
	// Operator promotions to the indexed/label tier: top-level governance.allow_label_keys PLUS each
	// loop's settings.extra_indexed_fields (per-loop). The latter is AUTO-allow-listed here so a strip
	// that promotes a field to IndexedAttributes can't then be silently dropped by the default-deny guard
	// (the footgun a separate two-knob design would create).
	// The allow-list itself is per group (pass 2): that group's own opt-ins only.
	operatorPromoted := append(append([]string{}, cfg.Governance.AllowLabelKeys...), optedInIndexedFields(rowSources(plan.Rows))...)
	// Reject a content-floor key (message body / injected PII) named in any operator promotion: the guard's
	// deny floor would otherwise silently neutralise it (deny beats allow), and a silent no-op of operator
	// intent violates the operationally-honest rule. (The owning source ALSO rejects it at construction;
	// this composition-root check is the backstop that can't drift.) source.IsContentFloorKey matches by
	// EXACT key AND by gen_ai content-namespace PREFIX, so a flattened content attr such as
	// gen_ai.prompt.0.content is rejected here too, not only the bare gen_ai.prompt (#97). Fail fast at startup.
	// It runs over every row's opt-ins before any source is built, as it ran over every source entry.
	for _, k := range operatorPromoted {
		if source.IsContentFloorKey(k) {
			return nil, fmt.Errorf("governance.allow_label_keys / settings.extra_indexed_fields: %q is a content-floor key (message body / injected PII) and cannot be promoted to a label", k)
		}
	}
	// [Loki stream-label budget] A logs loop's IndexedAttributes become OTLP resource attrs → Loki stream
	// labels once GS1 promotes them; together with genai-otel-bridge's product identity resource attrs (all in the GC
	// Loki default-promoted set) they consume the tenant's max_label_names_per_series budget. Loki REJECTS
	// (silently drops) a stream over that limit — which the operationally-honest rule forbids — so fail
	// fast here, not at emit time. Ceiling = governance.max_stream_label_keys (default = the GC Loki
	// default 15, tenant-overridable by Grafana staff). NOTE: in the in-cluster-Alloy topology, Alloy's
	// k8s.*/cloud.* enrichment attrs (also default-promoted) share this budget — operators size with
	// headroom. (Default applied here too: a struct-built config that bypassed config.Load has 0.)
	streamLabelCeiling := cfg.Governance.MaxStreamLabelKeys
	if streamLabelCeiling == 0 {
		streamLabelCeiling = config.DefaultMaxStreamLabelKeys
	}
	authLim := logging.NewLimiter(time.Minute)
	// One telemetry value per (tenant, pipeline): every legacy row and the scheduler's fallback share the
	// unlabelled hooks, asked for once, as before plan rows.
	telemetry := map[[2]string]PipelineTelemetry{}
	telemetryFor := func(tenant, pipeline string) PipelineTelemetry {
		k := [2]string{tenant, pipeline}
		t, ok := telemetry[k]
		if !ok {
			t = tf(tenant, pipeline)
			telemetry[k] = t
		}
		return t
	}
	// PASS 1: build every row's source and its loops. Loops are built BEFORE the guards so the per-loop
	// content denylist (#130) can be keyed by each loop's real identity (CheckpointKey.String()), which
	// SanitizeLogs receives — and so we honour a content opt-in ONLY on loops that actually consume it
	// (the logs loops, identified by the source.IndexedKeyDeclarer capability).
	// First every row's secret files, read through opts.Secrets onto copies of the rows. A tenant whose
	// secret cannot be read, or one of whose targets shares an API key with another target, is blocked: its
	// rows are not built and opts.OnTenantBlocked reports it (pipeline.go, readPlanSecrets). Only when every
	// tenant is blocked does assembly fail.
	rows, err := readPlanSecrets(plan.Rows, opts.Secrets, opts.OnTenantBlocked)
	if err != nil {
		return nil, err
	}
	pipes := make([]*pipeline, 0, len(rows))
	nLoops := 0
	for _, row := range rows {
		// The row's own telemetry: tenant and pipeline are empty for a legacy row, so every label set is
		// today's (design §8).
		t := telemetryFor(row.Tenant, row.Pipeline)
		sc := row.Source
		src, err := reg.Build(sc, sourceDeps(t, authLim))
		if err != nil {
			return nil, err
		}
		// #40: loop names are free-form map keys; each source constructs only the fixed names it knows and
		// silently ignores the rest. A typo'd enabled loop (e.g. `log_export` for `logs_export`) would
		// otherwise pass Validate (its cadence/window are even checked, feigning validation) and then never
		// collect — no error, no warning. Reconcile every enabled configured loop name against what the
		// source actually built and fail fast on an unrecognised one (matching CP-H4's unknown-graph
		// fail-fast). The known set comes from src.Loops() so no vendor loop-name knowledge leaks here.
		built := map[string]bool{}
		var builtNames []string
		for _, lp := range src.Loops() {
			if n := lp.Key().Loop; !built[n] {
				built[n] = true
				builtNames = append(builtNames, n)
			}
		}
		for lcName, lc := range sc.Loops {
			if lc.Enabled && !built[lcName] {
				return nil, fmt.Errorf("source %q (type %q): configured loop %q is enabled but not recognised by the source (built loops: %s) — check for a typo", sc.SourceInstance, sc.Type, lcName, strings.Join(builtNames, ", "))
			}
		}
		// The row's scope gate (design §5.1): nil with no scope; refuses a scoped source that cannot assert
		// its scope, and a loop named scope-match in any row.
		gate, err := rowScopeGate(row, src, t, cp, opts.Now)
		if err != nil {
			return nil, err
		}
		// The analytics assertion alone cannot authorise log downloads.
		if err := refuseLogsLoops(row, src); err != nil {
			return nil, err
		}
		// The identity the row's emitter stamps (pass 3), so the budget counts the same keys.
		identity := pipelineIdentity(row)
		identityReserve := len(identity)
		p := &pipeline{row: row, t: t, src: src, gate: gate}
		for _, lp := range src.Loops() {
			lcName := lp.Key().Loop
			lc := sc.Loops[lcName]
			if d, ok := lp.(source.IndexedKeyDeclarer); ok {
				indexed := d.IndexedKeys()
				if row.Pipeline != "" {
					if err := checkLogIdentity(row.Pipeline, identity, indexed, lc); err != nil {
						return nil, err
					}
				}
				if n := identityReserve + len(indexed); n > streamLabelCeiling {
					return nil, fmt.Errorf("loop %q would emit %d Loki stream labels (identity %d + indexed %d) > governance.max_stream_label_keys %d (Loki max_label_names_per_series), reduce settings.extra_indexed_fields / settings.metadata_indexed_fields or verify a higher limit with the stack operator", lcName, n, identityReserve, len(indexed), streamLabelCeiling)
				}
			}
			p.loops = append(p.loops, loopConfigured{loop: lp, cfg: lc})
		}
		nLoops += len(p.loops)
		pipes = append(pipes, p)
	}
	// PASS 2: group the rows that share a stack and an identity. Two writers of one series in one group
	// would collide at the backend, so the series-ownership check runs per group; two groups write to
	// different stacks or under different identities, so they may declare the same metric name (design
	// §4). A legacy plan is one group, so its check is the process-wide one it always was.
	groups := groupPipelines(pipes)
	for _, g := range groups {
		srcs := make([]source.Source, 0, len(g))
		for _, p := range g {
			srcs = append(srcs, p.src)
		}
		if err := source.ValidateOwnership(srcs); err != nil {
			return nil, err
		}
	}
	if nLoops == 0 {
		return nil, fmt.Errorf("no enabled loops")
	}
	vendorKeys := append(append([]string{}, portkey.AllowedLabelKeys()...), langsmith.AllowedLabelKeys()...)
	for _, g := range groups {
		var gloops []loopConfigured
		metadata := make(map[string]source.MetadataDeclarer)
		for _, p := range g {
			gloops = append(gloops, p.loops...)
			for _, l := range p.loops {
				if d, ok := l.loop.(source.MetadataDeclarer); ok {
					metadata[l.loop.Key().String()] = d
				}
			}
		}
		// Build the group's guard now its per-loop denylists (keyed by loop identity) are known. Its
		// allow-list is the vendor keys, the install-wide governance.allow_label_keys and the group's own
		// extra_indexed_fields. It reports through the group's first pipeline's telemetry: in the tenant
		// shape a group is one pipeline; in the legacy shape every row's telemetry is the unlabelled one.
		guard := source.NewGuard(source.GuardConfig{
			AllowLabelKeys: dedupe(append(append(append([]string{}, vendorKeys...), cfg.Governance.AllowLabelKeys...), optedInIndexedFields(pipelineSources(g))...)),
			// Global content denylist = the never-subtractable floor + the ENTIRE gray backstop, NOTHING
			// subtracted. It polices the metrics path (Sample labels, additionally allow-list default-denied) and
			// is the fallback for any logs loop with no per-loop entry. Per-loop gray-field releases live in
			// DenyFieldKeysByLoop (#130) so one loop's opt-in can never weaken another loop's defence-in-depth
			// backstop, and a content opt-in on a metrics loop (which merely warns it away as an unknown setting)
			// has no effect on the guard at all.
			DenyFieldKeys:       contentDenylist(nil),
			DenyFieldKeysByLoop: contentDenyByLoop(gloops),
			MetadataByLoop:      metadata,
			PerSeriesBudget:     cfg.Governance.PerMetricCardinalityBudget, // per-metric cap; config-keyed, default 10k
			OnNewLabelValue:     g[0].t.NewLabelValue,
		})
		for _, p := range g {
			p.guard = guard
		}
	}
	// PASS 3: pair each row's loops with that row's own emitter (pipeline.go).
	var specs []schedule.LoopSpec
	for _, p := range pipes {
		specs = append(specs, p.specs(cfg, cp, ef)...)
	}
	// [#45] Auto-heal the ha.coordinator=none migration trap. buildHA constructs the single-replica Noop
	// with a constant baseline epoch because the checkpoint keys aren't known there (the source graph
	// hadn't been built yet). Now that the loops — hence their CheckpointKeys — exist, read the max epoch
	// any of their durable watermarks was advanced to and floor the Noop to it. Without this, a downgrade
	// from an HA (lease/dynamodb) deployment whose checkpoint reached epoch ≥ 2 would have every Noop write
	// (epoch 1) rejected by the monotonic fence forever (checkpoint_fenced), re-emitting the same window at
	// full cadence until an operator deletes the checkpoint. Single-replica has exactly one writer, so
	// adopting a higher epoch carries no cross-writer risk — but do NOT stamp a maximal sentinel: that
	// re-creates the trap in the none→lease direction (a fresh lease's low epoch would then be fenced). Only
	// Noop is auto-healed; lease/dynamodb own their own epoch. A per-key Load error is non-fatal (logged and
	// skipped — buildHA already emits a loud startup WARN for this hazard); startup must never block on it.
	if noop, ok := coord.(coordinate.Noop); ok {
		cur := max(int64(1), noop.Epoch)
		maxStored := cur
		for _, p := range pipes {
			for _, l := range p.loops {
				wm, err := cp.Load(ctx, l.loop.Key())
				if err != nil {
					slog.Warn("could not read stored checkpoint epoch for ha.coordinator=none auto-heal; if a prior HA deployment advanced this store, writes may be fenced (#45)",
						"loop", l.loop.Key().String(), "err", err)
					continue
				}
				if wm.Epoch > maxStored {
					maxStored = wm.Epoch
				}
			}
		}
		if maxStored > cur {
			coord = coordinate.NoopWithEpoch(maxStored)
			slog.Info("ha.coordinator=none adopted the stored checkpoint epoch to avoid permanently fencing watermark writes after an HA→none downgrade (#45)",
				"epoch", maxStored)
		}
	}
	// Seed the alerted series at 0 so increase() sees the first event after startup (#499).
	// Each row's telemetry seeds that row's loops only. The source hooks use the same source as
	// the runner but keep the bare loop name, so the seed takes both loop names.
	for _, p := range pipes {
		if s, ok := p.t.(interface {
			SeedLoop(id schedule.LoopID, hookLoop string)
		}); ok {
			for _, l := range p.loops {
				s.SeedLoop(schedule.MetricsLoopID(l.loop), l.loop.Key().Loop)
			}
		}
	}
	// A row with a scope gate also seeds its scope_assertion_total results at 0, so the scope-assertion-errors
	// rule's increase() sees the first result after a run of errors. A row with no gate seeds nothing.
	for _, p := range pipes {
		if s, ok := p.t.(interface{ SeedScope() }); ok && p.gate != nil {
			s.SeedScope()
		}
	}
	// Every spec carries its row's telemetry (LoopSpec.Metrics), so the scheduler's own metrics are only
	// the fallback: the unlabelled hooks.
	return &App{
		sched: schedule.NewScheduler(specs, telemetryFor("", "")), coord: coord, specs: specs,
		planHash: plan.Hash(), planRows: len(plan.Rows),
	}, nil
}

// groupPipelines groups pipelines by destination stack (tenancy.StackKey) and identity, in first-seen
// row order, so assembly is deterministic for a given plan.
func groupPipelines(pipes []*pipeline) [][]*pipeline {
	idx := map[string]int{}
	var out [][]*pipeline
	for _, p := range pipes {
		k := groupKey(p.row)
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], p)
	}
	return out
}

// groupKey is a row's stack plus its identity, NUL-separated so no value can forge another key.
func groupKey(row tenancy.Row) string {
	keys := make([]string, 0, len(row.Identity))
	for k := range row.Identity {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(tenancy.StackKey(row.Destination.Endpoint, row.Destination.InstanceID))
	for _, k := range keys {
		b.WriteString("\x00")
		b.WriteString(k)
		b.WriteString("\x00")
		b.WriteString(row.Identity[k])
	}
	return b.String()
}

// sourceDeps builds one pipeline's source hooks from its telemetry (design §4: a source takes its hooks
// when it is built, so they exist before it). authLim is shared by every pipeline: its key carries the
// source instance, which differs per pipeline, so one pipeline's failures cannot throttle another's.
func sourceDeps(m PipelineTelemetry, authLim *logging.Limiter) source.Deps {
	return source.Deps{
		OnMetadata: func(loop, src string, stats source.MetadataStats) {
			if stats.SelectedBytes > 0 {
				m.MetadataSelectedBytes(loop, src, stats.SelectedBytes)
			}
			for reason, count := range stats.Omitted {
				m.MetadataFieldsOmitted(loop, src, reason, count)
			}
		},
		// Wire the upstream-request self-obs histogram into every source's HTTP client (decoupled: httpx
		// emits a RequestInfo, selfobs records it; neither imports the other).
		UpstreamObserver: func(i httpx.RequestInfo) {
			m.ObserveUpstreamRequest(i.Target, i.Method, i.StatusCode, i.Err, i.Duration)
		},
		// [settle-exceedance] Wire the settle-exceedance signal: a source that re-observes an
		// already-emitted (settled) bucket change value calls this hook; it does NOT re-emit (DESIGN
		// §3.3/F6). Mirrors the guard's OnNewLabelValue wiring below, so the composition root owns the
		// metrics binding.
		OnBucketRevised: m.BucketRevisedAfterSettle,
		// Capability/permission conditions and incomplete-data events are separate closed contracts.
		// Source packages pass typed constants; these adapters are the only conversion to the schedule
		// metrics seam's deliberately plain strings.
		OnCapability: func(loop, sourceInstance, graph string, state source.CapabilityState) {
			m.SourceCapability(loop, sourceInstance, graph, string(state))
		},
		OnDataIncomplete: func(loop, sourceInstance string, reason source.IncompleteReason) {
			m.SourceDataIncomplete(loop, sourceInstance, string(reason))
		},
		// [followup §9] An upstream 401/403 already surfaces as a retryable Collect error (window_lag
		// rises), but that is indistinguishable in metrics from a generic slow/erroring endpoint. Wire
		// OnAuthError to AuthError{loop,source} so a credential failure (wrong/expired key, missing scope)
		// is its OWN alertable signal — AND a rate-limited WARN so it's visible on `kubectl logs`, not
		// only in self-metrics.
		OnAuthError: authErrorHook(m, authLim),
	}
}

// Run serves health and runs the scheduler under the coordinator until ctx is cancelled.
// [AR-H-beat] `beat` is wired into the scheduler so /healthz reflects loop progress.
// [CP-C5] `setLeader` toggles leadership so a standby (not running the scheduler) stays healthy.
func (a *App) Run(ctx context.Context, health http.Handler, healthAddr string, markReady, beat func(), setLeader func(bool)) error {
	a.sched.SetBeat(beat)
	// [CP-R3/M8] A health-server bind failure (e.g. port in use) must ABORT the app synchronously —
	// not run probe-less and blind. Cancel the run context on failure and surface the error.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	// [#72] ReadHeaderTimeout bounds slow-header (Slowloris) clients dribbling request headers to hold
	// health-server goroutines/FDs open — which would starve liveness/readiness probes and get an
	// otherwise-healthy leader killed (also satisfies gosec G114). Health responses are tiny and fast,
	// so a whole-request ReadTimeout is safe too.
	srv := &http.Server{Addr: healthAddr, Handler: health, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second}
	srvErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("health server failed", "err", err)
			srvErr <- err
			cancel()
		}
	}()
	defer func() { _ = srv.Shutdown(context.Background()) }()
	markReady()
	err := a.coord.Run(runCtx, func(leaderCtx context.Context) {
		// Run-time evidence (design §5.4): which plan this leader runs, each time it is elected, so the
		// hash can be compared with the one the config check printed.
		slog.Info("leader elected", "plan_hash", a.planHash, "plan_rows", a.planRows)
		setLeader(true)        // [CP-C5] now leader → /healthz judges this replica's heartbeat
		defer setLeader(false) // demotion → back to standby-healthy
		a.sched.Run(leaderCtx) // blocks until leadership/ctx ends
	})
	select {
	case se := <-srvErr:
		return fmt.Errorf("health server bind failed: %w", se) // → main fatal → pod restart
	default:
		return err
	}
}

// grayBackstopDenyKeys are content/free-text fields that are content-free-BY-DEFAULT (the per-loop strip
// drops them via default-deny) but are kept on the guard denylist as DEFENCE-IN-DEPTH — the second
// independent layer that catches a hypothetical strip-allow-list regression. They are the "gray" tier:
// SUBTRACTABLE. When an operator explicitly opts one into a loop's record allow-list
// (settings.extra_record_fields), it is removed from the EFFECTIVE denylist for that deployment so the
// guard doesn't drop the whole record (okLog) — content-governance is the customer's policy call (see
// the content-governance-configurable rationale). A deployment that opts in NOTHING keeps the full
// backstop; only the specific opted-in keys are released. Contrast source.AbsoluteNeverDenyKeys (the
// never-subtractable, never-opt-in-able floor of message bodies + injected PII).
func grayBackstopDenyKeys() []string {
	// NOTE: inputs_preview/outputs_preview are NOT here — they are truncated renderings of the actual
	// prompt/response (LLM content), so they were promoted to the never-subtractable content FLOOR
	// (source.AbsoluteNeverDenyKeys) and can no longer be opted in via any knob (#95). "no LLM content to
	// Grafana Cloud — ever" (followup.md). The keys below are content-free-BY-DEFAULT free-text/operational
	// fields: subtractable defence-in-depth only.
	return source.GrayFields()
}

// contentDenylist is the outbound field denylist (defence beyond data-minimisation, Cdx-H7): the
// DEFENCE-IN-DEPTH backstop to a source's own content strip — if a strip allow-list ever regresses, the
// guard still blocks any emitted field whose key is named here (a denied key in either attr map drops
// the WHOLE record — okLog). It is the FLOOR (source.AbsoluteNeverDenyKeys — message bodies + the two
// Portkey-injected PII/config fields, never subtractable) PLUS the gray backstop tier MINUS the fields
// any enabled loop explicitly opted into its record allow-list (so the guard does not silently eat an
// opted-in record). The floor is added unconditionally, so opting in a body never weakens it.
//
// [logs_export, lane-F review HIGH] `metadata` + `portkeyHeaders` (in the floor) are the two fields the
// Portkey PoC proved are injected into the export payload REGARDLESS of requested_data (PoC §3 — customer
// PII: owner names, RITM ticket ids, data_classification; and gateway config). The strips drop them, but
// they MUST also be on this list so the guard is a true independent second layer for the live leak.
// dedupe returns xs with duplicate entries removed, preserving first-seen order. Used to union the
// per-vendor label-key lists (`quantile` is emitted by both vendors) plus the operator opt-in.
func dedupe(xs []string) []string {
	seen := make(map[string]bool, len(xs))
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func contentDenylist(optedIn map[string]bool) []string {
	out := source.AbsoluteNeverDenyKeys() // floor — always denied, never subtracted
	for _, g := range grayBackstopDenyKeys() {
		if !optedIn[g] { // released only when explicitly opted in by a loop
			out = append(out, g)
		}
	}
	return out
}

// loopConfigured pairs a built loop with its per-loop config, so the composition root can build the
// runners AND the per-loop content denylist (#130) from one collected slice.
type loopConfigured struct {
	loop source.Loop
	cfg  config.LoopConfig
}

// optedInContentFieldsForLoop is the union of a SINGLE loop's THREE content-governance opt-in knobs —
// settings.extra_record_fields ∪ extra_indexed_fields ∪ metadata_record_fields (cross-source conventions
// — the per-loop strips read these same keys). It is governance wiring, not vendor/domain knowledge (the
// key names are generic and the values are operator policy, not defaults). A gray backstop field named in
// ANY knob is an explicit opt-in and is subtracted from THIS loop's effective denylist, so the guard
// cannot silently deny-drop a field the operator promoted+allow-listed for the loop (#51). A floor field
// present here is still kept denied (contentDenylist never subtracts the floor) and is rejected fail-fast
// by the owning source / the composition-root floor check.
func optedInContentFieldsForLoop(lc config.LoopConfig) map[string]bool {
	out := map[string]bool{}
	for _, knob := range []string{"extra_record_fields", "extra_indexed_fields", "metadata_record_fields"} {
		for f := range strings.SplitSeq(lc.Settings[knob], ",") {
			if f = strings.TrimSpace(f); f != "" {
				out[f] = true
			}
		}
	}
	return out
}

// optedInContentFields is the union of optedInContentFieldsForLoop across every ENABLED loop of the given
// source configs (a group's, or every row's). It is no
// longer used to build the guard (that is now strictly per-loop — see contentDenyByLoop, #130), but is
// retained as the union primitive exercised by the focused #51 denylist-composition tests.
func optedInContentFields(sources []config.SourceConfig) map[string]bool {
	out := map[string]bool{}
	for _, sc := range sources {
		if !sc.Enabled {
			continue
		}
		for _, lp := range sc.Loops {
			if !lp.Enabled {
				continue
			}
			for f := range optedInContentFieldsForLoop(lp) {
				out[f] = true
			}
		}
	}
	return out
}

// contentDenyByLoop builds the PER-LOOP effective content denylist for the logs path (#130), keyed by each
// loop's identity (CheckpointKey.String() — the same string the runner passes to Guard.SanitizeLogs). It
// scopes the gray-backstop subtraction so an opt-in on one loop can NEVER widen another loop's allowed
// set (fixing the cross-loop bleed), and it honours the opt-in ONLY on loops that actually consume it —
// the LOGS loops, identified by the source.IndexedKeyDeclarer capability (implemented solely by the two
// logs loops). A metrics loop that merely warns extra_record_fields away as an unknown setting gets NO
// entry, so its stray opt-in has no effect on the guard; such a loop falls back to the full global
// backstop (GuardConfig.DenyFieldKeys). Vendor-neutral: it uses a generic capability, no loop-name knowledge.
func contentDenyByLoop(loops []loopConfigured) map[string][]string {
	out := map[string][]string{}
	for _, l := range loops {
		if _, isLogs := l.loop.(source.IndexedKeyDeclarer); !isLogs {
			continue // a metrics loop does not consume the content-governance knobs — do not release anything
		}
		out[l.loop.Key().String()] = contentDenylist(optedInContentFieldsForLoop(l.cfg))
	}
	return out
}

// optedInIndexedFields is the ordered, de-duplicated union, over the given source configs (a group's for
// its guard, every row's for the content-floor check), of every enabled loop's
// settings.extra_indexed_fields — the per-loop INDEXED-tier (Loki stream-label) promotion. The
// composition root auto-allow-lists these in the guard (so a promoted indexed attr is never silently
// dropped) and floor-rejects any content key. Same generic-wiring rationale as optedInContentFields (no
// vendor/domain knowledge — a generic key name + operator-policy values). NOTE: only the LOGS loops
// (portkey logs_export, langsmith runs) actually consume the key in their strip; on a metrics loop the
// key is a no-op (allow-listing it here is harmless, and a floor key is still rejected) — matching the
// pre-existing extra_record_fields behaviour.
func optedInIndexedFields(sources []config.SourceConfig) []string {
	var out []string
	seen := map[string]bool{}
	for _, sc := range sources {
		if !sc.Enabled {
			continue
		}
		for _, lp := range sc.Loops {
			if !lp.Enabled {
				continue
			}
			for f := range strings.SplitSeq(lp.Settings["extra_indexed_fields"], ",") {
				if f = strings.TrimSpace(f); f != "" && !seen[f] {
					seen[f] = true
					out = append(out, f)
				}
			}
		}
	}
	return out
}
