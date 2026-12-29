set shell := ["bash", "-euo", "pipefail", "-c"]

import 'semconv.just'

# renovate: datasource=github-releases depName=golangci/golangci-lint versioning=semver
golangci_lint_version := env('GOLANGCI_LINT_VERSION', 'v2.16.0')
# renovate: datasource=github-tags depName=kubernetes-sigs/controller-runtime versioning=loose
setup_envtest_version := env('SETUP_ENVTEST_VERSION', 'release-0.23')
# renovate: datasource=github-releases depName=kubernetes-sigs/controller-tools versioning=semver extractVersion=^envtest-v(?<version>.+)$
envtest_k8s_version := env('ENVTEST_K8S_VERSION', '1.38.0')
# renovate: datasource=github-releases depName=helm/helm versioning=semver
helm_version := env('HELM_VERSION', 'v4.3.3')
# renovate: datasource=github-releases depName=k3d-io/k3d versioning=semver
k3d_version := env('K3D_VERSION', 'v5.9.0')
# renovate: datasource=docker depName=rancher/k3s versioning=regex:^v(?<major>\d+)\.(?<minor>\d+)\.(?<patch>\d+)-k3s(?<build>\d+)$
k3s_image := env('K3S_IMAGE', 'rancher/k3s:v1.37.4-k3s1')
# renovate: datasource=github-releases depName=google/go-licenses versioning=semver
go_licenses_version := env('GO_LICENSES_VERSION', 'v2.0.1')
# renovate: datasource=github-releases depName=anchore/syft versioning=semver
syft_version := env('SYFT_VERSION', 'v1.58.0')
# renovate: datasource=github-releases depName=betterleaks/betterleaks versioning=semver extractVersion=^v(?<version>.*)$
betterleaks_version := env('BETTERLEAKS_VERSION', '2.0.3')

# Update this version and the archive digests in _tools-ast-grep together.
ast_grep_version := '0.51.3'

image := env('IMAGE', 'genai-otel-bridge:dev')
e2e_helper_image := env('E2E_HELPER_IMAGE', 'genai-otel-bridge-e2e-helper:dev')

go := env('GO', 'go')
tools_dir := justfile_directory() / ".tools"
ast_grep := tools_dir / ('ast-grep-' + ast_grep_version)
git_version := `git describe --tags --always --dirty 2>/dev/null || echo dev`
ldflags := "-X github.com/rknightion/genai-otel-bridge/internal/version.Version=" + git_version

# Force module mode for all Go tooling so local vendor/ trees cannot diverge from CI.
export GOFLAGS := env('GOFLAGS', '-mod=readonly')

# Show the task surface.
default:
    @just --list

# Install the pinned dev and e2e tools, fetch modules, and prefetch envtest assets.
setup: _tools _tools-e2e (_ast-grep 'setup')
    {{ go }} mod download
    {{ tools_dir }}/setup-envtest use {{ envtest_k8s_version }} --bin-dir {{ tools_dir }}/envtest >/dev/null

# Prepare the source gate toolchain and compile the service and integration test binaries.
cloud-bootstrap: setup _tools-betterleaks
    {{ go }} build ./...
    scratch="$(mktemp -d)"; trap 'rm -rf "$scratch"' EXIT; {{ go }} test -c -tags acceptance -o "$scratch/acceptance.test" ./internal/app/; {{ go }} test -c -tags envtest -o "$scratch/envtest.test" ./test/integration/...

# The pre-commit gate: every CI leg that runs with only the language toolchain installed.
[group('check')]
check: fmt-check build typecheck lint (gen-check 'locked') test test-race test-acceptance test-envtest spec-check secret-scan forbidden-words spdx-check (helm-lint 'locked') tf-validate docs-check

# CI superset: semconv-check and e2e need a Docker daemon; test-dynamodb needs the DynamoDB Local service container.
[group('check')]
ci: check semconv-check test-dynamodb e2e

# Format Go, Python and this justfile in place.
[group('check')]
fmt: _tools-lint
    {{ tools_dir }}/golangci-lint fmt
    uv run --locked ruff format
    just --fmt

# Verify Go, Python and justfile formatting without mutating tracked files.
[group('check')]
[no-exit-message]
fmt-check: _tools-lint
    just --fmt --check
    {{ tools_dir }}/golangci-lint fmt --diff
    uv run --locked ruff format --check

