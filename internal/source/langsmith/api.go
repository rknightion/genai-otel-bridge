// SPDX-License-Identifier: Apache-2.0

package langsmith

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"

	"github.com/rknightion/genai-otel-bridge/internal/httpx"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

// api sends every LangSmith request. The loops share hc, and so one rate limiter.
type api struct {
	baseURL, authHdr, authVal string
	hc                        *httpx.Client
}

type apiRequest struct {
	method, path string
	query        url.Values
	body         any   // sent as JSON; nil sends none
	maxBytes     int64 // decode cap on the reply (DoS backstop)
}

// do sends r and decodes a 200 reply into out. For any other status it returns a short prefix of the reply
// instead, and the caller maps the status (statusError). An err with status 200 means the reply did not
// decode; an err with status 0 means there was no reply.
func (a api) do(ctx context.Context, r apiRequest, out any) (status int, snippet string, err error) {
	u, err := url.Parse(a.baseURL + r.path)
	if err != nil {
		return 0, "", err
	}
	if r.query != nil {
		u.RawQuery = r.query.Encode()
	}
	var body io.Reader
	if r.body != nil {
		b, err := json.Marshal(r.body)
		if err != nil {
			return 0, "", err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, u.String(), body)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set(a.authHdr, a.authVal)
	if r.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		snippet = httpx.ErrSnippet(resp)
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048)) // lets the connection be reused
		return resp.StatusCode, snippet, nil
	}
	return resp.StatusCode, "", json.NewDecoder(io.LimitReader(resp.Body, r.maxBytes)).Decode(out)
}

// statusError maps a non-200 status to the error that fails the Collect, so the watermark does not advance.
// A 429 is the quota sentinel, because the ~10 req/10s budget is shared by the whole tenant (F3/F34, #101).
// Anything else, a 404 included, is retryable and loud (window_lag grows), never an empty-data advance
// (CP-R3), and a 401/403 also fires its own signal.
func statusError(status int, msg string, reporter source.Reporter) error {
	if status == http.StatusTooManyRequests {
		return source.ErrQuotaExceeded
	}
	if source.IsAuthStatus(status) {
		reporter.AuthError()
	}
	return source.WrapAuth(status, errors.New(msg))
}

// project is one entry of GET /sessions. Each loop decodes into its own narrow struct: a field that is
// left out never enters memory, which is how content is kept out.
type project interface{ projectID() string }

type projectQuery struct {
	params                 url.Values // added to the shared page query
	filter                 string
	pageLimit, maxSessions int
	maxBytes               int64
	skipEmptyID            bool
	// fail words the error for a page that could not be read: err is set, or status is not 200.
	fail func(offset, status int, snippet string, err error) error
}

type projectListEnd uint8

const (
	projectListExhausted projectListEnd = iota
	projectListCapped
	projectListStalled
)

// listProjects pages GET /sessions and returns each project once. On success, the end of the list
// distinguishes exhaustion from bounded, incomplete coverage; the caller must count incomplete coverage.
func listProjects[P project](ctx context.Context, a api, q projectQuery) (projects []P, end projectListEnd, err error) {
	query := url.Values{}
	maps.Copy(query, q.params)
	seen := map[string]bool{}
	for offset := 0; ; offset += q.pageLimit {
		setSessionsPageQuery(query, q.pageLimit, offset, q.filter)
		var page []P
		status, snippet, err := a.do(ctx, apiRequest{
			method: http.MethodGet, path: "/sessions", query: query, maxBytes: q.maxBytes,
		}, &page)
		if err != nil || status != http.StatusOK {
			return nil, projectListExhausted, q.fail(offset, status, snippet, err)
		}
		added := 0
		for _, p := range page {
			id := p.projectID()
			if seen[id] || (id == "" && q.skipEmptyID) { // the list is live, so offset pages can overlap
				continue
			}
			seen[id] = true
			projects = append(projects, p)
			added++
			if len(projects) >= q.maxSessions {
				return projects, projectListCapped, nil
			}
		}
		if len(page) < q.pageLimit {
			return projects, projectListExhausted, nil
		}
		// A full page with no new IDs can still hide later projects. Stop rather than keep
		// paging indefinitely against a server that ignores offset.
		if added == 0 {
			return projects, projectListStalled, nil
		}
	}
}

// snapshotListFailure words a failed project list for the sessions and usage loops. Neither repeats the
// reply. prefix starts the message.
func snapshotListFailure(prefix string, reporter source.Reporter) func(int, int, string, error) error {
	return func(offset, status int, _ string, err error) error {
		if err == nil {
			return statusError(status, fmt.Sprintf("%s: sessions status %d", prefix, status), reporter)
		}
		if status == http.StatusOK {
			err = fmt.Errorf("decode: %w", err)
		}
		return fmt.Errorf("%s: fetch sessions (offset %d): %w", prefix, offset, err)
	}
}

// setSessionsPageQuery sets the query parameters that every GET /sessions request shares. The
// sort_by=start_time&sort_by_desc ordering is REQUIRED by the real Cloudflare-fronted instance: a bare
// offset/limit request 403s (live-probed, #54).
func setSessionsPageQuery(q url.Values, limit, offset int, filter string) {
	q.Set("sort_by", "start_time")
	q.Set("sort_by_desc", "true")
	q.Set("limit", strconv.Itoa(limit))
	q.Set("offset", strconv.Itoa(offset))
	if filter != "" {
		q.Set("filter", filter)
	}
}
