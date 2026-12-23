// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/httpx"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
	"github.com/rknightion/genai-otel-bridge/internal/telemetry/semconv"
)

// Export job phases (the logs-export lifecycle state machine, PoC §6). One Collect advances the machine
// by at most one non-blocking step; the phase + job state ride in model.Watermark.Cursor (JSON) so the
// FROZEN Loop/Collect seam is unchanged and a leader change resumes the in-flight job idempotently.
const (
	phaseIdle        = "idle"        // between windows — Time = last fully-emitted win_max
	phaseCreated     = "created"     // export job created (draft), not yet started
	phasePolling     = "polling"     // job queued/in_progress — waiting for success
	phaseDownloading = "downloading" // job success — streaming/chunking the signed-URL file
	phaseBlocked     = "blocked"     // window exceeds max_pages_per_window — re-raise loud each tick, never re-create the draft (#141)
)

// exportCursor is the in-flight export job state for ONE window (one page at a time). Watermark.Time is
// the last FULLY-emitted window's win_max (monotonic, forward-only); this cursor carries the
// not-yet-complete window's progress and only clears back to idle when the whole window is emitted.
type exportCursor struct {
	Phase          string `json:"phase"`
	Binding        string `json:"binding,omitempty"` // scoped checkpoint fingerprint, checked again on resume
	JobID          string `json:"job_id,omitempty"`
	WinMin         string `json:"win_min,omitempty"`          // RFC3339 — the window THIS job set covers
	WinMax         string `json:"win_max,omitempty"`          // RFC3339
	Page           int    `json:"page,omitempty"`             // current_page being processed (0-indexed)
	Pages          int    `json:"pages,omitempty"`            // ceil(total_records/page_size), learned at create
	TotalRecords   int    `json:"total_records,omitempty"`    // matched count, fixed at create
	PageOffsetDone int    `json:"page_offset_done,omitempty"` // LINES of the current page already consumed (chunk resume; the correctness fallback)
	PageByteOffset int64  `json:"page_byte_offset,omitempty"` // [#61] BYTES of the current page already consumed (line-boundary) — sent as an HTTP Range on resume so a multi-chunk page does not re-transfer/re-scan the consumed prefix; degrades to PageOffsetDone line-skip if the server ignores Range
	PollDeadline   string `json:"poll_deadline,omitempty"`    // RFC3339Nano — abandon (cancel+restart) a job still running past this
	// LifecycleTraceID/LifecycleSpanID identify the first self-APM step for this in-flight window.
	// They are checkpoint-only correlation state: never product-log attributes or labels. Later ticks
	// create their own timing spans and link to this completed first step rather than pretending a
	// cancelled tick context can be kept alive across a leader change.
	LifecycleTraceID string `json:"lifecycle_trace_id,omitempty"`
	LifecycleSpanID  string `json:"lifecycle_span_id,omitempty"`
}

// decodeCursor parses the Watermark.Cursor. An empty cursor (first run / after a clean window) OR an
// unparseable one resets to idle — re-pulling the window from scratch is free and idempotent (the S3
// object is stable; we never re-run a successful export, only re-download), so a corrupt cursor is a
// safe restart, not a crash.
func decodeCursor(s string) exportCursor {
	if s == "" {
		return exportCursor{Phase: phaseIdle}
	}
	var c exportCursor
	if err := json.Unmarshal([]byte(s), &c); err != nil || c.Phase == "" {
		return exportCursor{Phase: phaseIdle}
	}
	return c
}

func (c exportCursor) encode() string {
	b, _ := json.Marshal(c)
	return string(b)
}

