# internal/tenancy

Resolves loaded config into a `Plan` (imports `internal/config` only, `depguard`-enforced).
`Row`, `Plan`, `Resolve`, `StackKey`, `PipelineID`, `SourceInstance`, `PipelineAttribute`, `SecretReader`
and `DirSecretReader` are depended-on seams (do not widen `Plan` without a design change).

## Shapes & rules

- **Legacy (`TenantShape` false):** one row per enabled `sources` entry; `SourceInstance` is operator-set.
  Warns when a legacy `source_instance` starts with `mt.` (tenant-shape prefix collision hazard).
- **Tenant (`len(cfg.Tenants) > 0`):** sorted by `(tenant, target)`; `Pipeline` = `<tenant>.<target>`,
  `SourceInstance` = `mt.<tenant>.<target>`; deep-copies loop maps/slices per row; keeps secret file
  names only (`AuthValueFile`, `TokenFile`).
- Apply each tenant's overrides to every target of the matching source type with
  `config.LoopOverride.Apply`. Keep scope, identity, credentials and destination outside overrides.
- **Resolve rules (`errors.Join`):** target's destination exists on same tenant; no two tenants share
  a `StackKey`; no two targets of one tenant share `(StackKey, identity)`; no target sends to the
  self-telemetry stack with self identity. Compare scope names and IDs across tenants using
  `config.ScopeOwnershipKey` as in `config.Validate`. Retain the literal values on each row.

## Table, hash & SecretReader

- `Table()` never prints secrets or URL userinfo/query/fragment (`TestTableNeverPrintsSecrets`).
  Empty = `-`; control/quote/whitespace values are Go-quoted.
- `Hash()` (SHA-256 of `Table()`) is version-local for comparing `-validate-config` against leader logs.
- `DirSecretReader` reads `<root>/<tenant>/<file>`, follows Secret-volume symlinks, trims whitespace,
  caps at 64 KiB, rejects non-bare path elements/empty values, and returns `tenant "<t>": secret file "<f>": <cause>`
  with no secret value or filesystem path.
- `StackKey(endpoint, instanceID)`: lowercases scheme+host, trims trailing slashes, preserves path case.
  Compare only; never log.
