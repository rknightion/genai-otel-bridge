// SPDX-License-Identifier: Apache-2.0

package langsmith

import (
	"context"
	"net/http"
	"time"
)

// runsStatsResp decodes ONLY run_count from POST /runs/stats. Every other aggregate (cost/token/latency
// stats, and especially feedback_stats' `values` maps which hold raw ids) is DELIBERATELY ABSENT so it
// never enters process memory — content-safety by construction (the usage loop emits counts only).
type runsStatsResp struct {
	RunCount *int `json:"run_count"`
}

// fetchSpanCount POSTs /runs/stats scoped to one project over [statsStart, statsEnd], returning the ALL-RUNS
// count = spans (the storage/"excessive spans" driver). NO `is_root` filter (that would count traces,
// which we already get free from /sessions). Returns (count, http status, transport error); the caller
// maps the taxonomy (429 → quota; other non-200 → counted skip). runs/stats 400s without a scope, so the
// session id is always sent. The request body NEVER names a content field.
func (l *usageLoop) fetchSpanCount(ctx context.Context, sessionID string, statsStart, statsEnd time.Time) (*int, int, error) {
	var out runsStatsResp
	status, _, err := l.api.do(ctx, apiRequest{
		method: http.MethodPost, path: "/runs/stats", maxBytes: maxResponseBytes,
		body: map[string]any{
			"session":    []string{sessionID},
			"start_time": statsStart.UTC().Format(time.RFC3339),
			"end_time":   statsEnd.UTC().Format(time.RFC3339),
		},
	}, &out)
	if err != nil {
		return nil, status, err
	}
	return out.RunCount, status, nil
}