# Type-check Go and the Python helpers.
[group('check')]
[no-exit-message]
typecheck: typecheck-python
    {{ go }} vet ./...

[private]
typecheck-python:
    uv run --locked ty check

# Lint Python and Go (plain, acceptance and envtest/e2e builds).
[group('check')]
[no-exit-message]
lint: _tools-lint
    uv run --locked ruff check
    just _ast-grep scan
    {{ tools_dir }}/golangci-lint run
    {{ tools_dir }}/golangci-lint run --build-tags acceptance
    {{ tools_dir }}/golangci-lint run --build-tags "acceptance envtest e2e"

# Run the default Go suite and Python checks; a filter runs only matching Go tests.
[group('check')]
[no-exit-message]
test filter="":
    {{ go }} test {{ if filter == "" { "" } else { "-run " + filter } }} ./...
    {{ if filter == "" { 'just test-python' } else { ':' } }}

[private]
test-python:
    just _ast-grep test
    uv run --locked python deploy/grafana/self-obs/sim_poller_stale.py

# Run the default Go suite under the race detector.
[group('check')]
[no-exit-message]
test-race:
    CGO_ENABLED=1 {{ go }} test -race ./...

# Run the acceptance gates.
[group('check')]
[no-exit-message]
test-acceptance:
    CGO_ENABLED=1 {{ go }} test -race -tags acceptance ./internal/app/

# Run envtest integration against a local kube-apiserver and etcd.
[group('check')]
[no-exit-message]
[script('bash')]
test-envtest: _tools
    set -euo pipefail
    assets="$({{ tools_dir }}/setup-envtest use {{ envtest_k8s_version }} --bin-dir {{ tools_dir }}/envtest -p path)"
    export KUBEBUILDER_ASSETS="$assets"
    echo "envtest assets: $KUBEBUILDER_ASSETS"
    {{ go }} test -tags envtest -count=1 ./test/integration/...

# Typecheck, simulate invariants, and run scenario tests for the leader-election and checkpoint Quint model.
[group('check')]
[no-exit-message]
spec-check:
    #!/usr/bin/env bash
    set -euo pipefail
    command -v node >/dev/null 2>&1 || { echo "node is required for spec-check" >&2; exit 1; }
    expected_version="$(node -e 'console.log(require("./tools/quint/package.json").devDependencies["@informalsystems/quint"])')"
    quint_bin="tools/quint/node_modules/.bin/quint"
    if [[ ! -x "$quint_bin" ]] || [[ "$("$quint_bin" --version)" != "$expected_version" ]]; then
      command -v npm >/dev/null 2>&1 || { echo "npm is required to install pinned quint ${expected_version} from tools/quint/package-lock.json" >&2; exit 1; }
      npm ci --prefix tools/quint --ignore-scripts --no-audit --no-fund
    fi
    spec="internal/coordinate/leader_checkpoint.qnt"
    "$quint_bin" run "$spec" --backend=typescript --main=leader_checkpoint --invariant=safetyInvariants --max-samples=300 --max-steps=30 --seed=0x20260656 --verbosity=1
    "$quint_bin" test "$spec" --backend=typescript --main=leader_checkpoint --seed=0x20260656 --verbosity=1

# Run DynamoDB tests; this CI-only leg needs the dynamodb-local service container at DYNAMODB_ENDPOINT.
[group('check')]
[no-exit-message]
test-dynamodb:
    {{ go }} test ./internal/coordinate/dynamodb/... ./internal/checkpoint/dynamodb/...
    {{ go }} test -tags acceptance ./internal/app/ -run TestDynamoDB

# Scan the whole Git history for credential shapes and forbidden identifiers.
[group('check')]
[no-exit-message]
secret-scan: _tools-betterleaks
    {{ tools_dir }}/betterleaks config check .betterleaks.toml
    {{ tools_dir }}/betterleaks git . --config .betterleaks.toml --include=merges,commit-messages --redact --no-banner

