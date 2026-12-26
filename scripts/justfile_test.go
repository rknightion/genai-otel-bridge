// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func justCommand(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	just, err := exec.LookPath("just")
	if err != nil {
		t.Skip("just is required; use the repository's just test recipe")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, just, args...)
	cmd.Dir = ".."
	return cmd
}

func TestJustIsRequired(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.v", "-test.run=^TestChartToolsExcludeK3d$/^helm-package$")
	cmd.Env = append(cmd.Environ(), "PATH="+t.TempDir())
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "just is required") {
		t.Fatalf("missing just must fail the test: %v\n%s", err, out)
	}
}

func TestTerraformValidationMissingTools(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	tools := []string{"tofu", "tflint", "checkov"}
	for _, missing := range tools {
		t.Run(missing, func(t *testing.T) {
			bin := t.TempDir()
			if err := os.Symlink(bash, filepath.Join(bin, "bash")); err != nil {
				t.Fatal(err)
			}
			for _, tool := range tools {
				if tool != missing {
					if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
						t.Fatal(err)
					}
				}
			}

			local := justCommand(t, "tf-validate")
			local.Env = []string{"PATH=" + bin, "HOME=" + t.TempDir()}
			if out, err := local.CombinedOutput(); err != nil || !strings.Contains(string(out), "skipping") {
				t.Fatalf("local validation must skip missing %s and succeed: %v\n%s", missing, err, out)
			}

			ci := justCommand(t, "tf-validate")
			ci.Env = append(local.Env, "CI=true")
			out, err := ci.CombinedOutput()
			if err == nil {
				t.Fatalf("CI validation succeeded without %s: %s", missing, out)
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), missing) {
				t.Fatalf("CI validation must fail for missing %s: %v\n%s", missing, err, out)
			}
		})
	}
}

func TestChartToolsExcludeK3d(t *testing.T) {
	for _, tc := range []struct {
		recipe  string
		wantK3d bool
	}{
		{"helm-lint", false},
		{"helm-default-render", false},
		{"helm-package", false},
		{"k3d-up", true},
		{"k3d-down", true},
	} {
		t.Run(tc.recipe, func(t *testing.T) {
			out, err := justCommand(t, "--dry-run", tc.recipe).CombinedOutput()
			if err != nil {
				t.Fatalf("plan %s: %v\n%s", tc.recipe, err, out)
			}
			if installs := strings.Contains(string(out), "k3d-io/k3d/releases/"); installs != tc.wantK3d {
				t.Errorf("%s plans to download k3d: %t, want %t", tc.recipe, installs, tc.wantK3d)
			}
		})
	}
	t.Run("publish", func(t *testing.T) {
		// Inspect the recipe without confirming or running it.
		out, err := justCommand(t, "--show", "publish").CombinedOutput()
		if err != nil {
			t.Fatalf("inspect publish: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "\npublish: _tools-helm\n") {
			t.Error("publish does not use only the Helm prerequisites")
		}
	})
}