// logsExportLoop is the STATEFUL Portkey logs-export loop (RP2 / Cdx-C6). Unlike the analytics
// (time-bucketed) and groups (snapshot) loops, a single Portkey "export" is a multi-step job lifecycle
// (create → start → poll → download → page), so this loop encodes a state machine in Watermark.Cursor
// and advances it by at MOST one non-blocking step per Collect — keeping the FROZEN Loop/Collect seam.
//
// Watermark.Time = the last FULLY-emitted window's win_max (monotonic, forward-only, gap-free as for
// metrics). The Cursor carries the in-flight window's job state. DELIVERY IS AT-LEAST-ONCE for logs (not
// the exactly-once gap-free guarantee of the metric plane): an in-flight page resumes via the cursor
// (re-download the stable S3 object, skip to page_offset_done), but a job FAILURE or a mid-window leader
// change restarts the window from page 0 and may re-emit an already-emitted page — Loki tolerates
// duplicate operational records, and a completed window (Time advanced) is never re-pulled.
type logsExportLoop struct {
	baseURL, authHdr, authVal string
	hc                        *httpx.Client // control-plane lifecycle calls (shared limiter w/ the other loops)
	dlClient                  *httpx.Client // signed-URL object download (AllowHosts = signedURLAllowHosts)
	sourceInstance            string
	workspaceID               string
	scope                     config.ScopeConfig
	workspaceFromScope        bool
	cadence                   time.Duration
	window, settle            time.Duration
	maxBackfill               time.Duration
	pageSize                  int
	maxPagesPerWindow         int
	chunkMaxRecords           int
	downloadMaxBytes          int64 // 0 ⇒ defaultDownloadMaxBytes; a loop field so the truncation path is testable
	maxLineBytes              int   // 0 ⇒ maxLogLineBytes; a loop field so the oversize-line skip path is testable without a multi-MiB fixture
	allowPrivate              bool  // mirrors cfg.HTTP.AllowPrivate: gates the http:// signed-URL carve-out (#139) — https-only unless an in-VPC/self-hosted deployment opted into private/cleartext
	jobPollTimeout            time.Duration
	requestedData             []string
	signedURLAllowHosts       []string
	policy                    fieldPolicy
	// useCase is the resolved api_key_use_case slug for this fan-out instance (empty ⇒ legacy/unlabelled).
	// apiKeyIDs is the comma-separated list of API key UUIDs to scope the export filter (empty ⇒ all keys).
	useCase   string
	apiKeyIDs string
	// onDataIncomplete, if set, counts a failed/abandoned export job as an alertable self-metric so a
	// flapping export is visible in metrics, not just logs — distinct from window_lag (the "stuck" symptom).
	// nil ⇒ log only.
	onDataIncomplete func(loop, instance string, reason source.IncompleteReason)
	onMetadata       func(loop, source string, stats source.MetadataStats)
	onAuthError      func(loop, source string) // followup §9: 401/403 on a lifecycle call → own alertable signal
	// onCapability, if set, receives the schema-changed state when the create response loses id/total.
	onCapability func(loop, instance, graph string, state source.CapabilityState)
	now          func() time.Time
}

// jobFailed records an export-job failure/abandonment as a loud, counted, alertable event.
func (l *logsExportLoop) jobFailed(reason source.IncompleteReason) {
	if l.onDataIncomplete != nil {
		l.onDataIncomplete("logs_export", l.sourceInstance, reason)
	}
}

// backfillSkipped records that a watermark older than max_backfill was clamped to the floor, dropping the
// unstorable span (the LangSmith runs loop counts the same event).
func (l *logsExportLoop) backfillSkipped() {
	if l.onDataIncomplete != nil {
		l.onDataIncomplete("logs_export", l.sourceInstance, source.IncompleteBackfillSkipped)
	}
}

// traceIDUnparsed counts a record whose CONFIGURED trace-id metadata field was present but not a parseable
// UUID, so the OTLP trace_id mapping was lost (the raw value still ships as a record attr). Reuses the
// data-incomplete self-metric so a fleet-wide broken mapping — operator configured logs↔traces correlation,
// upstream changed the format — is alertable rather than silently 0% effective.
func (l *logsExportLoop) traceIDUnparsed() {
	if l.onDataIncomplete != nil {
		l.onDataIncomplete("logs_export", l.sourceInstance, source.IncompleteTraceIDUnparsed)
	}
}

// lineOversize counts a single JSONL export line that exceeded maxLogLineBytes and was SKIPPED (the line
// offset still advances, so the loop never wedges re-reading the same bytes forever). Reuses the
// data-incomplete self-metric so an over-long line is loud + alertable — matching the "skipped loudly" contract
// in CLAUDE.md — rather
// than a silent gap. The oversized bytes are NEVER parsed or stringified (they may be content-bearing).
func (l *logsExportLoop) lineOversize() {
	if l.onDataIncomplete != nil {
		l.onDataIncomplete("logs_export", l.sourceInstance, source.IncompleteLineOversize)
	}
}

// lineMalformed counts a single JSONL export line that failed json.Unmarshal and was SKIPPED (the line
// offset still advances, so the page always completes and the loop never re-attempts the bad bytes). Reuses
// data-incomplete self-metric so a SYSTEMATIC upstream format change — every line failing to parse, zero
// records emitted while the
// window completes cleanly — is alertable via rate(...)>0, not a silent 100% drop that only shows in a
// Warn log the metrics-based self-obs stack never turns into an alert (#66). Mirrors lineOversize /
// export_failed / trace_id_unparsed.
func (l *logsExportLoop) lineMalformed() {
	if l.onDataIncomplete != nil {
		l.onDataIncomplete("logs_export", l.sourceInstance, source.IncompleteLineUnparseable)
	}
}

