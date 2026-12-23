// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/rknightion/genai-otel-bridge/internal/source"
)

// [#830] A misspelt analytics setting removes a filter or the scope check, so it must be named.
func TestAnalyticsWarnsAboutUnknownSetting(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings map[string]string
		unknown  string
	}{
		{"misspelt", map[string]string{"api_key_id": "a"}, "api_key_id"},
		{"known", map[string]string{"api_key_ids": "a", "expected_workspace": "ws"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			cfg := baseAnalyticsCfg()
			lp := cfg.Loops["analytics"]
			lp.Settings = tc.settings
			cfg.Loops["analytics"] = lp
			if _, err := New(cfg, source.Deps{}); err != nil {
				t.Fatalf("the loop must still start: %v", err)
			}
			if tc.unknown == "" {
				if logs.Len() != 0 {
					t.Fatalf("known settings logged: %s", logs.String())
				}
				return
			}
			if got := logs.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "key="+tc.unknown) {
				t.Fatalf("want a warning naming %q, got %q", tc.unknown, got)
			}
		})
	}
}
