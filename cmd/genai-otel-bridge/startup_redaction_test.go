// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Start-up errors use the same redaction as -validate-config: a credential that is also put in the
// wrong field must not be printed, whichever start-up step rejects it.
func TestStartupErrorsRedactCredentials(t *testing.T) {
	// Re-exec the test binary to exercise the real flags, output streams and os.Exit in main.
	if args := flag.Args(); len(args) > 0 && args[0] == "-config" {
		os.Args = append(os.Args[:1], args...)
		flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
		main()
		t.Fatal("startup returned without exiting")
	}

	const planted = "planted-credential-value"
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	base := strings.NewReplacer(
		"https://otlp.example/otlp", "https://127.0.0.1:1/otlp",
		"coordinator: lease", "coordinator: none",
		"checkpoint: configmap", "checkpoint: file",
		"sentinel-key-not-printed", "${PLANTED_CREDENTIAL}",
	).Replace(validateCfgLiteral)
	for _, tc := range []struct{ name, config, message string }{
		{"log handler", base + "log:\n  level: ${PLANTED_CREDENTIAL}\n", "unknown level"},
		{"validation", replaceConfigOnce(t, base, "coordinator: none", "coordinator: ${PLANTED_CREDENTIAL}"), "ha.coordinator must be"},
		{"assembly", replaceConfigOnce(t, base, "graphs: [requests, cost, tokens, latency, errors]", "graphs: [\"${PLANTED_CREDENTIAL}\"]"), "unknown graph"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			if err := os.WriteFile(path, []byte(tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, self, "-test.run=^TestStartupErrorsRedactCredentials$", "--",
				"-config", path, "-checkpoint-file", filepath.Join(dir, "checkpoints.yaml"))
			cmd.Dir = dir
			cmd.Env = append(cmd.Environ(), "PLANTED_CREDENTIAL="+planted, "GENAI_OTEL_BRIDGE_CONFIG=", "HOME="+dir, "NO_PROXY=*")
			out, err := cmd.CombinedOutput()
			got := string(out)
			if err == nil || !strings.Contains(got, tc.message) {
				t.Fatalf("want a start-up failure containing %q, got err %v, output %s", tc.message, err, got)
			}
			if strings.Contains(got, planted) || !strings.Contains(got, "[redacted]") {
				t.Errorf("start-up error is not redacted: %s", got)
			}
		})
	}
}
