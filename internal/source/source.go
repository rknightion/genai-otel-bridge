// SPDX-License-Identifier: Apache-2.0

// Package source defines the Source/Loop seam (ARCHITECTURE.md §5), the type registry, and
// the governance guard. Vendor packages (portkey, …) register themselves here.
package source

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/httpx"
	"github.com/rknightion/genai-otel-bridge/internal/model"
)

// Sentinel Collect outcomes a source can signal without importing schedule (the scheduler maps
// them to self-metrics). ErrQuotaExceeded ⇒ discard batch, no advance, back off (F3/F34);
// ErrGranularityUnexpected ⇒ the server returned a wrong bucket step, alert + no advance (F27).
var (
	ErrQuotaExceeded         = errors.New("source: quota exceeded")
	ErrGranularityUnexpected = errors.New("source: unexpected bucket granularity")
	// ErrAuth marks a 401/403 credential failure. A source wraps it (errors.Is) into the retryable Collect
	// error so the scheduler stretches the wait like a quota failure instead of retrying a bad key at full
	// cadence [#537]. Unlike ErrQuotaExceeded it is still a counted Collect error, not a discarded tick.
	ErrAuth = errors.New("source: authentication failed")
)

// WrapAuth returns err joined with ErrAuth when code is a 401/403 (see IsAuthStatus), else err unchanged.
// It keeps err's own text and chain, so existing error assertions still match.
func WrapAuth(code int, err error) error {
	if IsAuthStatus(code) {
		return fmt.Errorf("%w: %w", err, ErrAuth)
	}
	return err
}

// Source is one vendor integration. FROZEN.
type Source interface {
	ID() string
	Loops() []Loop
}

// Loop is one independent pull→derive cycle. FROZEN — do not add methods.
type Loop interface {
	Key() model.CheckpointKey
	Cadence() time.Duration
	Collect(ctx context.Context, since model.Watermark) (model.Batch, error)
}

// SeriesDeclarer is an OPTIONAL capability (not part of the frozen Loop): a loop that can
// declare the series names it will emit, enabling startup ownership validation (F22/F42).
type SeriesDeclarer interface {
	SeriesNames() []string
}

// IndexedKeyDeclarer is an OPTIONAL capability (not part of the frozen Loop): a LOGS loop that promotes
// record fields to LogRecord.IndexedAttributes (OTLP resource attrs → Loki stream labels via GS1)
// declares the FULL set it may emit (its base content-free allow-list ∪ settings.extra_indexed_fields).
// The composition root sums these with genai-otel-bridge's product identity resource attrs and rejects a config
// that would exceed the Loki max_label_names_per_series budget (governance.max_stream_label_keys) — a
// stream over that limit is REJECTED (silently dropped) by Loki. Mirrors SeriesDeclarer.
type IndexedKeyDeclarer interface {
	IndexedKeys() []string
}

// ScopedLogLoop binds the export job to the configured scope independently of
// the source's analytics check. A tenant pipeline refuses other log loops.
type ScopedLogLoop interface {
	BindsLogScope(scope config.ScopeConfig) bool
}

// MetadataDeclarer reserves a namespace for derived record and resource keys.
// Only explicitly declared indexed keys in this namespace may label streams.
type MetadataDeclarer interface {
	IndexedKeyDeclarer
	MetadataPrefix() string
}

// MetadataStats describes one selection pass. Omission reasons are fixed by the
// source. Keys and values from the input must never be used as reasons.
type MetadataStats struct {
	SelectedBytes int
	Omitted       map[string]int
}

// Omit counts one field, allocating only for chunks with omissions.
func (s *MetadataStats) Omit(reason string) {
	if s == nil {
		return
	}
	if s.Omitted == nil {
		s.Omitted = make(map[string]int)
	}
	s.Omitted[reason]++
}

// MetricsLoopNamer is an OPTIONAL capability (not part of the frozen Loop): a loop whose instances share
// one Key().Loop (a fan-out, such as one logs_export instance per api_key_use_case) returns a distinct,
// configuration-derived name for the self-metrics `loop` label, so each instance keeps its own series.
// The value must come from configuration, never from upstream data, to keep the label bounded. A loop
// without it is labelled with Key().Loop. [#387]
type MetricsLoopNamer interface {
	MetricsLoopName() string
}

