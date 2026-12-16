# internal/source

Pluggable vendor seam (`Source`, `Loop` pinned by `internal/archtest`), registry, scope gate and
governance guard. Isolated from runtime packages (`depguard`-enforced).

## Source & ownership contracts

- New vendors live in `internal/source/<vendor>/` with `New(config.SourceConfig, source.Deps)` and
  `Register(*source.Registry)` wired in `internal/app`. Fail fast on unknown graphs/options; duplicate
  `Registry.Register` panics (#133).
- **Every loop must implement `SeriesDeclarer`** (#63; logs-only loops return an empty slice). Logs
  loops promoting `IndexedAttributes` implement `IndexedKeyDeclarer` for startup Loki label-budget
  checks.
- `ScopedLogLoop` binds exports to the target scope. `MetadataDeclarer` lets the guard
  recheck prefixed metadata names and permit only that loop's declared resource promotions.
  The optional `Deps.OnMetadata` callback records selected bytes and bounded omissions.
- `ValidateOwnership` normalises names via `NormalizeSeriesName` (dots to `_`, lowercase), and does
  not yet model unit-suffix/`_total` transforms (extend if unit-suffixed/counter series are added).
- Sentinel errors: `ErrQuotaExceeded`, `ErrGranularityUnexpected`, `ErrAuth` (`source.WrapAuth`,
  `source.IsAuthStatus` for 401/403).

## Scope gate (`scope.go`)

`ScopeGate` wraps optional `source.ScopeAsserter` (`*source.AuthError` on 401/403 without calling
`Deps.OnAuthError`):

- Mutex-serialised assertions: 10m re-assert after match; 1m retry when unverified/mismatched/errored;
  grace of 2 intervals after last match before failing ticks (401/403 inside grace returns
  `ScopeProceed` with error). Only `ScopeMatched` clears a mismatch.
- `Elected` reads remembered match at `<sourceInstance>/scope-match/v1` (`scope-match` loop name is
  reserved) matching `ScopeMatchDigest(KeyFingerprint(key), name, id)`. Never log fingerprints/digests.
- `ScopeMatchStore` writes bump `Time` above stored frontier to survive backward clock skew on
  failover; failed writes re-read and retry once above stored time so `ScopeMismatch` clears
  immediately.

## Guard (`guard.go`) & content floor (`content.go`)

- One `*Guard` per stack+identity group (`seen` map mutex-protected). Empty `AllowLabelKeys` denies
  all labels/indexed attrs; `Sanitize` drops+counts without erroring.
- **`PerSeriesBudget` counts ACTIVE label sets** (`seenIdleWindow` 1h, amortised O(budget) sweep only
  when full and expired). Budget `0` means UNLIMITED inside `Guard` (`config.Load` defaults 10000).
  OTel SDK cardinality limits do not cover the product plane (hand-encoded OTLP).
- Future overflow policy: collapse additive series to `otel.metric.overflow=true`; keep drop+counter
  for quantile/latency gauges.
- **`content.go` owns `AbsoluteNeverDenyKeys()` and `IsContentFloorKey`**: always match via
  `IsContentFloorKey` (covers `gen_ai` content-namespace prefixes like `gen_ai.prompt.0.content`
  without over-blocking `gen_ai.request.*`/`gen_ai.usage.*`).
- `Deps`: zero value is no-op; add future cross-cutting hooks here (`capability.go` closed enums).
