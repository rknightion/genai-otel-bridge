# internal/config

Config schema (`config.go`), `${ENV}` / `file:` secret substitution, validation and generators.

## Versioned configuration

- Use `app.LoadConfig` or `app.LoadConfigBytes` at service entry points. They translate version 2
  before the existing loader resolves references. Keep vendor fields in the provider catalogue.
- Run `just gen` after catalogue edits. Both `config.schema.json` and the Helm values schema
  come from that catalogue. Keep migration offline and compare loaded settings as well as routing.

## Generated artifacts (never hand-edit)

`just gen` renders `deploy/helm/values.yaml` (`config:` + commented source examples) and
`deploy/ecs/terraform/config.example.yaml` (`helmgen.ECSProfile`); drift fails `Test*UpToDate`.

- Every scalar leaf needs a `helm:"..."` tag (`env=`, `default=`, `omit`, `key=`, `instance`); untagged
  scalar leaves error at generate. `helmgen` does not import `config` (`depguard`-enforced);
  `TestECSProfileDefaultsMatchLoad` ties ECS profile strings to `Load` constants.
- **Commented example blocks must neutralise `${VAR}` to `<VAR>` (`neutralizeEnvRefs`)**:
  `injectEnvPlaceholders` scans raw YAML text before parsing, so a live `${VAR}` inside a `#` comment
  would require that env var at startup.

- Every unversioned key has a row in `docs/config-reference.md`, in a table headed `Setting`. CI compares
  the page with `go run ./internal/config/listsettings` in both directions. A new map in `Config` needs a
  key name in that command.

## Secret substitution

`${VAR}` and `file:/path` refs become YAML-safe placeholders pre-parse and write into
`yaml.Node.Value` post-parse (`KnownFields(true)`, strings only: bool/number refs type-error; empty
`file:` is fatal; `first-7-bytes...` yaml.v3 error snippets are redacted).

## Validation & defaults traps

- `selfobs.profiling.pull.addr` is `helm:"omit"` (`Load` supplies `:6060`; a chart default breaks
  `mode: push` cross-check #382).
- Endpoint checks match loopback hostnames exactly (not by prefix). `allow_insecure` permits cleartext
  only when **token-less** (empty `instance_id`/`token`) and **private** (RFC-1918/loopback/link-local
  IP or DNS name). Same rule on `http.allow_private` for sources.
- `emit.telemetry.metric_interval` is rejected outright (dead knob). `emit.self.metric_interval`
  must be >= `60s / max_dpm`.
- Forbidden HA combos: `checkpoint=file` + `coordinator=lease`; `coordinator=dynamodb` requires
  `checkpoint=dynamodb`. `source_instance` forbids `/` (`CheckpointKey` delimiter). `queue.emit_workers`
  must be 1. `bootstrap_lookback <= max_backfill`.
- Defaults in `Load`: `max_dpm` 1 (0 would suppress all emits), `per_metric_cardinality_budget` 10000
  (0 is unlimited in `Guard`), `max_stream_label_keys` 15 (shares Loki stream budget with Alloy
  enrichment), `max_batches` 256 (compat only; single-flight buffers <=1), `max_batch_bytes` 1 MiB
  (0 disables proactive split).
- `max_backfill` (90m, sized to Mimir 2h OOO window) and `bootstrap_lookback` (50m) are chart defaults
  only; time-bucketed sources reject 0 at construction. Unrelated to the 55m `maxWindow` clamp.

## Tenant shape & other keys

- Empty `tenants: {}` / `defaults: {}` counts as legacy. Key paths are a published G8 golden contract
  (`TestTenantConfigKeyPathsGolden`, vendor-neutrality G9).
- **No `${VAR}` / `file:` refs or complex YAML keys under `tenants` / `defaults`**, and no alias to
  a mapping/list key anywhere (`rejectComplexKeys` / `rejectTenantRefs`). Secret file names are bare
  elements (no `/`, `.`, `..`).
- `SourceConfig.Scope` is `yaml:"-"` (plan-filled only, rejected in YAML).
- Keep `ScopeOwnershipKey` consistent between validation and resolution. Reject surrounding
  whitespace and preserve literal scope values for requests and job checks.
- Use `LoopOverride.Apply` for both validation and resolution. A nil `Enabled` inherits, `false`
  disables, and an empty setting replaces the inherited string. Validate enabled merged loops
  even when the shared loop is disabled.
- `governance.allow_label_keys`: GS1 limitation (a label still lands as Loki structured metadata unless
  promoted on the Grafana OTel gateway).