func (l *logsExportLoop) Cadence() time.Duration { return l.cadence }

// SeriesNames declares NO metric series: the logs_export loop emits OTLP logs, not metric samples, so it
// owns nothing in the metric-name space. It implements SeriesDeclarer (returning an empty slice) so
// source.ValidateOwnership can enforce that EVERY loop declares — a sample-emitting loop that forgets to
// is a wiring bug, not silently exempted (#63). This does NOT make it a metric loop (Key() still emits no
// SeriesDeclarer-derived fingerprint; the log schema fingerprint is IndexedKeys()).
func (l *logsExportLoop) SeriesNames() []string { return nil }

// IndexedKeys returns the full set of record fields this loop promotes to LogRecord.IndexedAttributes
// (OTLP resource attrs → Loki stream labels via GS1): the base content-free allow-list ∪
// settings.extra_indexed_fields and explicitly promoted metadata keys. Sorted, for a
// deterministic Loki-budget error message and Key fingerprint. Satisfies source.IndexedKeyDeclarer — the
// composition root budgets these against the Loki max_label_names_per_series limit.
func (l *logsExportLoop) IndexedKeys() []string {
	idx := make([]string, 0, len(l.policy.indexed))
	for k := range l.policy.indexed {
		idx = append(idx, k)
	}
	idx = append(idx, l.policy.promotedKeys()...)
	sort.Strings(idx)
	return idx
}

// Key fingerprints the loop's emitted-log SCHEMA (the indexed attribute key set) so a change to what we
// promote bootstraps a fresh watermark (F37). Logs declare no metric series: SeriesNames returns an
// empty set (#63), so there is nothing to ownership-check against the metric plane.
//
// Fan-out instances (one per use-case) fold the slug into the naming component so they each own a
// distinct per-cursor watermark — ownership-safe because the loop declares an EMPTY series set (no
// duplicate-series risk). The legacy unlabelled path (useCase=="") leaves naming=="logs_export" (unchanged key).
func (l *logsExportLoop) Key() model.CheckpointKey {
	naming := l.naming()
	if l.workspaceFromScope {
		// Keep the legacy key and self-metric labels stable. Scope and endpoint
		// changes must never resume the previous target's in-flight export.
		naming += fmt.Sprintf(",endpoint=%q,workspace=%q,id=%q", l.baseURL, l.scope.Name, l.scope.ID)
	}
	return model.CheckpointKey{
		SourceInstance:    l.sourceInstance,
		Loop:              "logs_export",
		OutputFingerprint: model.Fingerprint(l.IndexedKeys(), naming),
	}
}

// naming is the key's naming component: "logs_export", plus the use-case slug for a fan-out instance.
func (l *logsExportLoop) naming() string {
	if l.useCase == "" {
		return "logs_export"
	}
	return "logs_export,api_key_use_case=" + l.useCase
}

// MetricsLoopName labels the self-metrics of a fan-out instance with the key's naming component
// (which folds in the configured use-case slug), so instances that share Key().Loop keep distinct
// last_success / window_lag / queue_depth series. The legacy unlabelled path keeps "logs_export". [#387]
func (l *logsExportLoop) MetricsLoopName() string { return l.naming() }

// IsDownload marks only the step that can return a chunk of log records.
func (l *logsExportLoop) IsDownload(since model.Watermark) bool {
	return decodeCursor(since.Cursor).Phase == phaseDownloading
}

// Collect advances the export state machine by one step. It returns either an EMPTY batch with the
// watermark unchanged (a job is mid-flight — the loop does not stall and window_lag reflects in-flight
// work), a cursor-only batch (a non-emitting lifecycle step — persisted so the next tick resumes), or a
// populated batch (a download chunk's Logs, with Time advanced only when the WHOLE window completes).
// Any control-plane error returns it verbatim: the scheduler does not advance and re-pulls next tick
// (loud, idempotent — the cursor is unchanged so the step is simply re-done).
func (l *logsExportLoop) Collect(ctx context.Context, since model.Watermark) (model.Batch, error) {
	now := l.now()
	cur := decodeCursor(since.Cursor)
	if l.scope != (config.ScopeConfig{}) {
		expired, err := l.scopedResume(cur, now)
		if err != nil {
			return model.Batch{}, err
		}
		if expired {
			// The next idle step counts the skipped span at the backfill floor.
			// A first window has no committed frontier to trigger that check.
			if since.Time.IsZero() {
				l.backfillSkipped()
			}
			return model.Batch{Key: l.Key(), Watermark: l.resetIdle(since.Time)}, nil
		}
	}
	ctx, span := l.startLifecycleStep(ctx, cur)
	var batch model.Batch
	var err error
	switch cur.Phase {
	case phaseCreated:
		batch, err = l.stepCreated(ctx, since, cur)
	case phasePolling:
		batch, err = l.stepPolling(ctx, since, cur, now)
	case phaseDownloading:
		batch, err = l.stepDownloading(ctx, since, cur)
	case phaseBlocked:
		batch, err = l.stepBlocked(since, cur, now)
	default: // phaseIdle (and any unrecognised phase, which decodeCursor already normalises to idle)
		batch, err = l.stepIdle(ctx, since, now)
	}
	if err != nil {
		// Error text can contain upstream details, so self-APM records only a fixed status description.
		span.SetStatus(codes.Error, "lifecycle step failed")
	} else {
		l.persistLifecycleLink(&batch, cur, span.SpanContext())
	}
	span.End()
	return batch, err
}

