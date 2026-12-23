# internal/selfobs

Own metrics, health, profiling and tracing via the OTel-Go SDK (self plane only).
Decoupled from `config`, `httpx`, `emit`, `source`, `schedule` (`depguard`-enforced); `main.go` maps
config into selfobs structs and `internal/app` wires observers.

## Identity & cardinality

- `ServiceNamespace` appends `-meta` (`config.SelfNamespaceSuffix`) so self series never mix with
  product series; `service.instance.id = POD_NAME`.
- Config `endpoint` is the base URL; `/v1/metrics` and `/v1/traces` append internally (matching product
  OTLP). Traces share the same endpoint/creds.
- **`status_class` is `2xx`..`5xx` or `error`**, never raw codes or paths. Request totals/ratios come
  from `histogram_count(rate(...))` (no separate request counter).
- Every metric about one collector (a loop) carries `source` + `io.m7kni.exporter.collector.name`
  (`internal/loopid.ID`); hook counters keep bare `Key().Loop`. Spans and logs still say `loop`. The
  `io.m7kni.exporter.*` names come from the shared registry, and `TestInstrumentsMatchTelemetryRegistry`
  compares the registry with the instruments.
  `(*Metrics).With(tenant, pipeline)` appends pipeline labels when non-empty (`With("", "")` preserves
  legacy series; `leader` and memory gauges are never labelled).
- `TenantBlocked` (`genai_otel_bridge_tenant_blocked`) carries `{tenant, reason}` only (never `pipeline`).
- Count selected metadata bytes and omitted fields per processed log chunk, including replays. Keep
  omission reasons bounded, separate from export failures. Never label a series with request keys or values.

## Traps & gates

- **Schemaless resource (AR-C5):** use `resource.NewSchemaless()` (`forbidigo` bans `resource.Default`/`Merge`,
  which hit `ErrSchemaURLConflict`).
- **`signals.go` parity gate:** `TestSelfObsSignalsParity` keeps `signals.go`, `metrics.go` and
  `docs/telemetry.md` (`just gen`) in lockstep.
- **1DPM clamp:** explicit `emit.self.metric_interval` clamps up to `60s/max_dpm`; unset stays flat 60s
  so raising `governance.max_dpm` never multiplies self-plane DPM.
- **Health:** `/readyz` 503 until `MarkReady()`. `/healthz` is 200 for standbys and for leaders with a
  fresh `Beat()` (tick attempt, so retry backoff stays healthy).
- **Profiling:** pull mode uses a private mux on `:6060` (never `DefaultServeMux`; mutex/block rates
  unset); push mode sends H4 tags via `pyroscope.Start`. Failure is fatal; disabled is a no-op.
- **Tracing:** `AlwaysSample` (opt-in, low volume: ~1 trace/tick).
- **Seeded alert series (#499, #517):** `SeedLoop` and `SeedScope` zero-initialise `increase()`-alerted
  series at startup; `TestSeeded*MatchBundledAlertRules` keeps them aligned with `deploy/grafana/self-obs`.
- **Self-logs** go to stdout (`internal/logging`), never OTLP.