[private]
[script('bash')]
_tools-betterleaks:
    set -euo pipefail
    mkdir -p {{ tools_dir }}
    if ! { test -x {{ tools_dir }}/betterleaks && {{ tools_dir }}/betterleaks --version 2>/dev/null | grep -Fqx -e "{{ betterleaks_version }}" -e "v{{ betterleaks_version }}"; }; then
      case "$(uname -s)" in Linux) os=linux ;; Darwin) os=darwin ;; *) echo "unsupported OS: $(uname -s)" >&2; exit 1 ;; esac
      case "$(uname -m)" in x86_64|amd64) arch=x64 ;; aarch64|arm64) arch=arm64 ;; *) echo "unsupported arch: $(uname -m)" >&2; exit 1 ;; esac
      asset="betterleaks_{{ betterleaks_version }}_${os}_${arch}.tar.gz"
      base="https://github.com/betterleaks/betterleaks/releases/download/v{{ betterleaks_version }}"
      tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
      curl -sSfLo "$tmp/$asset" "$base/$asset"
      curl -sSfLo "$tmp/checksums.txt" "$base/checksums.txt"
      (cd "$tmp" && grep "  ${asset}\$" checksums.txt | sha256sum -c -)
      tar -xzf "$tmp/$asset" -C "$tmp" betterleaks
      install -m 0755 "$tmp/betterleaks" {{ tools_dir }}/betterleaks
    fi

# Scan the tracked tree for credential shapes and forbidden identifiers.
[group('check')]
[no-exit-message]
forbidden-words:
    @if [ -f scripts/forbidden-words.sh ]; then bash scripts/forbidden-words.sh; else echo "forbidden-words: skipped (guard not present in this repo)"; fi

# Require Apache-2.0 SPDX headers on tracked non-vendor Go sources.
[group('check')]
[no-exit-message]
spdx-check:
    bash scripts/spdx-check.sh

# Check page kinds, links and the configuration reference, with the same release of the check as CI.
[group('check')]
[no-exit-message]
[script('bash')]
docs-check:
    set -euo pipefail
    sha=$(sed -n 's|.*/actions/docs-check@\([0-9a-f]\{40\}\).*|\1|p' .github/workflows/ci.yml)
    uv run "https://raw.githubusercontent.com/rknightion/.github/${sha:?}/.github/actions/docs-check/docs_check.py" \
      --settings-command='{{ go }} run -mod=readonly ./internal/config/listsettings' \
      --settings-pages=config-reference.md