const logsExportTracerName = "genai-otel-bridge/selfobs"

// startLifecycleStep makes each non-blocking lifecycle action independently timed. The scheduler's
// loop.tick context remains this tick's parent; the durable link is intentionally a link rather than a
// parent because no tick context survives the scheduler/leader hand-off.
func (l *logsExportLoop) startLifecycleStep(ctx context.Context, cur exportCursor) (context.Context, trace.Span) {
	options := make([]trace.SpanStartOption, 0, 1)
	if parent, ok := cur.lifecycleSpanContext(); ok {
		options = append(options, trace.WithLinks(trace.Link{SpanContext: parent}))
	}
	return otel.Tracer(logsExportTracerName).Start(ctx, lifecycleStepName(cur), options...)
}

func lifecycleStepName(cur exportCursor) string {
	switch cur.Phase {
	case phaseCreated:
		if cur.JobID == "" {
			return semconv.PortkeyLogsExportPageSpan
		}
		return semconv.PortkeyLogsExportStartSpan
	case phasePolling:
		return semconv.PortkeyLogsExportPollSpan
	case phaseDownloading:
		return semconv.PortkeyLogsExportDownloadSpan
	case phaseBlocked:
		return semconv.PortkeyLogsExportBlockedSpan
	default:
		return semconv.PortkeyLogsExportCreateSpan
	}
}

// persistLifecycleLink copies an existing lifecycle link forward, or stores this first step's identity
// in a non-idle cursor. Additive cursor fields preserve all existing checkpoint encodings unchanged.
func (l *logsExportLoop) persistLifecycleLink(batch *model.Batch, prior exportCursor, current trace.SpanContext) {
	next := decodeCursor(batch.Watermark.Cursor)
	if next.Phase == phaseIdle {
		return // no in-flight lifecycle to correlate
	}
	if priorTrace, ok := prior.lifecycleSpanContext(); ok {
		next.LifecycleTraceID = priorTrace.TraceID().String()
		next.LifecycleSpanID = priorTrace.SpanID().String()
	} else if current.IsValid() {
		next.LifecycleTraceID = current.TraceID().String()
		next.LifecycleSpanID = current.SpanID().String()
	}
	batch.Watermark.Cursor = next.encode()
}

func (c exportCursor) lifecycleSpanContext() (trace.SpanContext, bool) {
	traceID, err := trace.TraceIDFromHex(c.LifecycleTraceID)
	if err != nil {
		return trace.SpanContext{}, false
	}
	spanID, err := trace.SpanIDFromHex(c.LifecycleSpanID)
	if err != nil {
		return trace.SpanContext{}, false
	}
	ctx := trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID, Remote: true})
	return ctx, ctx.IsValid()
}