// Deps carries composition-root dependencies that are NOT config data — cross-cutting hooks a source
// needs but can't get from YAML. The zero value is a no-op (nil hooks), so tests can pass Deps{}.
type Deps struct {
	// FormatConfigWarning names fields in static construction warnings in the
	// input schema. Do not pass user values. Nil keeps the original wording.
	FormatConfigWarning func(string) string
	// OnMetadata counts work done before delivery. Replayed chunks count again.
	OnMetadata func(loop, source string, stats MetadataStats)
	// UpstreamObserver, if set, is wired into the source's httpx client to record the self-obs
	// upstream-request histogram. nil ⇒ no instrumentation.
	UpstreamObserver httpx.Observer
	// OnBucketRevised, if set, is called by a source when it observes an ALREADY-EMITTED (settled)
	// bucket change value on a later poll — i.e. a late arrival landed after bucket_settle. `age` is how
	// late the revision is (now − bucketEnd; always ≥ settle). The source does NOT re-emit (that would
	// break gap-free / byte-identical emit); it only signals. The composition root wires this to
	// revision counter with {loop,source} and to the age histogram with {loop}. nil means no signal.
	OnBucketRevised func(loop, source string, age time.Duration)
	// OnCapability, if set, records the closed capability state for a source graph. The composition root
	// wires this to the source_capability_total self-metric with {loop,source,graph,state}; nil means no signal.
	OnCapability func(loop, source, graph string, state CapabilityState)
	// OnDataIncomplete, if set, records the closed reason for an incomplete source result. The composition
	// root wires this to the source_data_incomplete_total self-metric with {loop,source,reason}; nil means no signal.
	OnDataIncomplete func(loop, source string, reason IncompleteReason)
	// OnAuthError, if set, is called when a loop's upstream API responds 401/403 — a credential
	// problem (wrong/expired key, missing scope/permission), distinct from "the endpoint is slow". A
	// 401/403 already surfaces as a retryable Collect error (window_lag rises — loud, never silent), but
	// that is indistinguishable in metrics from a generic 4xx/timeout. The composition root wires this to
	// metrics.AuthError{loop,source} so a credential failure is its OWN alertable signal (followup §9).
	// `source` is the source instance id (credentials are per-source). nil ⇒ no signal. Same hook pattern.
	OnAuthError func(loop, source string)
}

// IsAuthStatus reports whether an HTTP status code is a credential/authorization failure (401/403) —
// the codes a source maps to Deps.OnAuthError. Shared so vendor packages don't re-spell the magic codes.
func IsAuthStatus(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden
}

// Constructor builds a Source from config plus composition-root deps.
type Constructor func(config.SourceConfig, Deps) (Source, error)

// Registry maps source type strings to their constructors.
type Registry struct{ m map[string]Constructor }

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{m: map[string]Constructor{}} }

// Register associates typ with its Constructor. A duplicate type registration PANICS: registration runs
// exactly once at composition time (app.go), so a copy-paste that reuses an existing type string (the
// documented "Adding a new source" workflow is copy-the-pattern) would otherwise SILENTLY shadow the
// original vendor — every configured source of that type would build the wrong vendor's loops, discovered
// only when the emitted data is wrong. Fail loud + free at startup (#133).
func (r *Registry) Register(typ string, c Constructor) {
	if _, dup := r.m[typ]; dup {
		panic(fmt.Sprintf("source: duplicate registration of type %q (a source type may be registered only once)", typ))
	}
	r.m[typ] = c
}

// Known returns a snapshot of registered types — passed to config.Validate to catch unknown types.
func (r *Registry) Known() map[string]struct{} {
	out := map[string]struct{}{}
	for k := range r.m {
		out[k] = struct{}{}
	}
	return out
}

// Build constructs a Source for the given config + deps, returning an error for unknown types (F22).
func (r *Registry) Build(cfg config.SourceConfig, deps Deps) (Source, error) {
	c, ok := r.m[cfg.Type]
	if !ok {
		return nil, fmt.Errorf("source: unknown type %q", cfg.Type)
	}
	return c(cfg, deps)
}

// ValidateOwnership fails if two loops declare the same normalized (post-gateway) series name
// (F42) — config validation alone can't catch a data-dependent duplicate-timestamp clash (M7).
//
// [#63] Every loop MUST implement SeriesDeclarer — a metric loop that emits Samples but forgets
// SeriesNames() would otherwise be SILENTLY exempt from this ownership check, and a post-normalisation
// series collision with another loop would surface only at runtime as an endless stream of duplicate-
// timestamp rejects (one loop's data permanently lost as counted gaps), with nothing pointing at the
// ownership collision as the cause. A logs-only loop that emits no metric series declares an EMPTY slice
// (logsExportLoop/runsLoop do so) — so a non-declaring loop is a wiring bug, rejected loud at startup.
func ValidateOwnership(sources []Source) error {
	owner := map[string]string{}
	for _, s := range sources {
		for _, lp := range s.Loops() {
			sd, ok := lp.(SeriesDeclarer)
			if !ok {
				return fmt.Errorf("loop %q does not declare its series (source.SeriesDeclarer): a sample-emitting loop must declare SeriesNames() for the ownership check; a logs-only loop must declare an empty slice", lp.Key().String())
			}
			for _, n := range sd.SeriesNames() {
				norm := NormalizeSeriesName(n)
				key := lp.Key().String()
				if prev, dup := owner[norm]; dup && prev != key {
					return fmt.Errorf("series %q owned by both %q and %q", norm, prev, key)
				}
				owner[norm] = key
			}
		}
	}
	return nil
}

// NormalizeSeriesName mirrors the gateway's metric-name transform (dots→_, lowercase) so
// ownership is checked on the FINAL series identity. [AR-H-F] NOTE: this does NOT yet model the
// gateway's unit-suffixing / `_total` appending (F42) — two names differing only by a suffix the
// gateway would add could still collide post-gateway. v1 names are pre-suffixed and distinct, so
// this is sufficient now; extend when unit-suffixed or counter names are added.
func NormalizeSeriesName(n string) string {
	return strings.ToLower(strings.ReplaceAll(n, ".", "_"))
}