# Lint the bundled Helm chart.
[group('check')]
[no-exit-message]
[script('bash')]
helm-lint mode='locked': (_require-locked-python mode) _tools-helm
    set -euo pipefail
    helm="{{ tools_dir }}/helm"
    "$helm" lint deploy/helm
    HELM="$helm" KUBECTL={{ tools_dir }}/kubectl uv run --locked python test/helm/config_revisions.py
    # Render with default values: a workload with an empty image (e.g. the cleanup hook) fails here, not at uninstall.
    rendered=$("$helm" template rel deploy/helm)
    if printf '%s\n' "$rendered" | grep -nE '^[[:space:]]+image:[[:space:]]*$'; then echo 'helm-lint: a default render has an empty container image' >&2; exit 1; fi
    # The default render must not drift: compare with the committed render (regenerate it with
    # `just helm-default-render > test/helm/default-render.yaml` when a template change is intended).
    if ! just helm-default-render | diff -u test/helm/default-render.yaml -; then echo 'helm-lint: the default render differs from test/helm/default-render.yaml' >&2; exit 1; fi
    # Tenant shape: the example renders one optional Secret volume per tenant.
    example=$("$helm" template rel deploy/helm -f deploy/helm/examples/tenants-values.yaml)
    for t in team-a team-b; do
      printf '%s\n' "$example" | grep -qxF "            secretName: genai-otel-bridge-tenant-$t" || { echo "helm-lint: the example renders no Secret volume for $t" >&2; exit 1; }
    done
    [ "$(printf '%s\n' "$example" | grep -c 'secretName: genai-otel-bridge-tenant-')" = 2 ] || { echo 'helm-lint: the example must render exactly two tenant Secret volumes' >&2; exit 1; }
    # Failing variants: any tenant needs maxUnavailable 0, and a configOverride must parse.
    if "$helm" template rel deploy/helm -f deploy/helm/examples/tenants-values.yaml --set rollingUpdate.maxUnavailable=1 >/dev/null 2>&1; then echo 'helm-lint: tenants with maxUnavailable 1 must fail to render' >&2; exit 1; fi
    if "$helm" template rel deploy/helm --set-string 'configOverride=a: [' >/dev/null 2>&1; then echo 'helm-lint: a configOverride that does not parse must fail to render' >&2; exit 1; fi
    # The packaged chart must not carry the examples.
    pkg=$(mktemp -d); trap 'rm -rf "$pkg"' EXIT
    "$helm" package deploy/helm --destination "$pkg" >/dev/null
    if tar -tzf "$pkg"/*.tgz | grep -F 'examples/'; then echo 'helm-lint: the packaged chart lists examples/' >&2; exit 1; fi

# The default chart render with a fixed release name, minus the lines that carry the chart or app version.
# helm-lint compares it with test/helm/default-render.yaml.
[private]
[script('bash')]
helm-default-render: _tools-helm
    set -euo pipefail
    {{ tools_dir }}/helm template rel deploy/helm | grep -vE 'helm\.sh/chart:|app\.kubernetes\.io/version:|checksum/config:|image: ghcr\.io/rknightion/genai-otel-bridge:'

# Format, validate, lint, and scan the ECS Terraform module; missing tools fail CI and skip locally.
[group('check')]
[no-exit-message]
[script('bash')]
tf-validate:
    set -euo pipefail
    dir=deploy/ecs/terraform
    missing_tool() {
      if [ -n "${CI+x}" ]; then
        echo "tf-validate: $1 not found (required in CI)" >&2
        exit 1
      fi
      echo "tf-validate: $1 not found, skipping"
    }
    if command -v tofu >/dev/null 2>&1; then TF=tofu
    elif command -v terraform >/dev/null 2>&1; then TF=terraform
    else TF=""; missing_tool tofu/terraform
    fi
    if [ -n "$TF" ]; then
      echo "tf-validate: $TF fmt + validate"
      "$TF" -chdir="$dir" fmt -check -recursive
      "$TF" -chdir="$dir" init -backend=false -input=false >/dev/null
      "$TF" -chdir="$dir" validate
    fi
    if command -v tflint >/dev/null 2>&1; then
      echo "tf-validate: tflint"; tflint --chdir="$dir"
    else missing_tool tflint; fi
    if command -v checkov >/dev/null 2>&1; then
      echo "tf-validate: checkov"; checkov -d "$dir" --framework terraform --quiet --compact
    else missing_tool checkov; fi

# Run the full k3d failover suite; this CI-only leg needs a Docker daemon.
[group('check')]
[no-exit-message]
e2e: helm-package _tools-e2e
    E2E_BUILD_CMD='{{ just_executable() }} _e2e-build' IMAGE={{ image }} E2E_HELPER_IMAGE={{ e2e_helper_image }} K3S_IMAGE={{ k3s_image }} bash scripts/k3d-e2e.sh all

# Build the app and helper images side by side and warm the e2e test build, while the k3d cluster starts.
[private]
[script('bash')]
_e2e-build:
    set -euo pipefail
    docker build --build-arg VERSION={{ git_version }} -t {{ image }} -f Dockerfile . &
    app=$!
    docker build -t {{ e2e_helper_image }} -f test/e2e/harness/Dockerfile . &
    helper=$!
    {{ go }} test -tags e2e -count=1 -run '^$' ./test/e2e/... &
    warm=$!
    rc=0
    wait "$app" || rc=1
    wait "$helper" || rc=1
    wait "$warm" || rc=1
    exit "$rc"

# Regenerate Helm, ECS, telemetry documentation and the self-observability dashboard.
[group('gen')]
gen mode='locked': (_require-locked-python mode) _gen-go gen-dashboard

[private]
_gen-go:
    {{ go }} run ./internal/config/gen
    {{ go }} run ./internal/docs/gen

# Fail when committed generated output drifts.
[group('gen')]
[no-exit-message]
gen-check mode='locked': (_require-locked-python mode) _gen-go check-dashboard
    @git diff --exit-code -- config.schema.json deploy/helm/values.schema.json deploy/helm/values.yaml deploy/ecs/terraform/config.example.yaml docs/telemetry.md || { echo "generated files are stale — run 'just gen' and commit"; exit 1; }

# Check the generated dashboard byte for byte without overwriting the tracked manifest.
[group('gen')]
[script('bash')]
check-dashboard mode='locked': (_require-locked-python mode)
    set -euo pipefail
    tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
    uv run --locked python deploy/grafana/self-obs/gen_dashboard.py "$tmp/dashboard-self-obs.yaml"
    diff -u deploy/grafana/self-obs/dashboard-self-obs.yaml "$tmp/dashboard-self-obs.yaml"
    git diff --exit-code -- deploy/grafana/self-obs/dashboard-self-obs.yaml

# Regenerate the self-observability Grafana dashboard manifest.
[group('gen')]
gen-dashboard mode='locked': (_require-locked-python mode)
    uv run --locked python deploy/grafana/self-obs/gen_dashboard.py

# Compile every package and write the version-stamped service binary.
[group('build')]
build:
    {{ go }} build ./...
    {{ go }} build -ldflags '{{ ldflags }}' -o bin/genai-otel-bridge ./cmd/genai-otel-bridge

# Build the multi-architecture container image without pushing it.
[group('build')]
image tag=image:
    docker buildx build --platform linux/amd64,linux/arm64 --build-arg VERSION={{ git_version }} -t '{{ tag }}' -f Dockerfile .

# Build app and e2e-helper images into the local Docker daemon.
[group('build')]
image-local:
    docker build --build-arg VERSION={{ git_version }} -t {{ image }} -f Dockerfile .
    docker build -t {{ e2e_helper_image }} -f test/e2e/harness/Dockerfile .

# Package the Helm chart into dist.
[group('build')]
helm-package: _tools-helm
    {{ tools_dir }}/helm package deploy/helm -d dist/

# Run the bridge locally against a config file.
[group('dev')]
run config="config.yaml":
    {{ go }} run ./cmd/genai-otel-bridge --config '{{ config }}'

# Create the local k3d e2e cluster and install the chart.
[group('dev')]
k3d-up: _tools-e2e
    IMAGE={{ image }} E2E_HELPER_IMAGE={{ e2e_helper_image }} K3S_IMAGE={{ k3s_image }} bash scripts/k3d-e2e.sh up

# Delete the local k3d e2e cluster.
[group('dev')]
k3d-down: _tools-e2e
    bash scripts/k3d-e2e.sh down

# Symlink repository hooks into .git/hooks.
[group('dev')]
[script('bash')]
install-hooks:
    set -euo pipefail
    mkdir -p .git/hooks
    for h in scripts/git-hooks/*; do
      ln -sf "../../$h" ".git/hooks/$(basename "$h")"
      echo "installed $(basename "$h")"
    done

# Remove reproducible build output and the pinned local toolchain.
[group('dev')]
clean:
    rm -rf bin dist coverage.out {{ tools_dir }}

# Regenerate third-party notices from the shipped binary import graph.
[group('release')]
notices: _tools-licensing
    GO_LICENSES={{ tools_dir }}/go-licenses bash scripts/notices.sh

# Write SPDX and CycloneDX SBOMs for a build artifact.
[group('release')]
[script('bash')]
sbom target="bin/genai-otel-bridge" out_dir="dist/sbom" name="genai-otel-bridge": _tools-sbom build
    set -euo pipefail
    mkdir -p '{{ out_dir }}'
    echo "sbom: scanning {{ target }}"
    {{ tools_dir }}/syft '{{ target }}' -q \
      -o "spdx-json={{ out_dir }}/{{ name }}.spdx.json" \
      -o "cyclonedx-json={{ out_dir }}/{{ name }}.cdx.json"
    echo "sbom: wrote {{ out_dir }}/{{ name }}.spdx.json + {{ out_dir }}/{{ name }}.cdx.json"

# Publish an image and chart to a real registry after confirmation.
[confirm('publish pushes the image and chart to a real registry — continue?')]
[group('release')]
publish: _tools-helm
    HELM={{ tools_dir }}/helm bash scripts/publish.sh

[private]
[script('bash')]
_tools-lint:
    set -euo pipefail
    mkdir -p {{ tools_dir }}
    os="$({{ go }} env GOOS)"; arch="$({{ go }} env GOARCH)"
    version="{{ golangci_lint_version }}"; release_version="${version#v}"
    if ! { test -x {{ tools_dir }}/golangci-lint && {{ tools_dir }}/golangci-lint version --short | grep -Fqx "$release_version"; }; then
      asset="golangci-lint-${release_version}-$os-$arch.tar.gz"
      base="https://github.com/golangci/golangci-lint/releases/download/$version"
      tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
      curl -sSfLo "$tmp/$asset" "$base/$asset"
      curl -sSfLo "$tmp/checksums.txt" "$base/golangci-lint-${release_version}-checksums.txt"
      (cd "$tmp" && grep " ${asset}\$" checksums.txt | sha256sum -c -)
      tar -xzf "$tmp/$asset" -C "$tmp"
      install -m 0755 "$tmp/golangci-lint-${release_version}-$os-$arch/golangci-lint" {{ tools_dir }}/golangci-lint
    fi

[private]
[script('bash')]
_tools: _tools-lint
    set -euo pipefail
    mkdir -p {{ tools_dir }}
    setup_envtest_module_version="$({{ go }} list -m -json sigs.k8s.io/controller-runtime/tools/setup-envtest@{{ setup_envtest_version }} | awk -F '"' '$2 == "Version" { print $4; exit }')"
    if ! { test -x {{ tools_dir }}/setup-envtest && {{ go }} version -m {{ tools_dir }}/setup-envtest | awk '$1 == "mod" { print $3; exit }' | grep -Fqx "$setup_envtest_module_version"; }; then
      GOBIN={{ tools_dir }} {{ go }} install sigs.k8s.io/controller-runtime/tools/setup-envtest@{{ setup_envtest_version }}
    fi

# The standalone release has musl binaries for Alpine; the PyPI package does not.
[positional-arguments]
[private]
[script('bash')]
_ast-grep command:
    set -euo pipefail
    if [[ '{{ os() }}' != linux || "$(ldd --version 2>&1 || true)" != *musl* ]]; then
      if [ "$1" = setup ]; then exec uv sync --locked --group ast-grep; fi
      exec uv run --locked --group ast-grep ast-grep "$1"
    fi
    dest='{{ ast_grep }}'
    if [ ! -x "$dest" ]; then
      case '{{ arch() }}' in
        aarch64) sha=9398d5c057aa9638a67f9fbe75ebe2c68ebce7bce90e65db288e9b11ba6a7b59 ;;
        x86_64) sha=eb8eb81d91cc7a90284068bc69ed0c2427174ba6d3ac60139cf4018d7641e6c6 ;;
        *) printf 'ast-grep: no musl release for %s\n' '{{ arch() }}' >&2; exit 1 ;;
      esac
      mkdir -p '{{ tools_dir }}'
      tmp=$(mktemp -d '{{ tools_dir }}/ast-grep.XXXXXXXX'); trap 'rm -rf "$tmp"' EXIT
      curl -fsSL "https://github.com/ast-grep/ast-grep/releases/download/{{ ast_grep_version }}/app-{{ arch() }}-unknown-linux-musl.zip" -o "$tmp/ast-grep.zip"
      printf '%s  %s\n' "$sha" "$tmp/ast-grep.zip" | sha256sum -c -
      unzip -p "$tmp/ast-grep.zip" ast-grep > "$tmp/ast-grep"
      chmod 0755 "$tmp/ast-grep"
      mv -f "$tmp/ast-grep" "$dest"
    fi
    if [ "$1" = setup ]; then exec uv sync --locked; fi
    "$dest" "$1"

# Keep the explicit `locked` argument accepted by CI and documented recipe calls.
[private]
_require-locked-python mode:
    {{ if mode == 'locked' { ':' } else { 'echo "Python mode must be locked (the default)" >&2; exit 2' } }}

[private]
[script('bash')]
_tools-helm:
    set -euo pipefail
    mkdir -p {{ tools_dir }}
    os="$({{ go }} env GOOS)"; arch="$({{ go }} env GOARCH)"
    # Per-run download directory: concurrent installs on one host must not share file names.
    tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
    if ! { test -x {{ tools_dir }}/helm && {{ tools_dir }}/helm version --short 2>/dev/null | cut -d+ -f1 | grep -Fqx "{{ helm_version }}"; }; then
      tarball="helm-{{ helm_version }}-$os-$arch.tar.gz"
      curl -sSfLo "$tmp/$tarball" "https://get.helm.sh/$tarball"
      curl -sSfLo "$tmp/$tarball.sha256sum" "https://get.helm.sh/$tarball.sha256sum"
      (cd "$tmp" && sha256sum -c "$tarball.sha256sum")
      tar -xzf "$tmp/$tarball" -C "$tmp"
      install -m 0755 "$tmp/$os-$arch/helm" {{ tools_dir }}/helm
    fi
    if ! { test -x {{ tools_dir }}/kubectl && {{ tools_dir }}/kubectl version --client -o json 2>/dev/null | grep -Fq '"gitVersion": "v{{ envtest_k8s_version }}"'; }; then
      curl -sSfLo "$tmp/kubectl-bin" "https://dl.k8s.io/release/v{{ envtest_k8s_version }}/bin/$os/$arch/kubectl"
      curl -sSfLo "$tmp/kubectl-bin.sha256" "https://dl.k8s.io/release/v{{ envtest_k8s_version }}/bin/$os/$arch/kubectl.sha256"
      echo "$(cat "$tmp/kubectl-bin.sha256")  $tmp/kubectl-bin" | sha256sum -c -
      install -m 0755 "$tmp/kubectl-bin" {{ tools_dir }}/kubectl
    fi

[private]
[script('bash')]
_tools-e2e: _tools-helm
    set -euo pipefail
    if ! { test -x {{ tools_dir }}/k3d && {{ tools_dir }}/k3d version 2>/dev/null | awk '$1 == "k3d" && !seen { print $3; seen = 1 }' | grep -Fqx "{{ k3d_version }}"; }; then
      os="$({{ go }} env GOOS)"; arch="$({{ go }} env GOARCH)"
      tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
      curl -sSfLo "$tmp/k3d-checksums.txt" "https://github.com/k3d-io/k3d/releases/download/{{ k3d_version }}/checksums.txt"
      curl -sSfLo "$tmp/k3d-bin" "https://github.com/k3d-io/k3d/releases/download/{{ k3d_version }}/k3d-$os-$arch"
      want="$(grep "k3d-$os-$arch\$" "$tmp/k3d-checksums.txt" | awk '{print $1}')"
      test -n "$want" || { echo "k3d: no checksum entry for $os-$arch in checksums.txt"; exit 1; }
      echo "$want  $tmp/k3d-bin" | sha256sum -c -
      install -m 0755 "$tmp/k3d-bin" {{ tools_dir }}/k3d
    fi

[private]
[script('bash')]
_tools-licensing:
    set -euo pipefail
    mkdir -p {{ tools_dir }}
    version="{{ go_licenses_version }}"
    major="${version#v}"; major="${major%%.*}"
    module="github.com/google/go-licenses"
    if [ "$major" -ge 2 ]; then module="$module/v$major"; fi
    installed_module=""
    installed_version=""
    if { test -x {{ tools_dir }}/go-licenses && {{ tools_dir }}/go-licenses --help >/dev/null 2>&1; }; then
      installed_module="$({{ go }} version -m {{ tools_dir }}/go-licenses | awk '$1 == "path" { print $2; exit }')"
      installed_version="$({{ go }} version -m {{ tools_dir }}/go-licenses | awk '$1 == "mod" { print $3; exit }')"
    fi
    if [ "$installed_module" != "$module" ] || [ "$installed_version" != "$version" ]; then
      GOBIN={{ tools_dir }} {{ go }} install "$module@$version"
    fi

[private]
[script('bash')]
_tools-sbom:
    set -euo pipefail
    mkdir -p {{ tools_dir }}
    if ! { test -x {{ tools_dir }}/syft && {{ go }} version -m {{ tools_dir }}/syft | awk '$1 == "mod" && !seen { print $3; seen = 1 }' | grep -Fqx "{{ syft_version }}"; }; then
      GOBIN={{ tools_dir }} {{ go }} install github.com/anchore/syft/cmd/syft@{{ syft_version }}
    fi

# GitHub issues and the rknightion Project; maintainers only (needs the tracker tools and credentials)
[group('tracker')]
[positional-arguments]
tracker *args:
    #!/usr/bin/env bash
    set -euo pipefail
    export TRACKER_REPO=rknightion/genai-otel-bridge TRACKER_PROJECT_OWNER=rknightion TRACKER_PROJECT=7
    export TRACKER_ISSUE_IDENTITY=app TRACKER_PROJECT_IDENTITY=user
    exec tracker-with-token "$@"

# print the issue a legacy board id (GOB-0001) became
[group('tracker')]
issue id:
    TRACKER_REPO=rknightion/genai-otel-bridge tracker legacy {{ quote(id) }}

# Compile the module's packages so CI can save its build cache when the tests are skipped.
[group('build')]
warm-cache:
    {{ go }} build ./...

# Compile the packages under the race detector so CI can save the race build cache when the tests are skipped.
[group('build')]
warm-race-cache:
    CGO_ENABLED=1 {{ go }} build -race ./...