// stepIdle starts a new window. It computes [winMin, winMax] (winMax clamped to the settled cutoff
// now-settle), and if nothing has settled yet returns an empty batch with no advance. Otherwise it
// CREATES the page-0 export (learning total_records ⇒ pages) and moves to `created`. An empty window
// (total 0) advances to winMax after identity verification for a scoped job. A window whose page count exceeds
// max_pages_per_window is a mis-sized window: error loudly (no silent tail-drop) so the operator shrinks
// `window`. Time is unchanged on the created transition (the window isn't done yet).
func (l *logsExportLoop) stepIdle(ctx context.Context, since model.Watermark, now time.Time) (model.Batch, error) {
	// [backfill floor] A watermark older than now-maxBackfill is unstorable — its logs would be rejected
	// by the Loki accept horizon (too-old), so creating an export for it is wasted work. windowBoundsFor
	// clamps winMin to the floor; we log the skipped span here (loud), mirroring the analytics loop's
	// max_backfill clamp (F25). The abandoned span is honestly logged; downstream too-old rejects would
	// otherwise count it.
	skippedBackfill := false
	if raw := since.Time; !raw.IsZero() {
		if floor := l.backfillFloor(now); raw.Before(floor) {
			skippedBackfill = true
			slog.Warn("portkey logs_export: watermark older than max_backfill — skipping the unstorable span",
				"from", raw.UTC().Format(time.RFC3339), "floor", floor.UTC().Format(time.RFC3339), "source", l.sourceInstance)
		}
	}
	winMin, winMax, settled := l.windowBoundsFor(since.Time, now)
	if !settled {
		return model.Batch{Key: l.Key(), Watermark: since}, nil // nothing settled yet — empty, no advance
	}
	jobID, total, err := l.createExport(ctx, winMin, winMax, 0)
	if err != nil {
		return model.Batch{}, err
	}
	if skippedBackfill {
		// Counted once, on the tick that creates the export (an unsettled tick or a failed create returns
		// above), so a long skip is alertable without counting every waiting tick. The scheduler's
		// backfill_unstorable count is gated on LoopSpec.Window > 0, which this loop forces to 0, so it never
		// fires here.
		l.backfillSkipped()
	}
	pages := total / l.pageSize
	if total%l.pageSize != 0 {
		pages++
	}
	if total == 0 && !l.workspaceFromScope {
		// Empty settled window: nothing to emit — advance the frontier to winMax, back to idle.
		return model.Batch{Key: l.Key(), Watermark: model.Watermark{Time: winMax}}, nil
	}
	if l.maxPagesPerWindow > 0 && pages > l.maxPagesPerWindow {
		// [#141] The draft export for this window was JUST created server-side; Portkey has no delete API
		// and cancel is invalid on a draft, so returning a bare error here (no cursor persisted) would make
		// the next tick re-enter stepIdle with the identical window and create ANOTHER orphaned draft —
		// forever, once per tick, each burning a shared rate-limiter token. Instead PARK the window: persist
		// a blocked marker (bounds + learned pages) so subsequent ticks re-raise the loud error from cursor
		// state via stepBlocked WITHOUT re-creating. Fire the alertable metric once on entry; the frontier
		// does not advance (window_lag keeps growing — loud). The block clears once a setting
		// changes the window (operator shrinks `window`), see blockStands.
		slog.Error("portkey logs_export: window exceeds max_pages_per_window — parking (loud, no advance, no re-create) until `window` is shrunk",
			"win_min", winMin.UTC().Format(time.RFC3339), "win_max", winMax.UTC().Format(time.RFC3339),
			"pages", pages, "max_pages_per_window", l.maxPagesPerWindow, "source", l.sourceInstance)
		l.jobFailed(source.IncompleteWindowOversize)
		cur := exportCursor{
			Phase:  phaseBlocked,
			WinMin: winMin.UTC().Format(time.RFC3339Nano), WinMax: winMax.UTC().Format(time.RFC3339Nano),
			Pages: pages, TotalRecords: total,
		}
		return model.Batch{Key: l.Key(), Watermark: l.advanceCursor(since.Time, cur)}, nil
	}
	cur := exportCursor{
		Phase: phaseCreated, JobID: jobID,
		WinMin: winMin.UTC().Format(time.RFC3339Nano), WinMax: winMax.UTC().Format(time.RFC3339Nano),
		Page: 0, Pages: pages, TotalRecords: total,
	}
	return model.Batch{Key: l.Key(), Watermark: l.advanceCursor(since.Time, cur)}, nil
}

// windowBoundsFor computes the [winMin, winMax] export window for the last-emitted watermark time and now:
// the bootstrap (zero → one window back), the max_backfill floor clamp, and the settled upper-bound clamp
// (now-settle). settled=false ⇒ nothing has settled yet (winMax ≤ winMin). Shared by stepIdle and
// blockStands so the check of a parked first window sees the IDENTICAL window math.
func (l *logsExportLoop) windowBoundsFor(sinceTime, now time.Time) (winMin, winMax time.Time, settled bool) {
	winMin = sinceTime
	if winMin.IsZero() {
		winMin = now.Add(-l.window)
	}
	if floor := l.backfillFloor(now); winMin.Before(floor) {
		winMin = floor
	}
	winMax = winMin.Add(l.window)
	if cutoff := now.Add(-l.settle); winMax.After(cutoff) {
		winMax = cutoff
	}
	return winMin, winMax, winMax.After(winMin)
}

