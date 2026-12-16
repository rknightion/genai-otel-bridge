// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/rknightion/genai-otel-bridge/internal/source"
)

// ExplainLoop reports only operational settings from the assembled loop. The
// caller supplies where each setting came from, including explicit empty lists.
func ExplainLoop(loop source.Loop, origin func(string) string) string {
	var b strings.Builder
	switch l := loop.(type) {
	case *analyticsLoop:
		dimensions := map[string]bool{}
		if slices.Contains(l.graphs, "latency") {
			dimensions["quantile"] = true
		}
		if slices.Contains(l.graphs, "tokens") {
			dimensions["token_type"] = true
		}
		fmt.Fprintf(&b, "    graphs=%q\n", l.graphs)
		explainMetrics(&b, l.workspaceSlug, l.expectedWorkspace, l.passes, dimensions)
	case *groupsLoop:
		dimensions := map[string]bool{}
		for _, endpoint := range l.endpoints() {
			dimensions[endpoint.valueLabelKey] = true
			for label := range endpoint.baseLabels {
				dimensions[label] = true
			}
		}
		explainMetrics(&b, l.workspaceSlug, l.expectedWorkspace, l.passes, dimensions)
		fmt.Fprintf(&b, "    metadata_keys=%q (%s) max_groups=%d (%s)\n",
			l.metadataKeys, origin("metadata_keys"), l.maxGroups, origin("max_groups"))
	case *logsExportLoop:
		if !l.workspaceFromScope {
			fmt.Fprintf(&b, "    workspace_id=%q (%s)\n", l.workspaceID, origin("workspace_id"))
		}
		l.policy.explainMetadata(&b, origin)
	}
	return b.String()
}

func explainMetrics(b *strings.Builder, workspace, expected string, passes []resolvedUseCase, dimensions map[string]bool) {
	if workspace == "" {
		if expected == "" {
			b.WriteString("    workspace=credential-derived\n")
		} else {
			fmt.Fprintf(b, "    expected_workspace=%q (source)\n", expected)
		}
	}
	if passes[0].slug != "" {
		dimensions[useCaseLabelKey] = true
	}
	fmt.Fprintf(b, "    dimensions=%q api_key_filter=%t\n", slices.Sorted(maps.Keys(dimensions)), passes[0].apiKeyIDsCSV != "")
}

func (p fieldPolicy) explainMetadata(b *strings.Builder, origin func(string) string) {
	m := p.metadata
	if m.mode == "" {
		fmt.Fprintf(b, "    metadata.mode=off (%s) no metadata recorded or indexed\n", origin("metadata_mode"))
		return
	}
	selection := "eligible scalar fields"
	if m.mode == "named" {
		selection = "only selected scalar fields"
	}
	fmt.Fprintf(b, "    metadata.mode=%s (%s) search %s under %s* or their record names\n",
		m.mode, origin("metadata_mode"), selection, metadataPrefix)
	var records []string
	for k := range p.metadataRecord {
		// The trace field is always lifted into the record tier. Report it
		// with its own origin, which may differ from the record list's.
		if k != p.metadataTraceID && !m.excluded[metadataName(k)] {
			records = append(records, k)
		}
	}
	slices.Sort(records)
	fmt.Fprintf(b, "    metadata.exclude=%q (%s)\n", slices.Sorted(maps.Keys(m.excluded)), origin("metadata_exclude_fields"))
	fmt.Fprintf(b, "    metadata.record=%q (%s)\n", records, origin("metadata_record_fields"))
	if p.metadataTraceID != "" {
		fmt.Fprintf(b, "    metadata.trace_id_field=%q (%s) also recorded\n", p.metadataTraceID, origin("metadata_trace_id_field"))
	}
	fmt.Fprintf(b, "    metadata.index=%q (%s)\n", slices.Sorted(maps.Keys(m.indexed)), origin("metadata_indexed_fields"))
	fmt.Fprintf(b, "    metadata.limits max_fields=%d (%s) max_value_size=%dB (%s) max_total_size=%dB (%s)\n",
		m.limits.fields, origin("metadata_max_fields"), m.limits.valueBytes, origin("metadata_max_value_bytes"),
		m.limits.totalBytes, origin("metadata_max_total_bytes"))
}
