# internal/checkpoint

Durable watermark store (`file/` dev, `configmap/` k8s prod, `dynamodb/` ECS).

## Write fence

Single-emit relies on three parts together: `CheckMonotonic`, scheduler `leaderCtx` re-check before
Emit/Save, and context cancellation aborting in-flight work. Never weaken one.

- `CheckMonotonic` allows equal `Time` only when `Cursor` changed (required by stateful `logs_export`
  and `runs` loops).
- `CheckEncodable` rejects `Time` outside years [1, 9999] before save (avoids unparseable poison
  watermarks; zero `Watermark` is year 1 and valid).

## Backends

- `file/`: per-pod only (config forbids `file` + `lease`); atomic temp-then-rename under mutex.
  `New(path, false)` fails on corrupt YAML; absent key returns zero `Watermark{}`.
- `configmap/`: single ConfigMap, mutex-serialised RMW with 409 `resourceVersion` retry (5x). Corrupt
  values fail `Load` and refuse `Save`. Sanitised keys carry a 12-char SHA256 suffix; 900 KiB cap.
  Needs `configmaps` create/get/update (`deploy/helm/templates/rbac.yaml`).
- `dynamodb/`: conditional `PutItem` on numeric `version` (`attribute_not_exists(version)` upgrades
  legacy items without `version`; non-numeric `version` errors). Needs `dynamodb:GetItem`/`PutItem`
  (`deploy/ecs/terraform/README.md`).
