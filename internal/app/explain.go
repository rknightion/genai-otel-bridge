// SPDX-License-Identifier: Apache-2.0

package app

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/source"
	"github.com/rknightion/genai-otel-bridge/internal/source/portkey"
	"github.com/rknightion/genai-otel-bridge/internal/tenancy"
)

// ExplainConfig describes the offline assembly of one tenant or, for an empty
// tenant, the whole installation. Never print the plan table, raw settings or
// validation errors here. All three may contain connection details.
func ExplainConfig(raw []byte, tenant string) ([]byte, error) {
	v, err := validateConfig(raw)
	if err != nil {
		return nil, errors.New("invalid configuration, run config validate for details")
	}
	if _, ok := v.cfg.Tenants[tenant]; tenant != "" && !ok {
		return nil, errors.New("unknown tenant")
	}
	// All use-case copies of a loop have the same collection policy. Read it
	// once, from the actual loop which passed the startup checks.
	loops := map[[2]string]source.Loop{}
	for _, spec := range v.app.Specs() {
		k := spec.Loop.Key()
		loops[[2]string{k.SourceInstance, k.Loop}] = spec.Loop
	}

	var b strings.Builder
	b.WriteString("Offline plan (credentials and workspace access unverified)\n")
	g := v.cfg.Governance
	fmt.Fprintf(&b, "limits max_series_per_metric=%d max_stream_label_keys=%d max_dpm=%d max_catchup_per_tick=%d max_concurrent_downloads=%d\n",
		g.PerMetricCardinalityBudget, g.MaxStreamLabelKeys, g.MaxDPM, g.MaxCatchupPerTick, g.MaxConcurrentDownloads)
	if v.cfg.HA.Checkpoint == "configmap" {
		fmt.Fprintf(&b, "ha checkpoint_batch_interval=%s\n", time.Duration(v.cfg.HA.CheckpointBatchInterval))
	}
	for _, sc := range v.cfg.Sources {
		if !sc.Enabled {
			fmt.Fprintf(&b, "source_instance=%q disabled\n", sc.SourceInstance)
		}
	}
	provider := portkey.ConfigV2()
	for _, row := range v.plan.Rows {
		if tenant != "" && tenant != row.Tenant {
			continue
		}
		sc := row.Source
		fmt.Fprintf(&b, "source_instance=%q type=%q", sc.SourceInstance, sc.Type)
		if row.Tenant != "" {
			fmt.Fprintf(&b, " tenant=%q target=%q destination=%q workspace=%q workspace_id=%q (target)",
				row.Tenant, row.Target, row.DestinationName, sc.Scope.Name, sc.Scope.ID)
		}
		b.WriteByte('\n')
		names := slices.Collect(maps.Keys(sc.Loops))
		if sc.Type == provider.Name {
			names = slices.AppendSeq(names, maps.Keys(provider.Loops))
		}
		slices.Sort(names)
		for _, name := range slices.Compact(names) {
			v.explainLoop(&b, row, name, loops[[2]string{sc.SourceInstance, name}])
		}
	}
	return []byte(redactConnectionValues(b.String(), v.cfg)), nil
}

func (v *validatedConfig) explainLoop(b *strings.Builder, row tenancy.Row, name string, loop source.Loop) {
	lc, present := row.Source.Loops[name]
	override := v.cfg.Tenants[row.Tenant].Overrides[row.Source.Type].Loops[name]
	base := "source"
	if row.Tenant != "" {
		base = "shared defaults"
	}
	activation := base
	if !present {
		activation = "omitted"
	} else if override.Enabled != nil {
		activation = "tenant override"
	}
	if !lc.Enabled {
		fmt.Fprintf(b, "  %s disabled (%s)\n", name, activation)
		return
	}
	fmt.Fprintf(b, "  %s enabled (%s) interval=%s\n", name, activation, time.Duration(lc.Cadence))
	// Presence matters. An explicitly empty tenant list clears a shared value.
	origin := func(key string) string {
		if _, ok := override.Settings[key]; ok {
			return "tenant override"
		}
		if _, ok := lc.Settings[key]; ok {
			return base
		}
		return "built-in default"
	}
	b.WriteString(portkey.ExplainLoop(loop, origin))
	if d, ok := loop.(source.IndexedKeyDeclarer); ok {
		indexed, identity := d.IndexedKeys(), len(pipelineIdentity(row))
		fmt.Fprintf(b, "    indexed_keys=%q (requires matching Loki configuration)\n", indexed)
		fmt.Fprintf(b, "    stream_labels=%d/%d (%d identity + %d indexed)\n",
			identity+len(indexed), v.cfg.Governance.MaxStreamLabelKeys, identity, len(indexed))
	}
}
