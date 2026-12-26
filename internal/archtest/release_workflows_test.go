// SPDX-License-Identifier: Apache-2.0

package archtest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestReleaseWorkflowGuards(t *testing.T) {
	readWorkflow := func(t *testing.T, name string, dst any) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(b, dst); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
	}

	t.Run("notices CI gate", func(t *testing.T) {
		var workflow struct {
			Jobs map[string]struct {
				Needs []string
				If    string
			}
		}
		readWorkflow(t, "publish.yml", &workflow)
		notices := workflow.Jobs["notices"]
		if !slices.Contains(notices.Needs, "wait-for-ci") {
			t.Fatal("notices must wait for wait-for-ci")
		}
		// Tagged RC and dispatch runs skip wait-for-ci, while a failed or cancelled wait must block upload.
		const want = "always() && (needs.wait-for-ci.result == 'success' || needs.wait-for-ci.result == 'skipped') && inputs.release_tag != ''"
		predicate := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(notices.If), "${{"), "}}")
		if got := strings.Join(strings.Fields(predicate), " "); got != want {
			t.Errorf("notices condition = %q; want %q", got, want)
		}
	})

	t.Run("release-please concurrency", func(t *testing.T) {
		type concurrency struct {
			Group            string
			CancelInProgress *bool `yaml:"cancel-in-progress"`
		}
		var workflow struct {
			Concurrency *concurrency
			Jobs        map[string]struct{ Concurrency *concurrency }
		}
		readWorkflow(t, "release-please.yml", &workflow)
		policy := workflow.Jobs["release-please"].Concurrency
		if policy == nil {
			t.Fatal("release-please must declare job-level concurrency")
		}
		if strings.TrimSpace(policy.Group) == "" || strings.Contains(policy.Group, "${{") {
			t.Errorf("release-please must use one fixed group across push and dispatch; got %q", policy.Group)
		}
		if policy.CancelInProgress == nil || *policy.CancelInProgress {
			t.Error("release-please must not cancel an in-progress job")
		}
		if workflow.Concurrency != nil || workflow.Jobs["publish"].Concurrency != nil {
			t.Error("release-please concurrency must not extend to the workflow or publish job")
		}
	})
}
