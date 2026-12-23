// SPDX-License-Identifier: Apache-2.0

package langsmith

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/httpx"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

// resolveSessions returns the project-UUID scope for runs/query. Static settings.session_ids wins; else
// it auto-discovers via GET /sessions (filter-bounded), cached in-memory with a TTL. Collect is
// single-flight so no lock is needed; the cache resets on failover (new process ⇒ re-discover). A filter
// matching NO projects errors loudly (never silently advance over an empty scope, which would 400).
func (l *runsLoop) resolveSessions(ctx context.Context, now time.Time, draining bool) ([]string, error) {
	if len(l.sessionIDs) > 0 {
		return l.sessionIDs, nil
	}
	// [adversarial-review H1] Freeze the resolved scope for a window's pages: while DRAINING reuse the
	// cache unconditionally (a mid-window TTL refresh would query later pages against a different project
	// set than page 1 — the opaque cursor is bound to page 1's scope — silently dropping/dup'ing runs).
	// Only an idle tick past the TTL re-discovers. On failover the cache is empty, so a resumed window
	// re-discovers (best-effort; the project set is ~stable, and at-least-once tolerates the rare delta).
	if len(l.cachedSessions) > 0 && (draining || now.Sub(l.cachedAt) < l.sessionRefresh) {
		return l.cachedSessions, nil
	}
	ids, err := l.listSessionIDs(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("langsmith runs: session_filter matched no projects (scope is empty)")
	}
	l.cachedSessions, l.cachedAt = ids, now
	return ids, nil
}

// discoveredProject decodes ONLY the id: project names and descriptions never enter memory.
type discoveredProject struct {
	ID string `json:"id"`
}

func (p discoveredProject) projectID() string { return p.ID }

// listSessionIDs collects the project UUIDs that session_filter matches, up to maxSessions.
// Incomplete discovery is counted. A project with no ID is skipped, because it cannot scope runs/query.
func (l *runsLoop) listSessionIDs(ctx context.Context) ([]string, error) {
	projects, end, err := listProjects[discoveredProject](ctx, l.api(), projectQuery{
		filter: l.sessionFilter, pageLimit: 100, maxSessions: l.maxSessions,
		maxBytes: l.respCap(), skipEmptyID: true,
		fail: func(_, status int, snippet string, err error) error {
			switch {
			case err == nil:
				return statusError(status, fmt.Sprintf("langsmith runs: discover sessions status %d%s", status, httpx.ErrBodySuffix(snippet)), l.reporter)
			case status == http.StatusOK:
				return fmt.Errorf("langsmith runs: decode sessions: %w", err)
			default:
				return err
			}
		},
	})
	if err != nil {
		return nil, err
	}
	if end == projectListCapped {
		slog.Warn("langsmith runs: session discovery truncated at max_sessions cap",
			"max_sessions", l.maxSessions, "source", l.sourceInstance)
	}
	if end != projectListExhausted {
		l.reporter.DataIncomplete(source.IncompleteSessionsTruncated) // [adversarial-review M1] counted + alertable, not just logged
	}
	ids := make([]string, len(projects))
	for i, p := range projects {
		ids[i] = p.ID
	}
	return ids, nil
}
