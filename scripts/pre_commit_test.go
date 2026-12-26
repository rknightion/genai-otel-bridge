// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"bytes"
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
			mustRun := func(t *testing.T, program string, args ...string) {
				t.Helper()
				if out, err := command(program, args...).CombinedOutput(); err != nil {
					t.Fatalf("%s %v: %v\n%s", program, args, err, out)
				}
			}
			mustRun(t, "git", "init", "-q")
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
			mustRun(t, "bash", hook) // Empty staging area.
			path := filepath.Join(root, name)
			write := func(t *testing.T, text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			stage := func(t *testing.T, text string) {
				t.Helper()
				write(t, text)
				mustRun(t, "git", "add", "--", name)
			}
			const clean = "clean fixture\n"
			fixture := "ghp_" + strings.Repeat("0", 36)
			stage(t, clean)
			mustRun(t, "bash", hook)
			stage(t, fixture+"\n")
			out, err := command("bash", hook).CombinedOutput()
			if err == nil {
				t.Fatalf("pre-commit accepted a staged credential shape in %q", name)
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "--- "+name) {
				t.Fatalf("pre-commit did not report the staged file %q: %v", name, err)
			}

			for _, tc := range []struct {
				name, index, worktree string
				wantExit              int
			}{
				{"index-match", clean + fixture + "\n", clean, 1},
				{"worktree-match", clean, clean + fixture + "\n", 0},
			} {
				t.Run(tc.name, func(t *testing.T) {
					stage(t, tc.index)
					write(t, tc.worktree)
					indexPath := filepath.Join(root, ".git", "index")
					before, err := os.ReadFile(indexPath)
					if err != nil {
						t.Fatal(err)
					}
					cmd := command("bash", hook)
					out, err := cmd.CombinedOutput()
					if cmd.ProcessState == nil {
						t.Fatal(err)
					}
					if code := cmd.ProcessState.ExitCode(); code != tc.wantExit {
						t.Errorf("pre-commit exit = %d, want %d from staged content", code, tc.wantExit)
					}
					if strings.Contains(string(out), fixture) {
						t.Error("pre-commit printed a matched value")
					}
					if tc.wantExit == 1 && !strings.Contains(string(out), "--- "+name) {
						t.Error("pre-commit did not identify the staged path")
					}
					after, err := os.ReadFile(indexPath)
					if err != nil || !bytes.Equal(before, after) {
						t.Errorf("pre-commit did not preserve the index: %v", err)
					}
					worktree, err := os.ReadFile(path)
					if err != nil || string(worktree) != tc.worktree {
						t.Errorf("pre-commit did not preserve the worktree: %v", err)
					}
				})
			}
		})
	}
}
