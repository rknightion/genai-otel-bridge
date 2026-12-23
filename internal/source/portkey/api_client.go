// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/time/rate"

	"github.com/rknightion/genai-otel-bridge/internal/config"
	"github.com/rknightion/genai-otel-bridge/internal/httpx"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

const maxResponseBytes = 1 << 20 // [AR-L-body] cap Portkey API JSON decoding

// apiClient shares one rate limiter across the loops and scope probes. It is
// only for Portkey API paths, never for signed object URLs.
type apiClient struct {
	hc      *httpx.Client
	baseURL string
	auth    config.AuthConfig
}

func newAPIClient(cfg config.SourceConfig, deps source.Deps) *apiClient {
	ua := cfg.HTTP.UserAgent
	if ua == "" {
		ua = "genai-otel-bridge/0.1"
	}
	return &apiClient{
		baseURL: cfg.BaseURL,
		auth:    cfg.Auth,
		hc: httpx.New(httpx.Config{
			UserAgent: ua, Timeout: 10 * time.Second,
			AllowHosts: cfg.HTTP.AllowHosts, AllowPrivate: cfg.HTTP.AllowPrivate,
			Limiter:  rate.NewLimiter(rate.Limit(cfg.RateLimit.RPS), cfg.RateLimit.Burst),
			Observer: deps.UpstreamObserver,
		}),
	}
}

// do sends an API request. When query is nil, a query already in path is kept
// as written. The caller owns the response body and status policy.
func (c *apiClient) do(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return nil, err
	}
	if query != nil {
		req.URL.RawQuery = query.Encode()
	}
	req.Header.Set(c.auth.Header, c.auth.Value)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.hc.Do(req)
}

// getAnalytics decodes only an HTTP 200, leaving each analytics endpoint's
// caller to interpret other statuses. Only decoding errors return a status
// alongside the error.
func getAnalytics[T any](ctx context.Context, api *apiClient, path string, query url.Values) (T, int, error) {
	var zero T
	resp, err := api.do(ctx, http.MethodGet, path, query, nil)
	if err != nil {
		return zero, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return zero, resp.StatusCode, nil
	}
	var out T
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&out); err != nil {
		return zero, resp.StatusCode, fmt.Errorf("decode: %w", err)
	}
	return out, resp.StatusCode, nil
}