// stepBlocked re-surfaces a window-exceeds-max_pages_per_window stall each tick WITHOUT re-creating the
// export draft (the orphan-spam fix, #141): it re-raises the loud error with no advance, so window_lag
// grows. Once a setting changes the window (see blockStands) it drops the block and restarts from idle, so
// the new window is created and sized afresh next tick.
func (l *logsExportLoop) stepBlocked(since model.Watermark, cur exportCursor, now time.Time) (model.Batch, error) {
	curMin, curMax, ok := cur.windowBounds()
	if ok && l.blockStands(since.Time, curMin, curMax, now) {
		return model.Batch{}, fmt.Errorf("portkey logs_export: window [%s..%s] needs %d pages > max_pages_per_window %d — shrink `window` below %s",
			curMin.Format(time.RFC3339), curMax.Format(time.RFC3339), cur.Pages, l.maxPagesPerWindow, curMax.Sub(curMin))
	}
	if ok && since.Time.IsZero() {
		// A first window is planned again from the clock, so it can start later than the parked one. Count the
		// logs in between. With a saved position stepIdle resumes there and counts any clamp itself.
		if winMin, _, _ := l.windowBoundsFor(since.Time, now); winMin.After(curMin) {
			slog.Warn("portkey logs_export: parked first window re-planned from a later start, skipping the span between",
				"from", curMin.Format(time.RFC3339), "to", winMin.UTC().Format(time.RFC3339), "source", l.sourceInstance)
			l.backfillSkipped()
		}
	}
	return model.Batch{Key: l.Key(), Watermark: l.resetIdle(since.Time)}, nil
}

// blockStands reports whether the current settings still give the parked window [curMin, curMax]. The clock
// alone must never clear a block: Portkey cannot delete a draft, and a parked position never moves, so a
// window compared at a later time would make a new draft every second tick (#810, #818).
func (l *logsExportLoop) blockStands(sinceTime, curMin, curMax, now time.Time) bool {
	if sinceTime.IsZero() {
		// Both bounds came from the clock and the window ended at now-settle, so go back to the time it was
		// planned: the bounds then differ only if the settings changed.
		winMin, winMax, settled := l.windowBoundsFor(sinceTime, curMax.Add(l.settle))
		return settled && winMin.Equal(curMin) && winMax.Equal(curMax)
	}
	// The window may have been cut short by the settle cutoff, so its length is at most the `window` it was
	// planned with. Only a `window` below that length can give a smaller export from the same start.
	if l.window < curMax.Sub(curMin) {
		return false
	}
	// A window that starts after the saved position started at the backfill floor. The floor only moves
	// forward, so a floor before that start means max_backfill was raised and older logs are in reach again.
	// A lowered max_backfill looks the same as an ageing position, so it does not clear the block.
	return curMin.Equal(sinceTime) || !l.backfillFloor(now).Before(curMin)
}

// stepCreated starts the in-flight job. JobID=="" means a page-rollover left a new page to CREATE first
// (deferred from stepDownloading so a failed chunk-emit never orphans a job): create it, stay `created`.
// Otherwise start the existing draft and move to `polling`, stamping the abandon deadline.
func (l *logsExportLoop) stepCreated(ctx context.Context, since model.Watermark, cur exportCursor) (model.Batch, error) {
	if cur.JobID == "" {
		winMin, winMax, ok := cur.windowBounds()
		if !ok {
			return model.Batch{Key: l.Key(), Watermark: l.resetIdle(since.Time)}, nil
		}
		jobID, _, err := l.createExport(ctx, winMin, winMax, cur.Page)
		if err != nil {
			return model.Batch{}, err
		}
		cur.JobID = jobID
		return model.Batch{Key: l.Key(), Watermark: l.advanceCursor(since.Time, cur)}, nil
	}
	if l.workspaceFromScope {
		// The preceding tick saved the candidate even for a zero total. On
		// missing proof, retry this same draft without starting or replacing it.
		if _, err := l.pollExport(ctx, cur.JobID); err != nil {
			if isLostJob(err) {
				return l.restartLostJob(since, cur), nil
			}
			return model.Batch{}, err
		}
		if cur.TotalRecords == 0 && cur.Pages == 0 {
			_, end, _ := cur.windowBounds() // validated by scopedResume
			return model.Batch{Key: l.Key(), Watermark: model.Watermark{Time: end}}, nil
		}
	}
	if err := l.startExport(ctx, cur.JobID); err != nil {
		// A /start error may be a LOST ACK rather than a no-op: Portkey can queue the job server-side while
		// the response fails (timeout / transient 5xx). Blindly re-issuing /start then hits 400 AB01 forever
		// — /start is invalid on a non-draft job — and the window never advances (the eks-test logs_export wedge).
		// Recover idempotently: poll the job. If it has already LEFT draft, the start took effect, so advance
		// to polling (stepPolling adjudicates success/failure/in_progress from there). If it is still draft
		// (the start genuinely did not land) or the poll itself errors, surface the original start error and
		// retry next tick — never a false advance off an un-started draft.
		status, perr := l.pollExport(ctx, cur.JobID)
		if isLostJob(perr) {
			return l.restartLostJob(since, cur), nil
		}
		if perr != nil || status == statusDraft {
			return model.Batch{}, err
		}
	}
	cur.Phase = phasePolling
	cur.PollDeadline = l.now().Add(l.jobPollTimeout).UTC().Format(time.RFC3339Nano)
	return model.Batch{Key: l.Key(), Watermark: l.advanceCursor(since.Time, cur)}, nil
}

