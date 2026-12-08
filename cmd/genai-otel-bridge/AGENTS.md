# cmd/genai-otel-bridge

Binary entrypoint: flag parsing, `GOMEMLIMIT`, config load, real HA/OTLP/selfobs wiring, SIGTERM.
Business logic lives in `internal/app`.

## Entry modes & ordering

- Four alternate entry flags (`-version`, `-validate-config`, `-cleanup`, `-healthcheck`) branch
  **before** config/wiring so they need no credentials or reachable backend.
- `-validate-config` runs `app.ValidateConfigFile` with placeholder secrets (does not cover inline
  `GENAI_OTEL_BRIDGE_CONFIG`; duplicate keys and unreadable secret files fail only at pod start).
- `-cleanup` (`post-delete` hook) deletes `leaseName` and `checkpointCMName`, which **must match
  chart RBAC `resourceNames`**. `-cleanup-retain-checkpoint` keeps both (the Lease holds the epoch
  fence).
- On ECS, `-identity` falls back to Task ARN via `$ECS_CONTAINER_METADATA_URI_V4/task` (`ecs.go`).

## Lifecycle invariants

- `selfobs.SetMemoryLimit(0.9, *memLimit)` runs **before** config load.
- `app.Prepare(cfg)` validates and resolves `plan` before `config loaded` and before any exporter
  starts (`newSelfProvider` re-validates so cleartext creds never export). Tenant-shape configs
  require `emit.self` (no fallback to product destinations).
- Leadership loss re-campaigns in-process; `app.Run` exits only on root ctx cancel or construction error.
- `tenantSecretsRoot` (`/var/run/secrets/genai-otel-bridge/tenants`) must match the chart Secret mount.
- `livenessThreshold` = `max(schedule.DegradedBackoff, slowest enabled loop cadence) + emitRetryBudget(2m) + livenessMargin(4m)`.
- `GENAI_OTEL_BRIDGE_REPLICAS` > 1 with `ha.coordinator=none` fails fast (defence-in-depth with chart).
- Keep importing `internal/version` in `main.go` so the linker preserves `-X .../version.Version=`
  (observed via `-version`, `config loaded` log, and self-trace `service.version`).
