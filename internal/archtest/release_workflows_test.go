// SPDX-License-Identifier: Apache-2.0

package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestReleaseWorkflowGuards(t *testing.T) {
	readWorkflowBytes := func(t *testing.T, name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	readWorkflow := func(t *testing.T, name string, dst any) {
		t.Helper()
		if err := yaml.Unmarshal(readWorkflowBytes(t, name), dst); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
	}
	splitTerms := func(expr string) []string {
		predicate := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(expr), "${{"), "}}"))
		terms := strings.Split(predicate, "&&")
		for i := range terms {
			terms[i] = strings.Join(strings.Fields(terms[i]), " ")
		}
		slices.Sort(terms)
		return terms
	}

	t.Run("publish does not poll CI", func(t *testing.T) {
		raw := string(readWorkflowBytes(t, "publish.yml"))
		if strings.Contains(raw, "sleep ") {
			t.Error("publish.yml must not sleep or poll waiting for CI")
		}
		var workflow struct {
			On struct {
				Push any `yaml:"push"`
				Call struct {
					Inputs map[string]struct {
						Type string
					} `yaml:"inputs"`
				} `yaml:"workflow_call"`
				Dispatch any `yaml:"workflow_dispatch"`
			}
			Jobs map[string]struct {
				Needs       []string
				If          string
				Permissions map[string]string
				With        map[string]string
				Steps       []struct {
					With map[string]string
				}
			}
		}
		if err := yaml.Unmarshal([]byte(raw), &workflow); err != nil {
			t.Fatalf("parse publish.yml: %v", err)
		}
		if workflow.On.Push != nil {
			t.Error("publish.yml must not trigger directly on push")
		}
		if workflow.On.Dispatch == nil {
			t.Error("publish.yml must keep workflow_dispatch for manual publishing")
		}
		if workflow.On.Call.Inputs["checkout_ref"].Type != "string" {
			t.Error("publish.yml workflow_call must accept a string checkout_ref input")
		}
		if _, exists := workflow.Jobs["wait-for-ci"]; exists {
			t.Fatal("publish.yml must not define wait-for-ci")
		}
		for name, job := range workflow.Jobs {
			if perm, ok := job.Permissions["checks"]; ok {
				t.Errorf("publish.yml job %q must not request checks permission (got %q)", name, perm)
			}
		}
		if got := workflow.Jobs["image"].With["checkout-ref"]; got != "${{ inputs.checkout_ref }}" {
			t.Errorf("publish.yml image checkout-ref = %q; want ${{ inputs.checkout_ref }}", got)
		}
		if got := workflow.Jobs["image"].With["release-tag"]; got != "${{ inputs.release_tag }}" {
			t.Errorf("publish.yml image release-tag = %q; want ${{ inputs.release_tag }}", got)
		}
		notices := workflow.Jobs["notices"]
		if got := strings.TrimSpace(notices.If); got != "inputs.release_tag != ''" {
			t.Errorf("notices condition = %q; want %q", got, "inputs.release_tag != ''")
		}
		if len(notices.Steps) == 0 || notices.Steps[0].With["ref"] != "${{ inputs.checkout_ref || inputs.release_tag }}" {
			t.Errorf("notices checkout ref = %v; want ${{ inputs.checkout_ref || inputs.release_tag }}", notices.Steps)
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
		if workflow.Concurrency != nil {
			t.Error("release-please concurrency must not extend to the workflow")
		}
		if _, exists := workflow.Jobs["publish"]; exists {
			t.Error("release-please.yml must not call publish.yml directly (release-publish.yml handles it)")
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
		// Release publishing checks this SHA's ci-success, so a later push must not replace its pending CI run.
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
		if perm, hasChecks := job.Permissions["checks"]; hasChecks {
			t.Errorf("edge job must not request checks permission now wait-for-ci is gone (got %q)", perm)
		}
		want := []string{
			"github.event.workflow_run.conclusion == 'success'",
			"github.event.workflow_run.event == 'push'",
			"github.event.workflow_run.head_branch == 'main'",
			"github.event.workflow_run.head_repository.full_name == github.repository",
		}
		if got := splitTerms(job.If); !slices.Equal(got, want) {
			t.Errorf("edge-publish gate = %q; want %v", job.If, want)
		}
		if got := job.With["checkout_ref"]; got != "${{ github.event.workflow_run.head_sha }}" {
			t.Errorf("edge-publish checkout_ref = %q; want tested workflow_run head_sha", got)
		}
	})

	t.Run("auto-rc publish permissions", func(t *testing.T) {
		var workflow struct {
			Jobs map[string]struct {
				Permissions map[string]string
				With        map[string]string
			}
		}
		readWorkflow(t, "auto-rc.yml", &workflow)
		if got := workflow.Jobs["rc"].With["sha"]; got != "${{ github.event.workflow_run.head_sha }}" {
			t.Errorf("auto-rc rc.with.sha = %q; want workflow_run head_sha", got)
		}
		if workflow.Jobs["rc"].Permissions["checks"] != "read" {
			t.Errorf("auto-rc rc.permissions.checks = %q; want read (required by hub reusable)", workflow.Jobs["rc"].Permissions["checks"])
		}
		if perm, hasChecks := workflow.Jobs["publish"].Permissions["checks"]; hasChecks {
			t.Errorf("auto-rc publish must not request checks permission now wait-for-ci is gone (got %q)", perm)
		}
	})

	t.Run("release publish CI gate", func(t *testing.T) {
		raw := string(readWorkflowBytes(t, "release-publish.yml"))
		if strings.Contains(raw, "sleep ") {
			t.Error("release-publish.yml must not sleep or poll waiting for CI")
		}
		var workflow struct {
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
				Needs       []string
				Permissions map[string]string
				With        map[string]string
				Steps       []struct {
					Uses string
					Run  string
				}
			}
		}
		if err := yaml.Unmarshal([]byte(raw), &workflow); err != nil {
			t.Fatalf("parse release-publish.yml: %v", err)
		}
		run := workflow.On.Run
		if !slices.Equal(run.Workflows, []string{"CI", "release-please"}) || !slices.Equal(run.Types, []string{"completed"}) || !slices.Equal(run.Branches, []string{"main"}) {
			t.Errorf("release-publish trigger = %+v; want CI and release-please completed on main", run)
		}
		check, ok := workflow.Jobs["check"]
		if !ok {
			t.Fatal("release-publish.yml must define a check job")
		}
		for _, needle := range []string{
			"github.event.workflow_run.conclusion == 'success'",
			"github.event.workflow_run.head_branch == 'main'",
			"github.event.workflow_run.head_repository.full_name == github.repository",
			"github.event.workflow_run.event == 'push'",
			"github.event.workflow_run.path == '.github/workflows/release-please.yml' && github.event.workflow_run.event == 'workflow_dispatch'",
		} {
			if !strings.Contains(strings.Join(strings.Fields(check.If), " "), needle) {
				t.Errorf("release-publish check.if missing %q (got %q)", needle, check.If)
			}
		}
		if check.Permissions["contents"] != "read" || check.Permissions["actions"] != "read" || check.Permissions["checks"] != "read" {
			t.Errorf("release-publish check permissions = %v; want contents/actions/checks read", check.Permissions)
		}
		if len(check.Steps) != 1 || check.Steps[0].Uses != "" || check.Steps[0].Run == "" {
			t.Fatalf("release-publish check must run a single API-only step without checkout; got %+v", check.Steps)
		}
		publish, ok := workflow.Jobs["publish"]
		if !ok {
			t.Fatal("release-publish.yml must define a publish job")
		}
		if !slices.Equal(publish.Needs, []string{"check"}) || publish.If != "needs.check.outputs.publish == 'true'" {
			t.Errorf("release-publish publish needs/if = %v / %q", publish.Needs, publish.If)
		}
		if publish.Uses != "./.github/workflows/publish.yml" {
			t.Errorf("release-publish publish uses = %q; want ./.github/workflows/publish.yml", publish.Uses)
		}
		if perm, hasChecks := publish.Permissions["checks"]; hasChecks {
			t.Errorf("release-publish publish must not request checks permission (got %q)", perm)
		}
		if publish.With["release_tag"] != "${{ needs.check.outputs.release_tag }}" || publish.With["checkout_ref"] != "${{ needs.check.outputs.sha }}" {
			t.Errorf("release-publish publish with = %v", publish.With)
		}

		// Execute the real check step script against a synthetic gh shim to prove AC2.
		if _, err := exec.LookPath("bash"); err != nil {
			t.Fatalf("bash required for workflow script test: %v", err)
		}
		if _, err := exec.LookPath("jq"); err != nil {
			t.Fatalf("jq required for workflow script test: %v", err)
		}

		const (
			sha      = "1111111111111111111111111111111111111111"
			otherSHA = "2222222222222222222222222222222222222222"
			tagObj   = "3333333333333333333333333333333333333333"
			newerSHA = "4444444444444444444444444444444444444444"
			created  = "2026-12-30T10:00:00Z"
			updated  = "2026-12-30T10:02:00Z"
			inRun    = "2026-12-30T10:01:00Z"
			oldTime  = "2026-12-27T02:28:00Z"
		)
		script := check.Steps[0].Run
		baseAssets := `[]`
		allAssets := `[{"name":"THIRD_PARTY_NOTICES.md"},{"name":"demo.spdx.json"},{"name":"demo.cdx.json"},{"name":"demo-1.2.3.tgz"}]`
		defaultReleases := fmt.Sprintf(`[{"tag_name":"v1.2.3","draft":false,"prerelease":false,"target_commitish":%q,"published_at":%q}]`, sha, inRun)
		cases := []struct {
			name        string
			triggerPath string
			headSHA     string
			releases    string
			tagRef      string
			tagObject   string
			assets      string
			ciRuns      string
			checkRuns   string
			wantErr     bool
			wantPublish string
			wantTag     string
			wantSHA     string
		}{
			{
				name:        "CI success publishes matching release",
				triggerPath: ".github/workflows/ci.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"completed","conclusion":"success","check_suite_id":42}]}`, sha),
				checkRuns:   fmt.Sprintf(`{"check_runs":[{"id":10,"name":"ci-success","head_sha":%q,"status":"completed","conclusion":"success","app":{"slug":"github-actions"}}]}`, sha),
				wantPublish: "true",
				wantTag:     "v1.2.3",
			},
			{
				name:        "release-please defers when CI is still running",
				triggerPath: ".github/workflows/release-please.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"in_progress","conclusion":null,"check_suite_id":42}]}`, sha),
				wantPublish: "false",
			},
			{
				name:        "release-please publishes once CI succeeded",
				triggerPath: ".github/workflows/release-please.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"completed","conclusion":"success","check_suite_id":42}]}`, sha),
				checkRuns:   fmt.Sprintf(`{"check_runs":[{"id":10,"name":"ci-success","head_sha":%q,"status":"completed","conclusion":"success","app":{"slug":"github-actions"}}]}`, sha),
				wantPublish: "true",
				wantTag:     "v1.2.3",
			},
			{
				name:        "release-please on newer head_sha publishes earlier release verified on peeled SHA",
				triggerPath: ".github/workflows/release-please.yml",
				headSHA:     newerSHA,
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"completed","conclusion":"success","check_suite_id":42}]}`, sha),
				checkRuns:   fmt.Sprintf(`{"check_runs":[{"id":10,"name":"ci-success","head_sha":%q,"status":"completed","conclusion":"success","app":{"slug":"github-actions"}}]}`, sha),
				wantPublish: "true",
				wantTag:     "v1.2.3",
				wantSHA:     sha,
			},
			{
				name:        "release-please on newer head_sha refuses earlier release with failed CI",
				triggerPath: ".github/workflows/release-please.yml",
				headSHA:     newerSHA,
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"completed","conclusion":"failure","check_suite_id":42}]}`, sha),
				wantErr:     true,
			},
			{
				name:        "release-please ignores older unpublished release outside run window",
				triggerPath: ".github/workflows/release-please.yml",
				headSHA:     newerSHA,
				releases:    fmt.Sprintf(`[{"tag_name":"v1.2.2","draft":false,"prerelease":false,"target_commitish":%q,"published_at":%q}]`, otherSHA, oldTime),
				wantPublish: "false",
			},
			{
				name:        "release-please skips tag moved away from target_commitish",
				triggerPath: ".github/workflows/release-please.yml",
				headSHA:     newerSHA,
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, otherSHA),
				wantPublish: "false",
			},
			{
				name:        "failed CI is refused",
				triggerPath: ".github/workflows/release-please.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"completed","conclusion":"failure","check_suite_id":42}]}`, sha),
				wantErr:     true,
			},
			{
				name:        "cancelled CI is refused",
				triggerPath: ".github/workflows/release-please.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"completed","conclusion":"cancelled","check_suite_id":42}]}`, sha),
				wantErr:     true,
			},
			{
				name:        "failed ci-success check is refused",
				triggerPath: ".github/workflows/ci.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"completed","conclusion":"success","check_suite_id":42}]}`, sha),
				checkRuns:   fmt.Sprintf(`{"check_runs":[{"id":10,"name":"ci-success","head_sha":%q,"status":"completed","conclusion":"failure","app":{"slug":"github-actions"}}]}`, sha),
				wantErr:     true,
			},
			{
				name:        "moved tag pointing to different commit is skipped",
				triggerPath: ".github/workflows/ci.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, otherSHA),
				wantPublish: "false",
			},
			{
				name:        "annotated tag peeled to matching commit publishes",
				triggerPath: ".github/workflows/ci.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"tag","sha":%q}}`, tagObj),
				tagObject:   fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      baseAssets,
				ciRuns:      fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"push","head_branch":"main","head_repository":{"full_name":"owner/demo"},"run_started_at":"2026-01-01T00:00:00Z","status":"completed","conclusion":"success","check_suite_id":42}]}`, sha),
				checkRuns:   fmt.Sprintf(`{"check_runs":[{"id":10,"name":"ci-success","head_sha":%q,"status":"completed","conclusion":"success","app":{"slug":"github-actions"}}]}`, sha),
				wantPublish: "true",
				wantTag:     "v1.2.3",
			},
			{
				name:        "already uploaded release assets skip duplicate publish",
				triggerPath: ".github/workflows/release-please.yml",
				tagRef:      fmt.Sprintf(`{"object":{"type":"commit","sha":%q}}`, sha),
				assets:      allAssets,
				wantPublish: "false",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tmp := t.TempDir()
				binDir := filepath.Join(tmp, "bin")
				if err := os.MkdirAll(binDir, 0o700); err != nil {
					t.Fatal(err)
				}
				releases := tc.releases
				if releases == "" {
					releases = defaultReleases
				}
				headSHA := tc.headSHA
				if headSHA == "" {
					headSHA = sha
				}
				wantSHA := tc.wantSHA
				if wantSHA == "" {
					wantSHA = sha
				}
				shim := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
if [ "${1:-}" != "api" ]; then
  echo "unexpected gh command: $*" >&2
  exit 1
fi
case "${2:-}" in
  "repos/owner/demo/releases?per_page=100")
    printf '%%s' %q ;;
  "repos/owner/demo/git/ref/tags/v1.2.3")
    printf '%%s' %q ;;
  "repos/owner/demo/git/tags/%s")
    printf '%%s' %q ;;
  "repos/owner/demo/releases/tags/v1.2.3")
    printf '{"assets":%%s}' %q ;;
  "repos/owner/demo/actions/workflows/ci.yml/runs?head_sha=%s&event=push&branch=main&per_page=100")
    printf '%%s' %q ;;
  "repos/owner/demo/check-suites/42/check-runs?check_name=ci-success&per_page=100")
    printf '%%s' %q ;;
  *)
    echo "unexpected gh api path: ${2:-}" >&2
    exit 1 ;;
esac
`,
					releases,
					tc.tagRef,
					tagObj,
					tc.tagObject,
					tc.assets,
					sha,
					tc.ciRuns,
					tc.checkRuns,
				)
				if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(shim), 0o700); err != nil { // #nosec G306 -- executable test shim in temp dir
					t.Fatal(err)
				}
				outFile := filepath.Join(tmp, "github_output")
				cmd := exec.CommandContext(t.Context(), "bash", "-c", script) // #nosec G204 -- executes workflow script loaded from this repository
				cmd.Env = []string{
					"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
					"GITHUB_OUTPUT=" + outFile,
					"REPO=owner/demo",
					"SHA=" + headSHA,
					"TRIGGER_PATH=" + tc.triggerPath,
					"TRIGGER_CREATED_AT=" + created,
					"TRIGGER_UPDATED_AT=" + updated,
				}
				out, err := cmd.CombinedOutput()
				if tc.wantErr {
					if err == nil {
						t.Fatalf("expected failure, got exit 0; output: %s", out)
					}
					gotOut, _ := os.ReadFile(outFile) // #nosec G304 -- test temp file
					if strings.Contains(string(gotOut), "publish=true") {
						t.Fatalf("refused run wrote publish=true: %s", gotOut)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected failure: %v; output: %s", err, out)
				}
				rawOut, err := os.ReadFile(outFile) // #nosec G304 -- test temp file
				if err != nil {
					t.Fatalf("read GITHUB_OUTPUT: %v", err)
				}
				got := map[string]string{}
				for _, line := range strings.Split(strings.TrimSpace(string(rawOut)), "\n") {
					if k, v, ok := strings.Cut(line, "="); ok {
						got[k] = v
					}
				}
				if got["publish"] != tc.wantPublish {
					t.Errorf("publish = %q; want %q (output: %s)", got["publish"], tc.wantPublish, out)
				}
				if tc.wantPublish == "true" {
					if got["release_tag"] != tc.wantTag || got["sha"] != wantSHA {
						t.Errorf("outputs = %v; want release_tag=%q sha=%q", got, tc.wantTag, wantSHA)
					}
				}
			})
		}
	})
}