// stepPolling polls the in-flight job. success ⇒ download; draft ⇒ re-issue start; queued/in_progress ⇒
// empty no-advance (still running) UNLESS the abandon deadline has passed (cancel + restart the window);
// failed/stopped/anything-else ⇒ restart the window from idle (loud — at-least-once, may re-emit pages).
func (l *logsExportLoop) stepPolling(ctx context.Context, since model.Watermark, cur exportCursor, now time.Time) (model.Batch, error) {
	status, err := l.pollExport(ctx, cur.JobID)
	if err != nil {
		if isLostJob(err) {
			return l.restartLostJob(since, cur), nil
		}
		// A scoped cancellation needs fresh proof too. Preserve the candidate
		// on an unverifiable poll, even after timeout, until it can be checked.
		if l.workspaceFromScope {
			return model.Batch{}, err
		}
		// A legacy poll that keeps failing must still be bounded by job_poll_timeout, or a persistent 5xx would
		// retry for ever with no export_stuck count. Before the deadline the error is returned as before.
		if deadline, ok := parseCursorTime(cur.PollDeadline); ok && now.After(deadline) {
			return l.abandonStuckJob(ctx, since, cur), nil
		}
		return model.Batch{}, err
	}
	switch status {
	case statusSuccess:
		cur.Phase = phaseDownloading
		cur.PageOffsetDone = 0
		return model.Batch{Key: l.Key(), Watermark: l.advanceCursor(since.Time, cur)}, nil
	case statusDraft:
		cur.Phase = phaseCreated // start was lost — re-issue it next tick
		return model.Batch{Key: l.Key(), Watermark: l.advanceCursor(since.Time, cur)}, nil
	case statusQueued, statusInProgress:
		// PollDeadline is the WRITING leader's wall clock; a new leader compares it against its own clock,
		// so NTP skew can abandon a hair early/late — but the restart is loud + idempotent (re-create is
		// free), so the blast radius is wasted work, never loss. job_poll_timeout (30m) >> realistic skew.
		if deadline, ok := parseCursorTime(cur.PollDeadline); ok && now.After(deadline) {
			return l.abandonStuckJob(ctx, since, cur), nil
		}
		return model.Batch{Key: l.Key(), Watermark: since}, nil // still running — no advance, cursor unchanged
	default: // failed, stopped, or unexpected
		slog.Error("portkey logs_export: export job failed/stopped — restarting window",
			"job", cur.JobID, "status", status, "source", l.sourceInstance)
		l.jobFailed(source.IncompleteExportFailed)
		return model.Batch{Key: l.Key(), Watermark: l.resetIdle(since.Time)}, nil
	}
}

