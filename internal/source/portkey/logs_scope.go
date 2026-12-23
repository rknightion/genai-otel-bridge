// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

// BindsLogScope reports whether the export workspace came from this target. A
// manually supplied workspace_id cannot establish a tenant binding, even if equal.
func (l *logsExportLoop) BindsLogScope(scope config.ScopeConfig) bool {
	return l.workspaceFromScope && scope == l.scope && scope.Name != "" && scope.ID != "" && l.workspaceID == scope.ID
}

// scopedResume checks that the candidate belongs to this loop before the first
// network call. A matching fingerprint is only a routing check. Portkey must
// independently attest to the job and its workspace at each step.
func (l *logsExportLoop) scopedResume(cur exportCursor, now time.Time) (expired bool, err error) {
	if !l.BindsLogScope(l.scope) {
		return false, fmt.Errorf("portkey logs_export: a scoped loop cannot use settings.workspace_id")
	}
	if cur.Phase == phaseIdle {
		return false, nil
	}
	if cur.Binding != l.Key().OutputFingerprint {
		return false, fmt.Errorf("portkey logs_export: cursor belongs to a different export scope or schema")
	}
	start, end, ok := source.ParseLogWindowBounds(cur.WinMin, cur.WinMax)
	if !ok || !end.After(start) {
		return false, fmt.Errorf("portkey logs_export: invalid scoped export window")
	}
	// A parked window has no job to resume, so its age alone must not clear it and make another draft (#818).
	// Once a setting clears it, stepIdle plans a window inside the lookback.
	if cur.Phase != phaseBlocked && start.Before(now.Add(-scopeMaxLookback)) {
		return true, nil
	}
	pageRollover := cur.Phase == phaseCreated && cur.Page > 0
	if cur.JobID == "" && cur.Phase != phaseBlocked && !pageRollover {
		return false, fmt.Errorf("portkey logs_export: scoped export cursor missing job id")
	}
	return false, nil
}

// Leave time for start, polling and a download when bootstrapping at the
// six-day boundary. Otherwise every tick could age out the preceding draft.
// Keep a settled interval even with an unusually long cadence or timeout.
func (l *logsExportLoop) backfillFloor(now time.Time) time.Time {
	floor := now.Add(-l.maxBackfill)
	if !l.workspaceFromScope {
		return floor
	}
	reserve := min(l.jobPollTimeout, scopeMaxLookback) + 3*min(l.cadence, scopeMaxLookback)
	reserve = min(reserve, (scopeMaxLookback-l.settle)/2)
	if earliest := now.Add(-scopeMaxLookback + reserve); floor.Before(earliest) {
		return earliest
	}
	return floor
}

// identityField distinguishes absence from an explicit null, empty or repeated
// field. A last-value-wins decode could conceal a conflicting workspace.
type identityField string

func (f *identityField) UnmarshalJSON(b []byte) error {
	var value string
	if *f != "" || json.Unmarshal(b, &value) != nil || value == "" {
		return fmt.Errorf("portkey logs_export: invalid or repeated identity field")
	}
	*f = identityField(value)
	return nil
}

// Only filters.workspace_slug can be a list. Unwrap exactly one value and
// keep the same non-empty string and duplicate checks as other identities.
type filterSlug struct{ identityField }

func (s *filterSlug) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		var values []json.RawMessage
		if json.Unmarshal(b, &values) != nil || len(values) != 1 {
			return fmt.Errorf("portkey logs_export: expected a single workspace slug in filter")
		}
		b = values[0]
	}
	return s.identityField.UnmarshalJSON(b)
}

type exportWorkspace struct {
	ID   identityField `json:"workspace_id"`
	Slug identityField `json:"workspace_slug"`
}

func (w exportWorkspace) matches(scope config.ScopeConfig) bool {
	return (w.ID == "" || string(w.ID) == scope.ID) && (w.Slug == "" || string(w.Slug) == scope.Name)
}

// pollScopedExport requires positive proof on the authenticated job detail.
// Never include the returned identifiers in errors, as they may be foreign.
func (l *logsExportLoop) pollScopedExport(ctx context.Context, path, jobID string) (string, error) {
	var detail struct {
		exportWorkspace
		JobID   identityField `json:"id"`
		Status  string        `json:"status"`
		Filters struct {
			ID   identityField `json:"workspace_id"`
			Slug filterSlug    `json:"workspace_slug"`
		} `json:"filters"`
	}
	if err := l.lifecycle(ctx, http.MethodGet, path, nil, &detail); err != nil {
		return "", err
	}
	filters := exportWorkspace{ID: detail.Filters.ID, Slug: detail.Filters.Slug.identityField}
	if jobID == "" || string(detail.JobID) != jobID || detail.ID == "" || !detail.matches(l.scope) || !filters.matches(l.scope) {
		return "", fmt.Errorf("portkey logs_export: missing or conflicting job or workspace identity")
	}
	return detail.Status, nil
}

// Rows need no workspace marker in a verified object. Any supplied marker
// must agree, including every occurrence of a duplicate key. Request metadata
// is never used to establish workspace ownership.
func (l *logsExportLoop) checkRowScope(line []byte, raw map[string]json.RawMessage) error {
	if raw["workspace_id"] == nil && raw["workspace_slug"] == nil {
		return nil
	}
	var workspace exportWorkspace
	if json.Unmarshal(line, &workspace) != nil || !workspace.matches(l.scope) {
		return fmt.Errorf("portkey logs_export: conflicting row workspace identity")
	}
	return nil
}
