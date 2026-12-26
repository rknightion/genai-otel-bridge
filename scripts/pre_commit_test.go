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

func TestPreCommitScansStagedPaths(t *testing.T) {
	for _, name := range []string{"staged file.txt", "-staged\nfile.txt"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			root := t.TempDir()
			command := func(program string, args ...string) *exec.Cmd {
				cmd := exec.CommandContext(ctx, program, args...)
				cmd.Dir = root
				cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "GIT_CONFIG_NOSYSTEM=1"}
				return cmd
			}
			mustRun := func(program string, args ...string) {
				t.Helper()
				if out, err := command(program, args...).CombinedOutput(); err != nil {
					t.Fatalf("%s %v: %v\n%s", program, args, err, out)
				}
			}
			mustRun("git", "init", "-q")
			for _, rel := range []string{"git-hooks/pre-commit", "forbidden-words.sh", "lib/private-paths.sh", "lib/forbidden-words-pattern.sh"} {
				data, err := os.ReadFile(rel)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(root, "scripts", rel)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			hook := "scripts/git-hooks/pre-commit"
			mustRun("bash", hook) // Empty staging area.
			stage := func(text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
				mustRun("git", "add", "--", name)
			}
			stage("clean fixture\n")
			mustRun("bash", hook)
			stage("ghp_" + strings.Repeat("0", 36) + "\n")
			out, err := command("bash", hook).CombinedOutput()
			if err == nil {
				t.Fatalf("pre-commit accepted a staged credential shape in %q", name)
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "--- "+name) {
				t.Fatalf("pre-commit did not report the staged file %q: %v\n%s", name, err, out)
			}
		})
	}
}
