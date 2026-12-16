# genai-otel-bridge

[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/rknightion/genai-otel-bridge/badge)](https://scorecard.dev/viewer/?uri=github.com/rknightion/genai-otel-bridge)

**Turn Portkey and LangSmith LLM traffic into OpenTelemetry metrics and logs.** A generic,
vendor-neutral integrator that pulls **operational telemetry** from AI-platform APIs and emits
it to Grafana Cloud (or any OTLP endpoint) as **metrics and logs**.

It targets two categories of source:

- **LLM gateways** (e.g. Portkey) — request/cost/token/latency/error analytics and request logs.
- **LLM evaluation / observability platforms** (e.g. LangSmith) — project stats, eval-score
  facets, and a content-free run index.

`genai-otel-bridge` polls each source's API on a cadence, derives a vendor-neutral set of metrics and
log records, and pushes them via OTLP/HTTP. It is designed to sit on the critical
observability path for production workloads: it is highly-available (leader-elected,
single-emit), self-observing, and resilient to downstream slowness.

The bridge never requests prompt or response bodies. It filters top-level fields and checks
derived metadata names again before emission. Producers must keep request metadata operational.

**Portkey upgrade.** Enabled log exports now include eligible scalar request metadata by
default. Use `metadata_mode: "named"` to retain explicit selection or `"off"` to opt out.
[Log searches, indexed labels and group metrics](./docs/portkey.md#request-metadata) are
independent. Each [tenant](./docs/multi-tenancy.md) can override shared settings. Tenant log
exports verify the workspace on the export job before downloading it.

## Configure Portkey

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

## Quickstart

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

Or deploy to Kubernetes with the bundled chart (leader-elected HA, ConfigMap checkpoint store):

```bash
helm install genai-otel-bridge ./deploy/helm -f my-values.yaml
```

See [`deploy/helm/values.yaml`](./deploy/helm/values.yaml) — every source/loop knob is surfaced there
at its default with a comment.

## Status

Feature-complete across both source vendors (Portkey, LangSmith) and both telemetry planes
(metrics + logs), and green. Includes: the composition root + binary, leader-elected single-emit
HA, monotonic/epoch-fenced checkpointing, the deterministic OTLP exporter, self-observability,
acceptance tests (failover / outage / soak gates), a hardened Helm chart, configurable content
governance, and durability tuning for the Grafana Cloud accept windows. The design was settled
through independent adversarial reviews before code.

See [`followup.md`](./followup.md) for deferred/future work.

## Multi-tenancy

One install can serve several teams (tenants), each sent to its own Grafana Cloud stack with its own
credentials and identity. A config with a `tenants` map has the tenant shape: each tenant names its
destinations and its targets (one source API key and one workspace scope per target), its secrets are
files in a per-tenant Secret, and self-telemetry goes to `emit.self` only. It needs the Helm chart's
lease and ConfigMap backends. Run `genai-otel-bridge -validate-config -config <file>` to print the
plan, one row per target with the stack it is sent to. The guide, with a worked config and the
conversion of an existing install, is [docs/multi-tenancy.md](./docs/multi-tenancy.md); the chart
example is [`deploy/helm/examples/tenants-values.yaml`](./deploy/helm/examples/tenants-values.yaml).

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
