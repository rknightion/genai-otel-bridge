// SPDX-License-Identifier: Apache-2.0

package langsmith

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// defaultRunsResponseBytes is the per-page decode cap (DoS backstop). [adversarial-review M3] kept
// modest (matches the sessions loop's 32MiB) for an o11y-critical-path service: the whole page is held
// in RAM before the strip drops content (select does NOT trim content on 0.13.5 — probed), so the cap
// bounds transient memory. `page_size` (and root_only/run_type/session scoping) is the operator lever
// for content-heavy projects; an oversize page surfaces as a LOUD decode error, never a silent truncation.
const defaultRunsResponseBytes = 32 << 20

type runsQueryResp struct {
	Runs    []map[string]json.RawMessage `json:"runs"`
	Cursors struct {
		Next string `json:"next"`
	} `json:"cursors"`
}

// queryRuns POSTs one page of /runs/query for the session-scoped [winMin,winMax] window. Returns the raw
// run records, the next cursor ("" when exhausted), the HTTP status (caller maps the taxonomy), and a
// transport error. The body NEVER names a content field (the select is content-free). `sessions` is the
// resolved project-UUID scope (static or discovered) — runs/query 400s without one.
func (l *runsLoop) queryRuns(ctx context.Context, sessions []string, winMin, winMax time.Time, cursor string) ([]map[string]json.RawMessage, string, int, string, error) {
	body := map[string]any{
		"session":    sessions,
		"select":     l.selectFields,
		"start_time": winMin.UTC().Format(time.RFC3339),
		"end_time":   winMax.UTC().Format(time.RFC3339),
		"order":      "asc",
		"limit":      l.pageSize,
	}
	if cursor != "" {
		body["cursor"] = cursor
	}
	if l.rootOnly { // volume bound: only root runs (one log per trace)
		body["is_root"] = true
	}
	if l.runType != "" { // optional single run_type filter
		body["run_type"] = l.runType
	}
	var out runsQueryResp
	status, snippet, err := l.api().do(ctx, apiRequest{
		method: http.MethodPost, path: "/runs/query", body: body, maxBytes: l.respCap(),
	}, &out)
	if err != nil {
		if status == http.StatusOK {
			err = fmt.Errorf("langsmith runs: decode page (lower page_size if oversize): %w", err)
		}
		return nil, "", status, "", err
	}
	return out.Runs, out.Cursors.Next, status, snippet, nil
}

func (l *runsLoop) api() api {
	return api{baseURL: l.baseURL, authHdr: l.authHdr, authVal: l.authVal, hc: l.hc}
}

// errBodySuffix appends ": <snippet>" when the captured upstream error body is non-empty, else "" —
// so a "status N" error reads "status 422: {detail...}" without a dangling ": " when the body was empty.
func errBodySuffix(snippet string) string {
	if snippet == "" {
		return ""
	}
	return ": " + snippet
}

// respCap is the per-response decode cap (settings.max_response_bytes, or the generous default).
func (l *runsLoop) respCap() int64 {
	if l.maxResponseBytes > 0 {
		return l.maxResponseBytes
	}
	return defaultRunsResponseBytes
}
