# internal/app

Composition root: wiring only, no business logic. Does not import `internal/selfobs`
(`depguard`-enforced); `*selfobs.Metrics` satisfies `PipelineTelemetry` (and optional `SeedLoop` /
`SeedScope`).

## Build order (three passes)

`Prepare(cfg)` registers sources, validates config and resolves `tenancy.Plan`; `BuildFromPlan`
assembles the runtime from that plan (with `cfg` supplying only install-wide `governance`/`queue`):

1. **Pre-check:** reject any content-floor key (`source.IsContentFloorKey`) in
   `governance.allow_label_keys` or `settings.extra_indexed_fields` fail-fast before building sources.
2. **Pass 1 (secrets & per-row sources):** `readPlanSecrets` reads secret files (`AuthValueFile`,
   `TokenFile`) onto row copies and blocks any tenant with an unreadable secret or cross-tenant
   duplicate API key fingerprint (`OnTenantBlocked`; never logs values/fingerprints). Per built row:
   build `source.Deps`, source + loops, reconcile enabled loop names against built loops, attach
   `ScopeGate` (rejects `scope-match` loop name; fails if scoped source lacks `ScopeAsserter`),
   require each tenant `IndexedKeyDeclarer` to implement `ScopedLogLoop` and bind the row's exact
   scope independently of the analytics gate. Reject log field collisions with the pipeline's
   resource identity after label normalisation. Check the Loki
   stream-label budget (`len(pipelineIdentity(row)) + len(IndexedKeys()) <= max_stream_label_keys`,
   re-defaulted at point of use because struct-built test configs bypass `config.Load`). Loops are
   built **before** guards so per-loop denylists key by `CheckpointKey.String()`.
3. **Pass 2 (per stack+identity group):** `source.ValidateOwnership` per group (different stacks or
   identities may share metric names) and one `*source.Guard` per group.
4. **Pass 3 (per row):** one emitter (`pipelineIdentity` stamps `genai_otel_bridge.pipeline` in tenant
   shape), one `LoopRunner`/`LoopSpec` per loop, `ha.coordinator=none` epoch auto-heal
   (`NoopWithEpoch`), and `SeedLoop` / `SeedScope` startup zero-seeding.

## Guard & runtime invariants

- **Guard composition:** `AllowLabelKeys` = unconditional union of every registered vendor's
  `AllowedLabelKeys()` + `governance.allow_label_keys` + group's `extra_indexed_fields`
  (auto-allow-listed so promoted attrs aren't dropped). `DenyFieldKeys` = floor + entire gray
  backstop (metrics fallback). `DenyFieldKeysByLoop` releases gray fields (`extra_record_fields` |
  `extra_indexed_fields` | `metadata_record_fields`) **only** on `IndexedKeyDeclarer` loops; floor
  keys stay denied regardless.
- Key `MetadataByLoop` by the complete checkpoint key. Only the declaring loop may promote
  prefixed metadata. Keep counts and selected bytes on the pipeline's own telemetry.
- **Run:** health-server bind failure aborts `runCtx` synchronously; `coord.Run` logs `leader elected`
  with `plan_hash` + `plan_rows` on entry.

## Tests

- `-tags acceptance` runs against a Mimir-model recorder (400s on value-divergent re-emits).
- Cross-tenant release gate: `CGO_ENABLED=1 go test -race -tags acceptance ./internal/app/ -run TestCrossTenant`
  (`crosstenant_gate_test.go`).
- `tenant_golden_test.go` pins tenant checkpoint keys, `testdata/tenant-payload.bin` and self-metric
  label sets as migration contracts; `isolation_test.go` tests per-pipeline fault isolation in both
  first and last plan positions.
