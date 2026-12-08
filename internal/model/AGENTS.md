# internal/model

Vendor-neutral seam between sources and the emitter (`internal/archtest` pins exported shapes).

- `Sample.Kind` is `Gauge` in v1; `Temporality` exists so the emitter can reject `Delta`.
- `Sample.Unit` is empty in v1 (units live in `Name`); setting it later splits series.
- `Sample.Timestamp` is UTC: bucket-END for bucketed loops, `now.Truncate(1m)` for snapshot loops.
- `LogRecord.Body` stays empty (FR10). `IndexedAttributes` map to OTLP resource attrs (guard-policed,
  low-cardinality); `RecordAttributes` map to non-indexed log attrs.
- `LogRecord.TraceID` (16 bytes) is correlation-id passthrough, never span synthesis.
- `CheckpointKey.String()` format is fixed: `instance/loop/fingerprint` (`Fingerprint` sorts
  `seriesNames`, 16-hex SHA256; adding/removing a series bootstraps a fresh checkpoint).
- `Watermark`: monotonic `Time` (equal `Time` + changed `Cursor` advances), empty `Batch` leaves it
  unchanged until settled.
