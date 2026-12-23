// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	v2 "github.com/rknightion/genai-otel-bridge/internal/config/v2"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

// analyticsDefaults keeps the commented example and the typed starter on
// the same schedule as the default Helm analytics source.
func analyticsDefaults() config.LoopConfig {
	return config.LoopConfig{
		Enabled:           true,
		Cadence:           config.Duration(time.Minute),
		Window:            config.Duration(50 * time.Minute),
		BucketSettle:      config.Duration(10 * time.Minute),
		BootstrapLookback: config.Duration(50 * time.Minute),
		MaxBackfill:       config.Duration(90 * time.Minute),
		MetricPrefix:      "portkey_api",
		Graphs:            []string{"requests", "cost", "tokens", "latency", "errors"},
	}
}

// ConfigV2 describes the Portkey collection blocks for the loader and editor
// schema. Only supply defaults missing from the legacy loader and constructors.
func ConfigV2() v2.Provider {
	a := analyticsDefaults()
	g := defaultGroupsSettings()
	l := defaultLogsSettings()
	enabled := v2.Field{Path: "enabled", Legacy: "enabled", Kind: "bool", Default: true, Apply: true,
		Description: "Run this collection. Omit the block or set enabled to false to stop it."}
	interval := v2.Field{Path: "interval", Legacy: "cadence", Kind: "duration", Default: source.HumanDuration(time.Duration(a.Cadence)), Apply: true,
		Description: "Time between polls, at least 10s."}
	prefix := v2.Field{Path: "metric_prefix", Legacy: "metric_prefix", Kind: "string", Default: a.MetricPrefix,
		Description: "Prefix for metric names. Changing it starts a new checkpoint."}
	workspace := v2.Field{Path: "expected_workspace", Legacy: "settings.expected_workspace", StandaloneOnly: true, Kind: "string",
		Description: "Require the API key to read exactly this workspace slug. Omit for tenant targets."}
	keyIDs := v2.Field{Path: "api_key_ids", Legacy: "settings.api_key_ids", Kind: "list", Default: []string{},
		Description: "Limit traffic to these application key IDs. Leave empty for all keys. Incompatible with api_key_use_cases."}

	return v2.Provider{
		Name:       "portkey",
		BaseURL:    "https://api.portkey.ai/v1",
		AuthHeader: "x-portkey-api-key",
		Loops: map[string][]v2.Field{
			"analytics": {
				enabled, interval, prefix, workspace, keyIDs,
				{Path: "graphs", Legacy: "graphs", Kind: "list", Enum: slices.Sorted(maps.Keys(metricSuffix)),
					Default: a.Graphs, Apply: true,
					Description: "Workspace graphs to collect in one-minute buckets."},
				{Path: "window", Legacy: "window", Kind: "duration", Default: source.HumanDuration(time.Duration(a.Window)), Apply: true,
					Description: "Time covered by each graph query, up to 55m to keep one-minute buckets."},
				{Path: "settle_delay", Legacy: "bucket_settle", Kind: "duration", Default: source.HumanDuration(time.Duration(a.BucketSettle)),
					Description: "Wait this long after each bucket closes before emitting it."},
				{Path: "bootstrap_lookback", Legacy: "bootstrap_lookback", Kind: "duration", Default: source.HumanDuration(time.Duration(a.BootstrapLookback)), Apply: true,
					Description: "How far back to start without a checkpoint. Must fit within max_backfill."},
				{Path: "max_backfill", Legacy: "max_backfill", Kind: "duration", Default: source.HumanDuration(time.Duration(a.MaxBackfill)), Apply: true,
					Description: "Oldest data to replay after an interruption. Match the destination's ingestion window."},
			},
			"groups": {
				enabled, interval, prefix, workspace, keyIDs,
				{Path: "window_span", Legacy: "settings.window_span", Kind: "duration", Default: source.HumanDuration(g.windowSpan),
					Description: "How far back each snapshot starts."},
				{Path: "settle_delay", Legacy: "settings.settle", Kind: "duration", Default: source.HumanDuration(g.settle),
					Description: "Exclude recent activity from the snapshot. Must be shorter than window_span."},
				{Path: "page_size", Legacy: "settings.page_size", Kind: "int", Min: 1, Max: maxGroupsPageSize, Default: g.pageSize,
					Description: "Dimension rows to fetch per page."},
				{Path: "max_groups", Legacy: "settings.max_groups", Kind: "int", Min: 1, Default: g.maxGroups,
					Description: "Maximum rows to read per dimension in one poll."},
				{Path: "metadata_keys", Legacy: "settings.metadata_keys", Kind: "list", Default: []string{},
					Description: "Group metrics by these exact low-cardinality metadata keys, independently of log selection."},
				{Path: "emit_cost", Legacy: "settings.emit_cost", Kind: "bool", Default: g.emitCost,
					Description: "Emit cost in USD by model and selected metadata keys."},
				{Path: "emit_prompts", Legacy: "settings.emit_prompts", Kind: "bool", Default: g.emitPrompts,
					Description: "Count requests by prompt slug. Prompt content stays excluded."},
			},
			"logs_export": {
				enabled, interval,
				{Path: "workspace_id", Legacy: "settings.workspace_id", StandaloneOnly: true, Kind: "string",
					Description: "Required workspace ID for a standalone export. Tenant exports use the target's workspace ID instead."},
				{Path: "download.allowed_hosts", Legacy: "settings.signed_url_allow_hosts", Kind: "list",
					Description: "Required list of exact hostnames allowed for signed export downloads."},
				{Path: "download.timeout", Legacy: "settings.download_timeout", Kind: "duration", Default: source.HumanDuration(l.downloadTimeout),
					Description: "Timeout for downloading an export page."},
				{Path: "window", Legacy: "settings.window", Kind: "duration", Default: source.HumanDuration(l.window),
					Description: "Time covered by one export."},
				{Path: "settle_delay", Legacy: "settings.settle", Kind: "duration", Default: source.HumanDuration(l.settle),
					Description: "Exclude recent activity from exports. Must be shorter than window and max_backfill."},
				{Path: "max_backfill", Legacy: "settings.max_backfill", Kind: "duration", Default: source.HumanDuration(l.maxBackfill),
					Description: "Skip older logs when catching up. Keep within the destination's ingestion window."},
				{Path: "page_size", Legacy: "settings.page_size", Kind: "int", Min: 1, Max: portkeyPageSizeMax, Default: l.pageSize,
					Description: "Records to request per export page."},
				{Path: "max_pages_per_window", Legacy: "settings.max_pages_per_window", Kind: "int", Min: 1, Default: l.maxPagesPerWindow,
					Description: "Stop without advancing the checkpoint if an export needs more pages."},
				{Path: "chunk_max_records", Legacy: "settings.chunk_max_records", Kind: "int", Min: 1, Default: l.chunkMaxRecords,
					Description: "Maximum records to emit in each chunk."},
				{Path: "job_poll_timeout", Legacy: "settings.job_poll_timeout", Kind: "duration", Default: source.HumanDuration(l.jobPollTimeout),
					Description: "How long to wait before cancelling and restarting a stalled export."},
				{Path: "requested_data", Legacy: "settings.requested_data", Kind: "list", Default: l.requestedData,
					Description: "Operational fields to request. The bridge adds the metadata column separately for all and named modes."},
				{Path: "extra_record_fields", Legacy: "settings.extra_record_fields", Kind: "list", Default: l.extraRecordFields,
					Description: "Additional top-level fields to request and keep as record attributes."},
				{Path: "extra_indexed_fields", Legacy: "settings.extra_indexed_fields", Kind: "list", Default: []string{},
					Description: "Additional low-cardinality top-level fields to promote. Configure stream labels in Loki separately."},
				{Path: "trace_id_field", Legacy: "settings.trace_id_field", Kind: "string",
					Description: "Take the trace UUID from one top-level field. Incompatible with metadata.trace_id_field."},
				{Path: "metadata.mode", Legacy: "settings.metadata_mode", Kind: "string", Enum: []string{"all", "named", "off"}, Default: l.metadataMode,
					Description: "Request the metadata column and keep eligible scalars (all) or explicit selections (named). Use off to omit the column and ignore unsolicited metadata."},
				{Path: "metadata.record", Legacy: "settings.metadata_record_fields", Kind: "list", Default: []string{},
					Description: "Keep these exact metadata keys as record attributes under their original names."},
				{Path: "metadata.exclude", Legacy: "settings.metadata_exclude_fields", Kind: "list", Default: []string{},
					Description: "Exclude these keys and their normalised aliases from records, indexes and trace correlation."},
				{Path: "metadata.index", Legacy: "settings.metadata_indexed_fields", Kind: "list", Default: []string{},
					Description: "Copy low-cardinality keys to portkey_meta_ resource attributes. Configure stream labels in Loki separately."},
				{Path: "metadata.trace_id_field", Legacy: "settings.metadata_trace_id_field", Kind: "string",
					Description: "Take the trace UUID from one metadata key. Incompatible with the top-level trace_id_field."},
				{Path: "metadata.limits.max_fields", Legacy: "settings.metadata_max_fields", Kind: "int", Min: 1, Max: 96, Default: l.metadataLimits.fields,
					Description: "Maximum metadata keys per record. Explicit selections take priority."},
				{Path: "metadata.limits.max_value_size", Legacy: "settings.metadata_max_value_bytes", Kind: "bytes", Min: 1, Max: 2048,
					Default: fmt.Sprintf("%dB", l.metadataLimits.valueBytes), Description: "Omit metadata values larger than this UTF-8 size."},
				{Path: "metadata.limits.max_total_size", Legacy: "settings.metadata_max_total_bytes", Kind: "bytes", Min: 1, Max: 48 * 1024,
					Default: fmt.Sprintf("%dB", l.metadataLimits.totalBytes), Description: "Maximum total size of added names and values per record, including indexed copies."},
			},
		},
	}
}

// StarterV2 returns a complete standalone example with analytics and an
// explicit opt-in to log export. Replace the example IDs and hosts before use.
func StarterV2() []byte {
	return []byte(`version: 2
identity: {service_namespace: bridge, deployment_environment: test}
ha: {coordinator: lease, checkpoint: configmap}
emit:
  telemetry:
    otlp: {endpoint: "https://otlp.example.com/otlp", instance_id: "100001", token: "${OTLP_TOKEN}"}
sources:
  gateway:
    type: portkey
    credentials: ${PORTKEY_API_KEY}
    analytics: {enabled: true, interval: 1m, expected_workspace: example-workspace}
    # Omit this block for metrics only. Export requires permission on the workspace.
    logs_export:
      enabled: true
      workspace_id: example-id
      download: {allowed_hosts: [storage.example.com]}
      metadata:
        mode: all
        exclude: [email]
        index: [team] # Configure the matching stream label in Loki.
        limits: {max_fields: 64, max_value_size: 512B, max_total_size: 16KiB}
`)
}