// stepDownloading mints a fresh signed URL, validates its host (SSRF gate), and streams ONE chunk of the
// current page (skipping page_offset_done already-consumed lines). It emits the chunk's Logs and:
//   - more of this page remains ⇒ stay `downloading`, advance page_offset_done, Time unchanged;
//   - page done, more pages remain ⇒ next page: clear JobID + go to `created` (the new page's job is
//     CREATED next tick, so a failed chunk-emit here never orphans a job), Time unchanged;
//   - last page done ⇒ advance Watermark.Time = winMax, clear the cursor (back to idle next tick).
func (l *logsExportLoop) stepDownloading(ctx context.Context, since model.Watermark, cur exportCursor) (model.Batch, error) {
	_, winMax, ok := cur.windowBounds()
	if !ok {
		return model.Batch{Key: l.Key(), Watermark: l.resetIdle(since.Time)}, nil
	}
	signedURL, err := l.getDownloadURL(ctx, cur.JobID)
	if err != nil {
		// Only the control-plane call decides "lost job". A 404 on the signed-URL object GET (a different
		// host, in downloadChunk below) stays a loud error.
		if isLostJob(err) {
			return l.restartLostJob(since, cur), nil
		}
		return model.Batch{}, err
	}
	if verr := l.validateSignedURLHost(signedURL); verr != nil {
		// Server-controlled host not allow-listed — refuse to fetch (SSRF gate, §7). Loud, no advance:
		// the host won't change without reconfig, so this is a deliberate loud stall (window_lag grows),
		// never a silent skip or a fetch from an unvalidated host.
		return model.Batch{}, fmt.Errorf("portkey logs_export: refusing download: %w", verr)
	}
	recs, lines, nextByte, eof, err := l.downloadChunk(ctx, signedURL, cur.PageOffsetDone, cur.PageByteOffset, l.chunkMaxRecords, winMax)
	if err != nil {
		return model.Batch{}, err
	}
	cur.PageOffsetDone += lines
	cur.PageByteOffset = nextByte // #61: advance the byte cursor so the next chunk resumes via Range from here
	if !eof {
		return model.Batch{Key: l.Key(), Logs: recs, Watermark: l.advanceCursor(since.Time, cur)}, nil
	}
	if cur.Page+1 < cur.Pages {
		cur.Page++
		cur.PageOffsetDone = 0
		cur.PageByteOffset = 0 // #61: a new page is a new object — reset the byte cursor
		cur.JobID = ""         // defer the next page's create to stepCreated (no orphan on a failed chunk-emit)
		cur.Phase = phaseCreated
		return model.Batch{Key: l.Key(), Logs: recs, Watermark: l.advanceCursor(since.Time, cur)}, nil
	}
	// Last page complete ⇒ the whole window is emitted: advance the frontier, clear the cursor.
	return model.Batch{Key: l.Key(), Logs: recs, Watermark: model.Watermark{Time: winMax}}, nil
}

// restartLostJob handles a job id the control plane no longer knows (404/410 on a lifecycle call: a
// corrected workspace_id, a key rotated to another workspace, a purged or expired export). Retrying the same
// call can never succeed, so restart the window from idle (at-least-once, may re-emit) and count it once.
func (l *logsExportLoop) restartLostJob(since model.Watermark, cur exportCursor) model.Batch {
	slog.Error("portkey logs_export: export job unknown to the control plane — restarting window",
		"job", cur.JobID, "phase", cur.Phase, "source", l.sourceInstance)
	l.jobFailed(source.IncompleteExportFailed)
	return model.Batch{Key: l.Key(), Watermark: l.resetIdle(since.Time)}
}

// abandonStuckJob cancels (best-effort) and restarts a job that outlived job_poll_timeout, counted as stuck.
func (l *logsExportLoop) abandonStuckJob(ctx context.Context, since model.Watermark, cur exportCursor) model.Batch {
	slog.Error("portkey logs_export: job exceeded job_poll_timeout — cancelling + restarting window",
		"job", cur.JobID, "source", l.sourceInstance)
	l.jobFailed(source.IncompleteExportStuck)
	_ = l.cancelExport(ctx, cur.JobID) // best-effort
	return model.Batch{Key: l.Key(), Watermark: l.resetIdle(since.Time)}
}

// advanceCursor builds a watermark that keeps Time fixed (the window isn't done) and carries the new
// cursor. The same-Time/cursor-change relaxation in checkpoint.CheckMonotonic makes it persist.
func (l *logsExportLoop) advanceCursor(t time.Time, c exportCursor) model.Watermark {
	if l.workspaceFromScope {
		c.Binding = l.Key().OutputFingerprint
	}
	return model.Watermark{Time: t, Cursor: c.encode()}
}

// resetIdle returns to the idle phase at the unchanged Time (re-pull the window from scratch). The
// cursor is the ENCODED idle phase (non-empty) so it PERSISTS even at the zero Time of the first window
// — abandoning a dead job so the next tick re-creates rather than re-polling the failed job forever.
func (l *logsExportLoop) resetIdle(t time.Time) model.Watermark {
	return model.Watermark{Time: t, Cursor: exportCursor{Phase: phaseIdle}.encode()}
}

// windowBounds parses the cursor's RFC3339Nano window edges; ok=false on a corrupt cursor (→ resetIdle).
func (c exportCursor) windowBounds() (winMin, winMax time.Time, ok bool) {
	winMin, ok1 := parseCursorTime(c.WinMin)
	winMax, ok2 := parseCursorTime(c.WinMax)
	return winMin, winMax, ok1 && ok2
}

func parseCursorTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

var (
	_ source.Loop           = (*logsExportLoop)(nil)
	_ source.SeriesDeclarer = (*logsExportLoop)(nil) // declares an EMPTY series set (logs-only) so ValidateOwnership can require every loop to declare (#63)
)
