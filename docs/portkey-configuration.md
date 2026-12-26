---
kind: guide
reader: operator
---

# Portkey configuration v2

Use a single YAML document to choose which Portkey workspaces to collect, which fields to
search in Loki and which dimensions to use for metrics. The binary accepts this document
from a file or `GENAI_OTEL_BRIDGE_CONFIG`. Helm accepts it under `configV2`.

## Upgrade an existing installation

Unversioned configuration still works. Keep it for LangSmith or a mix of providers.
For a Portkey installation, start with the **actual bridge configuration**. For Helm,
[extract the mounted document](installation.md#portkey-values) from the existing release's
rendered ConfigMap. The migration command takes the contents of `config.yaml`, not a
Helm values file or a Kubernetes manifest.

Keep the original file for rollback. Use a separate output path. Shell redirection
truncates its destination even if migration fails.

```bash
bin/genai-otel-bridge config validate current.yaml
bin/genai-otel-bridge config migrate current.yaml > candidate.yaml &&
  bin/genai-otel-bridge config validate candidate.yaml &&
  bin/genai-otel-bridge config explain candidate.yaml
```

Migration checks both documents through offline startup with a distinct stand-in for
each reference. It compares the loaded settings, including enabled collections, timers,
filters, destinations and checkpoint inputs. It preserves `${ENV}` and `file:` references
without fetching their values. Native lists remove spaces around CSV separators.
The plan hash alone would miss changes to settings. Comments and formatting are discarded.

If conversion fails, keep using the original. Put inline credentials in secret references,
expand YAML anchors, quote string IDs and remove unsupported or misspelt settings. Use
`config validate` to check the input separately. Migration writes no YAML on failure.
A successful conversion cannot establish that the credentials work or the destination
accepts the data.

Migration assigns ordered map keys such as `source-000001` and retains each
`source_instance` explicitly. Keep that value, the variables it references and the tenant
and target names stable. Changing the effective instance starts a new checkpoint and
can replay data. A new source with no explicit instance uses its map key.

For Helm, nest the candidate under `configV2` and remove `configOverride`. The chart
uses the complete document in place of `config`. Keep the other chart values, render
again and check the actual mounted bytes before rollout. Revert the values and the
configuration together if you roll back. Switching from standalone sources to tenant
routing is a [separate operation](multi-tenancy.md#converting-a-legacy-install).

## Start a new configuration

```bash
bin/genai-otel-bridge config example --source portkey > portkey.yaml
bin/genai-otel-bridge config validate portkey.yaml
bin/genai-otel-bridge config explain portkey.yaml
bin/genai-otel-bridge config schema > bridge.schema.json
```

`validate`, `explain` and `migrate` accept a positional file or `--config FILE`.
If you omit the file, they use `/etc/genai-otel-bridge/config.yaml`. The commands
read files, even when `GENAI_OTEL_BRIDGE_CONFIG` is set. `explain` accepts an optional
`--tenant ID`. Each command exits with `0` on success, `1` on a processing error
and `2` for invalid arguments.

Validation and startup diagnostics identify fields using the input configuration's names where
available. When log metadata indexing is enabled, the warning names `metadata.index` for v2
configuration and `metadata_indexed_fields` for unversioned configuration. It does not print the
selected metadata keys.

`explain` includes the effective `max_concurrent_downloads` limit and, for a ConfigMap
checkpoint, `checkpoint_batch_interval`.

The starter uses Kubernetes leader election and includes analytics and log export.
Replace its endpoint, instance ID, workspace slug, workspace ID and download host before
running it. Supply the referenced secrets. Remove `logs_export` if the key lacks export
permission. For a single local process use `ha: {coordinator: none, checkpoint: file}`
and supply a writable checkpoint path.

For editor completion, associate the YAML document with
[the standalone schema](https://github.com/rknightion/genai-otel-bridge/blob/main/config.schema.json)
or add `# yaml-language-server: $schema=./bridge.schema.json` above `version: 2`.
Helm uses [the chart schema](https://github.com/rknightion/genai-otel-bridge/blob/main/deploy/helm/values.schema.json).
Both check names, types, allowed modes and numeric bounds. Use the binary to check the
byte count after unit conversion, schedule constraints, inheritance and label budgets.

The following complete example collects the five standard graphs and logs. Grouped
metrics remain off. Analytics checks the key's workspace slug at collection time.
Logs use the workspace ID. Set both to the same workspace when you want comparable data.

```yaml
version: 2
identity: {service_namespace: bridge, deployment_environment: test}
ha: {coordinator: lease, checkpoint: configmap}
emit:
  telemetry:
    otlp: {endpoint: "https://otlp.example.com/otlp", instance_id: "100001", token: "${OTLP_TOKEN}"}
sources:
  gateway:
    type: portkey
    credentials: ${PORTKEY_API_KEY}
    analytics: {expected_workspace: example-workspace}
    logs_export:
      workspace_id: example-id
      download: {allowed_hosts: [storage.example.com]}
      metadata:
        exclude: [email]
        index: [team]
        limits: {max_fields: 64, max_value_size: 512B, max_total_size: 16KiB}
```

Omit a collection to leave it off. An empty block such as `analytics: {}` enables
collection with defaults. Set `enabled: false` to pause it. The default `interval` is
`1m`. Analytics requests `requests`, `cost`, `tokens`, `latency` and `errors`, with a
`50m` window, `10m` settle delay, `50m` initial lookback and `90m` backfill limit.
Without `expected_workspace`, standalone analytics and groups follow the API key's
scope. Use an explicit assertion or [tenant targets](#tenant-overrides) for isolation.

## Choose what each key does

Both `all` and `named` request the full [metadata column](portkey.md#request-metadata).
The bridge filters the returned fields locally. Leave `metadata` out of
`logs_export.requested_data` even if you customise the list of operational columns.

| Goal | Setting inside a source or shared Portkey block | Effect |
| --- | --- | --- |
| Browse logs | `logs_export.metadata.mode: all` (default on an enabled export) | Eligible scalar keys become searchable structured metadata. Filter with LogQL after the stream selector. |
| Limit log output | `logs_export.metadata.mode: named` and `metadata.record: [feature]` under the export | Keep only specified record, index and trace selections. |
| Skip request metadata | `logs_export.metadata.mode: "off"` | Omit the column from export requests and ignore it if returned. Operational logs continue. |
| Index a field | `logs_export.metadata.index: [team]` | Also send `portkey_meta_team` on the resource. Configure [Loki promotion](portkey.md#grafana-staff-prerequisites) separately. |
| Generate grouped metrics | `groups.metadata_keys: [feature]` | Ask Portkey for aggregates by feature. This works independently of log selection and indexing. |

An enabled `groups` block also polls its model dimension. Keep group and index lists
small. A request ID belongs in structured metadata. A field containing arbitrary text
can still be searchable. Use `metadata.exclude` for unwanted names. Exclusions suppress
log selections including their trace and index copies. They do not change upstream
group queries. [Content rules and limits](portkey.md#request-metadata) still apply.

Limits for added metadata apply **per log record**. An oversized value is omitted in full.
Use integer bytes or a whole number with `B`, `KiB`, `MiB` or `GiB`. These limits do
not cap total ingestion. The installation's `limits.max_stream_label_keys` includes
identity and indexed keys. Exceeding it fails startup. Excess series above
`limits.max_series_per_metric` are dropped and counted by the [guard](governance.md).
Use native booleans, numbers and lists. Quote `"off"` and IDs so Helm keeps them as strings.
Version 2 rejects YAML anchors, aliases and merges. Use literal map keys, and do not put
references in lists converted to Portkey settings.

## Limit work across tenants

These version 2 settings apply to the whole bridge process. Set them at the top level.

```yaml
ha:
  coordinator: lease
  checkpoint: configmap
  checkpoint_batch_interval: 750ms
limits:
  max_concurrent_downloads: 32
  max_dpm: 1
```

Each log chunk occupies one slot from download through decoding, validation and
OTLP delivery, including retries. The slot becomes available before the
[checkpoint write](high-availability.md#backends). The same loop waits for its own
save to finish before it can advance. Creating an export, checking its status and
polling for metrics use no slots.

Lower the slot count if many large exports arrive together and memory spikes.
Watch `genai_otel_bridge_window_lag_seconds` for a growing backlog. Slow destinations
can hold slots for longer. The limit caps concurrent chunks, so actual memory also
depends on chunk size and metadata. Zero selects the default.

Tune `logs_export.interval` and `limits.max_catchup_per_tick` independently of
`limits.max_dpm`. At 1 DPM, each metric series can have one point per UTC sample
minute. Catch-up can send several different minutes in quick succession.

## Tenant overrides

Start with the [two-tenant values file](https://github.com/rknightion/genai-otel-bridge/blob/main/deploy/helm/examples/portkey-multitenant.yaml).
The installation needs its own `identity`, `emit.self`, `ha.coordinator: lease` and
`ha.checkpoint: configmap`. Each tenant supplies its own identity, destinations and
targets. Use literal values under `defaults` and `tenants`. A target's `credentials`
and a destination's `token_file` are bare file names in that tenant's
[Secret mount](installation.md#tenants-helm).

Declare every shared collection under `defaults.portkey`. A tenant override applies to
**all its Portkey targets**. The following fragment assumes both tenants already have
identities, targets and destinations.

```yaml
defaults:
  portkey:
    analytics: {}
    groups: {metadata_keys: [feature]}
    logs_export:
      enabled: false
      download: {allowed_hosts: [storage.example.com]}
      metadata: {exclude: [email]}
tenants:
  payments:
    portkey:
      logs_export:
        enabled: true
        metadata: {index: [team]}
  engineering:
    portkey:
      groups: {metadata_keys: []}
```

Payments inherits the email exclusion and enables exports. Engineering inherits disabled
exports and clears the feature grouping while retaining model metrics. Omission inherits
each field. A supplied list replaces the whole inherited list. Use `[]` to clear a list
and `""` to clear an inherited trace field. A change to `mode: named` alone retains
inherited selections. A tenant may override enablement and source settings, including
metadata limits, download hosts and group dimensions. Keep poll intervals, analytics
graphs, bucket timings and metric prefixes in shared defaults.

A target names its destination and supplies `workspace: {name: example-workspace, id: example-id}`.
The workspace belongs to that target. Omit `expected_workspace` and `logs_export.workspace_id`
in tenant mode. [Workspace checks](portkey.md#tenant-shape) run during collection.

```bash
bin/genai-otel-bridge config explain --tenant team-a rendered-config.yaml
```

The command validates the whole document, then reports only the selected tenant. It
shows activation, inherited and explicit settings, effective metadata keys, group
dimensions and stream budget. It omits credentials and endpoint values. The original
`-validate-config -config FILE` and `config validate FILE` print the routing table and
plan hash, including endpoint details. Unset environment references get placeholders
during validation. File references outside tenant mounts still need readable files.
No offline command verifies access to Portkey or Grafana.
