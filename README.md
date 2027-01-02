# genai-otel-bridge - OpenTelemetry exporter for Portkey and LangSmith

[![Docs](https://img.shields.io/badge/docs-m7kni.io-003f40)](https://m7kni.io/genai-otel-bridge/)
[![CI](https://github.com/rknightion/genai-otel-bridge/actions/workflows/ci.yml/badge.svg)](https://github.com/rknightion/genai-otel-bridge/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/rknightion/genai-otel-bridge)](https://github.com/rknightion/genai-otel-bridge/releases)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/rknightion/genai-otel-bridge/badge)](https://scorecard.dev/viewer/?uri=github.com/rknightion/genai-otel-bridge)
[![Licence](https://img.shields.io/github/license/rknightion/genai-otel-bridge)](./LICENSE)

Export **Portkey** and **LangSmith** LLM telemetry as **OpenTelemetry metrics and logs** over
OTLP/HTTP to Grafana Cloud or any OTLP collector. `genai-otel-bridge` is a vendor-neutral Go
service built for the production observability critical path: leader-elected, single-emit,
self-observing, and resilient to downstream slowness.

The bridge collects **operational telemetry without capturing prompts or response bodies** -
request volume, token usage, cost, latency, error rates, evaluation statistics, and a bounded
request/run index. It complements in-app OpenTelemetry GenAI tracing rather than replacing it
([why this bridge](./docs/comparison.md)).

## Architecture

```mermaid
flowchart LR
    PK["Portkey API (analytics, groups, logs export)"] --> SRC
    LS["LangSmith API (sessions, eval stats, run index)"] --> SRC

    subgraph BRIDGE["genai-otel-bridge (active leader + hot standbys)"]
        SRC["Source loops (bounded window pull)"] --> GUARD["Guard and denylist (no prompts, label allow-list)"]
        GUARD --> SCHED["Scheduler and queue (emit-once after settle)"]
        SCHED --> EMIT["Deterministic OTLP/HTTP emitter"]
    end

    HA["HA state (K8s Lease + ConfigMap or DynamoDB)"] <--> SCHED
    EMIT -->|"OTLP metrics and logs"| SINK["Grafana Cloud (Mimir and Loki) or any OTLP collector"]
```

## Capabilities at a glance

| Area | What it provides | Reference |
| --- | --- | --- |
| Sources | **Portkey** (analytics, grouped metrics, request logs) and **LangSmith** (project stats, eval-score facets, content-free run index) | [Portkey](./docs/portkey.md), [LangSmith](./docs/langsmith.md) |
| Content governance | Never requests prompts or completions; enforces default-deny label allow-lists, cardinality budgets, and outbound field denylists | [Content governance](./docs/governance.md) |
| High availability | Single active leader with hot standbys, emit-once-after-settle, deterministic OTLP encoding, and epoch-fenced checkpoints (Kubernetes Lease + ConfigMap, or AWS DynamoDB) | [High availability](./docs/high-availability.md) |
| Multi-tenancy | One deployment serving multiple teams with per-tenant secrets, workspace scope verification, and independent OTLP destinations | [Multi-tenancy](./docs/multi-tenancy.md) |
| Deployment and operations | Signed multi-arch GHCR image (`amd64`/`arm64`), OCI Helm chart, AWS ECS Fargate Terraform module, and Grafana dashboards and alert rules | [Installation](./docs/installation.md), [ECS Terraform](./deploy/ecs/terraform/README.md), [Grafana assets](./deploy/grafana/README.md) |

## Quickstart

### Deploy on Kubernetes (Helm)

Create a [Kubernetes Secret](./docs/installation.md#1-create-the-secret) for the values
file's environment references before installing. For a new Portkey deployment, start from a
[Portkey values example](./docs/installation.md#portkey-values) and choose the collections
to enable. For LangSmith, follow the [LangSmith source guide](./docs/langsmith.md).

Install from the published OCI chart on GHCR (tags omit the leading `v`, e.g. `8.0.11`): <!-- x-release-please-version -->

<!-- x-release-please-start-version -->
```bash
helm install genai-otel-bridge oci://ghcr.io/rknightion/charts/genai-otel-bridge \
  --version 8.0.11 \
  -f my-values.yaml
```
<!-- x-release-please-end -->

Or install from a local checkout:

```bash
helm install genai-otel-bridge ./deploy/helm -f my-values.yaml
```

See [`deploy/helm/values.yaml`](./deploy/helm/values.yaml) - every source and loop knob is surfaced
there at its default with an inline comment. For AWS ECS (Fargate or EC2 with DynamoDB HA), see the
[ECS Terraform module](./deploy/ecs/terraform/README.md).

### Run locally from source

Write a config file (`config.yaml`). Secrets are resolved from `${ENV}` / `file:/path` refs at load
time, so no credentials live in the file:

```yaml
emit:
  telemetry:
    otlp:
      endpoint: ${GC_OTLP_ENDPOINT}      # an OTLP/HTTP endpoint (Grafana Cloud or a local collector)
      instance_id: ${GC_INSTANCE_ID}
      token: ${GC_OTLP_TOKEN}
identity:
  service_namespace: genai-otel-bridge
  deployment_environment: ${ENV}
ha:
  coordinator: none                       # one local process; the Helm chart uses lease + configmap
  checkpoint: file
queue:
  emit_workers: 1
sources:
  - type: portkey
    enabled: true
    base_url: https://api.portkey.ai/v1
    source_instance: portkey-${ENV}
    auth: { header: x-portkey-api-key, value: ${PORTKEY_API_KEY} }
    loops:
      analytics:
        enabled: true
        cadence: 60s
        window: 50m
        bucket_settle: 10m
        bootstrap_lookback: 50m
        max_backfill: 90m
        metric_prefix: portkey_api
        graphs: [requests, cost, tokens, latency, errors]
```

Build and run:

```bash
just build
GC_OTLP_ENDPOINT=... GC_INSTANCE_ID=... GC_OTLP_TOKEN=... ENV=dev PORTKEY_API_KEY=... \
  bin/genai-otel-bridge --config config.yaml --checkpoint-file ./checkpoints.yaml
```

## Configure Portkey

The bridge never requests prompt or response bodies. It filters top-level fields and checks
derived metadata names again before emission. Producers must keep request metadata operational.

**Portkey upgrade.** Enabled log exports request the full metadata column by default.
Use `metadata_mode: "named"` to filter it locally or `"off"` to skip the column.
[Log searches, indexed labels and group metrics](./docs/portkey.md#request-metadata) are
independent. Each [tenant](./docs/multi-tenancy.md) can override shared settings. Tenant log
exports verify the workspace on the export job before downloading it.

For a new installation, use [Portkey configuration v2](./docs/portkey-configuration.md)
or choose a [complete Helm example](./deploy/helm/examples/). For an existing Portkey
installation, run the [checked migration](./docs/portkey-configuration.md#upgrade-an-existing-installation)
to keep your checkpoint identities. Unversioned and mixed-provider files keep working.

```bash
bin/genai-otel-bridge config example --source portkey > portkey.yaml
bin/genai-otel-bridge config validate portkey.yaml
bin/genai-otel-bridge config explain portkey.yaml
```

The generated starter enables analytics and logs. Replace example values and review
the selected metadata before deploying it.

## Multi-tenancy

One install can serve several teams (tenants), each sent to its own Grafana Cloud stack with its own
credentials and identity. A config with a `tenants` map has the tenant shape: each tenant names its
destinations and its targets (one source API key and one workspace scope per target), its secrets are
files in a per-tenant Secret, and self-telemetry goes to `emit.self` only. It needs the Helm chart's
lease and ConfigMap backends. Run `genai-otel-bridge -validate-config -config <file>` to print the
plan, one row per target with the stack it is sent to. The guide, with a worked config and the
conversion of an existing install, is [docs/multi-tenancy.md](./docs/multi-tenancy.md); the chart
example is [`deploy/helm/examples/tenants-values.yaml`](./deploy/helm/examples/tenants-values.yaml).

## Status

Feature-complete across both source vendors (Portkey, LangSmith) and both telemetry planes
(metrics + logs), and green. Includes: the composition root + binary, leader-elected single-emit
HA, monotonic/epoch-fenced checkpointing, the deterministic OTLP exporter, self-observability,
acceptance tests (failover / outage / soak gates), a hardened Helm chart, configurable content
governance, and durability tuning for the Grafana Cloud accept windows. The design was settled
through independent adversarial reviews before code.

See [`followup.md`](./followup.md) for deferred/future work.

## Build & test

```bash
just check    # fmt + build + vet + lint + gen + tests + hygiene — the green bar before any commit
just build    # -> bin/genai-otel-bridge (version stamped via git describe)
just test     # Go unit tests and Python helper checks
just lint     # Go and Python lint
```

The development gate requires Go 1.27+ and [uv](https://docs.astral.sh/uv/). `just setup` syncs the
locked helper project on Python 3.15 and installs pinned ast-grep. On musl Linux, it uses the
checksum-pinned standalone binary because the Python package has no musl wheel. Generation and
Helm checks use the same locked Python environment whether run directly or through `just check`.
The explicit `locked` argument still works. The `ambient` mode and `PYYAML_VERSION` override are
no longer supported; `uv.lock` pins the helper dependencies.

The extensionless `.github/privacy/sweep` is hub-owned and runs in its own CI job, outside the
helper project's Ruff and ty checks. Checkov stays isolated under `pipx` because it checks Terraform,
not the Python helpers. Acceptance gates: `just test-acceptance`.

## Documentation

- **[User documentation](https://m7kni.io/genai-otel-bridge/)** — install, configure, the telemetry
  catalogue, operations + runbooks. The pages below are the maintainer-facing design docs.
- **[ARCHITECTURE.md](./ARCHITECTURE.md)** — the durable design: components, interfaces,
  data flow, HA, emit model, configuration, and the decision ledger.
- **[docs/DESIGN.md](./docs/DESIGN.md)** — the detailed, build-facing design spec: scope, concrete
  contracts/schemas, failure handling (F1–F47), test plan, and review dispositions.
- **[docs/designs/multi-tenancy.md](./docs/designs/multi-tenancy.md)** - the design for serving many
  teams from one install: the tenant config shape, pipeline isolation, the scope assertion and the
  order of work.
- **[followup.md](./followup.md)** — deferred/future topics + the **out-of-scope-until-shape-known**
  register (data-sensitivity governance, emit backends, vendor SDKs, deployment modes, future sources).

## Principles (one line each)

- **Decoupled** — no customer-, vendor-deployment-, or domain-specific knowledge in core; everything is config.
- **OTLP-native** — one transport for metrics and logs; direct to Grafana Cloud or via a local collector.
- **Modular** — sources are self-contained packages behind a common interface; adding one touches only its package.
- **Operationally honest** — a polling gap is always an alertable signal, never silent.

## License

`genai-otel-bridge` is licensed under the Apache License 2.0 (`Apache-2.0`).
See [LICENSE](./LICENSE) and [LICENSING.md](./LICENSING.md). Every Go source file carries an
`SPDX-License-Identifier: Apache-2.0` header.
