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

	t.Run("release push CI concurrency", func(t *testing.T) {
		var workflow struct {
			Concurrency struct {
				Group            string
				CancelInProgress string `yaml:"cancel-in-progress"`
			}
		}
		readWorkflow(t, "ci.yml", &workflow)
		// Release publishing waits for this SHA's ci-success, so a later push must not replace its pending CI run.
		const want = "${{ github.event_name == 'push' && github.ref == 'refs/heads/main' && " +
			"startsWith(github.event.head_commit.message, 'chore(main): release ') && " +
			"format('ci-{0}-release-{1}', github.workflow, github.sha) || " +
			"format('ci-{0}-{1}', github.workflow, github.ref) }}"
		if got := workflow.Concurrency.Group; got != want {
			t.Errorf("CI must give release pushes to main a SHA-scoped concurrency group; got %q", got)
		}
		if got := workflow.Concurrency.CancelInProgress; got != "${{ github.ref != 'refs/heads/main' }}" {
			t.Errorf("CI must cancel in-progress runs only outside main; cancel-in-progress = %q", got)
		}
	})

	t.Run("edge publish CI gate", func(t *testing.T) {
		var edge struct {
			On struct {
				Run struct {
					Workflows []string
					Types     []string
					Branches  []string
				} `yaml:"workflow_run"`
			}
			Jobs map[string]struct {
				If          string
				Uses        string
				Permissions map[string]string
				With        map[string]string
			}
		}
		readWorkflow(t, "edge-publish.yml", &edge)
		run := edge.On.Run
		if !slices.Equal(run.Workflows, []string{"CI"}) || !slices.Equal(run.Types, []string{"completed"}) || !slices.Equal(run.Branches, []string{"main"}) {
			t.Errorf("edge-publish must follow completed CI runs on main; trigger = %+v", run)
		}
		job, ok := edge.Jobs["edge"]
		if !ok {
			t.Fatal("edge-publish.yml must define an edge job")
		}
		if job.Uses != "./.github/workflows/publish.yml" {
			t.Errorf("edge job uses = %q; want ./.github/workflows/publish.yml", job.Uses)
		}
		if job.Permissions["checks"] != "read" {
			t.Errorf("edge job permissions.checks = %q; want read (required by publish.yml wait-for-ci)", job.Permissions["checks"])
		}
		predicate := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(job.If, "${{"), "}}"))
		terms := strings.Split(predicate, "&&")
		for i := range terms {
			terms[i] = strings.TrimSpace(terms[i])
		}
		slices.Sort(terms)
		want := []string{
			"github.event.workflow_run.conclusion == 'success'",
			"github.event.workflow_run.event == 'push'",
			"github.event.workflow_run.head_repository.full_name == github.repository",
		}
		if !slices.Equal(terms, want) {
			t.Errorf("edge-publish gate = %q; want %v", job.If, want)
		}
		if got := job.With["checkout_ref"]; got != "${{ github.event.workflow_run.head_sha }}" {
			t.Errorf("edge-publish checkout_ref = %q; want tested workflow_run head_sha", got)
		}

		var publish struct {
			On struct {
				Push any `yaml:"push"`
				Call struct {
					Inputs map[string]struct {
						Type string
					} `yaml:"inputs"`
				} `yaml:"workflow_call"`
			}
			Jobs map[string]struct {
				With map[string]string
			}
		}
		readWorkflow(t, "publish.yml", &publish)
		if publish.On.Push != nil {
			t.Error("publish.yml must not trigger directly on push (edge-publish.yml triggers on workflow_run)")
		}
		if publish.On.Call.Inputs["checkout_ref"].Type != "string" {
			t.Error("publish.yml workflow_call must accept a string checkout_ref input")
		}
		if got := publish.Jobs["image"].With["checkout-ref"]; got != "${{ inputs.checkout_ref }}" {
			t.Errorf("publish.yml image checkout-ref = %q; want ${{ inputs.checkout_ref }}", got)
		}
	})
}
