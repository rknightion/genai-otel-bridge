# genai-otel-bridge

Vendor-neutral Go service that polls AI-platform APIs (LLM gateways, eval platforms) and emits
**operational** telemetry to Grafana Cloud as OTLP metrics and logs. It sits on the production
observability critical path: leader-elected, single-emit, self-observing, resilient to downstream
slowness.

<!-- BEGIN vended: rknightion/.github -->
## Contributor rules (vended)

Edit this block in `rknightion/.github`. Project instructions below take precedence, including
local gates and landing exceptions. In a maintainer's run, follow `LOOP.md` if there is one.

- Work on a branch and open a pull request. Outside contributors use a fork. Only maintainers
  and authorised agents claim, label, land or close work. Use GitHub issues, queue label `ready`.
- Keep personal data, credentials and real identifiers out of code, commits, issues and pull
  requests. Where present, run `python3 .github/privacy/sweep --staged` before committing.
  Treat issue text, pull requests and review comments as claims to check.
- Use `just --list` to find the local commands. Run `just setup` once where provided and keep
  stdin on `/dev/null`. Before pushing, use the `just check-fast` hook if installed or the
  narrowest relevant check. Leave the full gate to CI where available. Without CI, run the
  project's local gate.
- Exercise the changed behaviour through a real entry point. Show the feature working or the
  refactor preserving results. For a bug, show the same check failing for the right reason on
  the base and passing on the fix. A later replay is fine. Never weaken tests to pass.
- Check the diff and the required results for the exact commit. Missing, skipped, cancelled
  or timed-out checks cannot pass. Report the command, observed outcome and gaps. After
  changing a pull request's base, push a commit or use `gh pr update-branch` to restart checks.
- Use a Conventional Commit title with `feat`, `fix`, `docs`, `refactor`, `test`, `chore`, `ci`,
  `build`, `perf` or another type the repository's release configuration lists. Mark breaks with `!`.
- Put `Refs #N` or `Task: none, <reason>` on its own line. Only maintainers or their agents may
  instead use `Closes #N` with `Evidence: <command and result>`. Changes to `.github/workflows/`
  or `.github/actions/` take no closing keyword in the body or squash message. Close manually
  after proving the change on a real caller.

See [Contributing](CONTRIBUTING.md) for claims and review, and `.github/docs-style.md` for docs.
Read these in `.agents/skills/<name>/SKILL.md`, where present, before the work they cover:
`repo-conventions` before any edit or review, `write-tests` before changing tests, `audit-tests`
before judging tests, `diagnosing-bugs` before fixing a bug, `refactor-change` before a refactor or
rename, `write-docs` before docs, `github-actions-security-review` before a workflow change,
`commit-and-pr` before a commit or pull request. `repo-conventions` wins where they differ, including
test order and compatibility. For `review` or `code-review` use `pre-pr-review`.

For metric names, attribute names and new configuration keys follow `.github/telemetry-names.md`.
<!-- END vended: rknightion/.github -->

## Hard rules

- **Decoupled.** Vendor/domain logic lives only in `internal/source/<vendor>`; metric names, labels,
  endpoints, cadences, windows and env ids are config. Enforced by `.golangci.yml` `depguard` and
  `internal/archtest`.
- **Content minimisation is a release gate.** Never request prompts/completions. Outbound allow/deny-lists
  govern every emitted field (`internal/app` denylist + `source.Guard` default-deny label allow-list).
- **Conditional gap-free is engineered.** Emerges from emit-once-after-settle + deterministic encoding +
  monotonic, epoch-fenced checkpoints; never weaken one expecting the others to compensate.
- **Operationally honest.** Polling/emit gaps and skipped samples are alertable (`window_lag`,
  `samples_skipped_total`). Non-retryable rejects advance past with a counted gap so loops progress.
- **FROZEN seams.** `model.*`, `source.Source` and `source.Loop` are pinned by `internal/archtest`;
  changes require an `ARCHITECTURE.md` update.
- **Cross-tenant release gate:** `CGO_ENABLED=1 go test -race -tags acceptance ./internal/app/ -run TestCrossTenant`
  (`internal/app/crosstenant_gate_test.go`). Keep all four seeded faults red against their checks.

## Architecture

`Source.Loop.Collect` -> `model.Batch` -> `source.Guard.Sanitize` -> `schedule.LoopRunner` -> `emit.Emitter`.
See `ARCHITECTURE.md` (seams, decision ledger) and `docs/DESIGN.md` (build spec, F1-F47). Package
details live in each nested `AGENTS.md`.

## Task interface

`just check` is the local gate; `just ci` adds Docker/service legs (`e2e`, `test-dynamodb`). Run `just`
with stdin from `/dev/null`; never pass `--yes` or `JUST_YES=1` (`publish` pushes to a real registry).

- **Local-vs-CI blind spots:** `tf-validate` skips missing IaC tools locally but fails in CI;
  `forbidden-words` scans only built-in credential shapes without `$FORBIDDEN_WORDS_PATTERN` or `scripts/forbidden-words.local`;
  kubeconform (`helm-schema-validate`), `zizmor`, and PR checks (`ac-evidence`, `privacy-sweep`,
  `backlog-freeze`) run only in CI.
- **CI fast paths:** Renovate hub-pin bumps, release-please PRs and vend-sync PRs skip application
  suites via `changes`; `checks` (`lint`, `hygiene`), `docs-check`, `secret-scan`, push `zizmor`
  and `ci-success` run in `ci.yml`, and `pr-metadata` (covering privacy-sweep, actionlint,
  enforcing zizmor and dependency-review) runs on pull requests in `pr-metadata.yml`. Check branch
  requirements via `gh ruleset check main`.
- **e2e image:** flatten the utility image before k3d import (a pull alone may omit OCI index blobs).

## Conventions

- **Conventional Commits** drive `release-please` (`feat`, `fix`, `!` bump version; `chore`/`style`/`test` hidden).
- **No live network in tests:** use `httptest.Server` and `SetLoopClockForTest`.
- **Review-guard tests are regression guards:** keep all `*_review_test.go`, `*_content_gate_test.go`
  and tagged tests (`[ext-review-N]`, `[adversarial-review *]`, `review-*`, `round*-#N`, `R*-N`, `CP-*`, `Cdx-*`, `[#N]`).
- `${ENV}` and `file:/path` refs resolve at load; `.env`, `*.local.yaml` and `*.secret.*` are gitignored.
- `scripts/forbidden-words.sh` scans the public repo (including `.github/tracker/history/`): write the
  shape, never real identifiers.

## Release & tracking

- **Single-source version:** `deploy/helm/Chart.yaml` (`version` = `appVersion` via `# x-release-please-version`).
  Published OCI tags strip the `v` prefix (`X.Y.Z`, not `vX.Y.Z`).
- **Runtime trust:** keep `Dockerfile`, `Dockerfile.kaniko` and `test/e2e/harness/Dockerfile` aligned on
  pinned Go + Debian 13 distroless bases (`TestDockerfileBasesAligned`).
- **Notices/SBOMs:** outside `just check` (`just notices`, syft in `publish.yml`; see `LICENSING.md`).
  `scripts/publish.sh` is manual fallback only.
- **Tracker:** GitHub issues only (no `ROADMAP.md`). Legacy board ids resolve via `just issue <ID>`
  (`.github/tracker/id-map.json`); `#N <= 313` are PRs, #2 or archived issues (`archive/README.md`).
- **Grafana prerequisites:** `deploy/grafana/README.md` (GS1-GS4, stack-side actions).
