# Multi-tenancy

For Portkey, see [typed tenant overrides](portkey-configuration.md#tenant-overrides)
for the v2 document and an example with two isolated workspaces. The following YAML
uses the unversioned format. Both formats use the same routing and workspace checks.

One install can send each team's metrics and optional Portkey logs to its own Grafana Cloud stack.
Each team (tenant) has its own credentials and identity. If you are
[converting a legacy install](#converting-a-legacy-install), upgrade the image before changing the config.

```yaml
identity:                               # the install's own identity, used for self-telemetry
  service_namespace: genai-otel-bridge
  deployment_environment: prod

ha: { coordinator: lease, checkpoint: configmap }
queue: { emit_workers: 1 }

emit:
  self:                                 # where self-telemetry goes; never a tenant's destination
    otlp:
      endpoint: ${GC_OTLP_ENDPOINT}
      instance_id: ${GC_INSTANCE_ID}
      token: ${GC_OTLP_TOKEN}

defaults:
  portkey:                              # shared by Portkey targets unless a tenant overrides a setting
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
      groups:
        enabled: true
        cadence: 60s
        settings:
          metadata_keys: ""
      logs_export:
        enabled: false
        cadence: 60s

tenants:                                # a map keyed by tenant id
  team-a:
    identity:                           # required; stamped on this tenant's product telemetry
      service_namespace: team-a-llm
      deployment_environment: prod
    overrides:
      portkey:
        loops:
          groups:
            settings:
              metadata_keys: "team"     # opt in to request and cost gauges by team
          logs_export:
            enabled: false              # enable only after checking every Portkey target in team-a
            settings:
              signed_url_allow_hosts: "downloads.example.com"
              metadata_mode: "named"
              metadata_record_fields: "feature"
    destinations:                       # a map keyed by name, local to this tenant
      main:
        otlp:
          endpoint: https://otlp.example.com/otlp
          instance_id: "100001"
          token_file: otlp-token        # a file name in this tenant's secrets directory
    targets:                            # a map keyed by name, local to this tenant
      prod:
        source:
          type: portkey
          base_url: https://api.portkey.ai/v1
          auth: { header: x-portkey-api-key, value_file: source-key }
          rate_limit: { rps: 1, burst: 3 }
        scope:                          # required; the one workspace this key reads
          name: team-a-workspace-slug
          id: team-a-workspace-id
        destination: main
```

The tenant shape needs Kubernetes leader election and checkpoints, so the ECS and DynamoDB
deployment does not support it. See the [configuration reference](./config-reference.md#tenant-shape)
for the validation rules. Helm renders `config.tenants` and `config.defaults`, or accepts a complete
config in `configOverride`. The [two-tenant Helm example](https://github.com/rknightion/genai-otel-bridge/blob/main/deploy/helm/examples/tenants-values.yaml)
shows where to set each option.

## Choose loops for a tenant

Set shared loops under `defaults.<type>.loops`. Each tenant's `overrides.<type>.loops` applies to
**every target of that type in that tenant**. An omitted `enabled` inherits the shared value.
An explicit `false` disables the loop even if the shared value is `true`. Each setting replaces one
string. Use `""` to clear an inherited list such as `metadata_keys`. Other settings stay in place.

In the example, only `team-a` asks Portkey for request and cost gauges grouped by `team`.
This adds API calls and metric series. Choose a field with few distinct values.
The `groups` loop works independently of log selection and indexing.

To export logs, first check the [permissions](#least-privilege-keys) and
[workspace checks](#how-portkey-log-exports-verify-the-workspace) for each affected target.
Replace `downloads.example.com` with the permitted signed download host and set
`enabled: true` on the tenant's `logs_export` override. The example selects only `feature` from
request metadata and keeps its bare name. Leave `metadata_indexed_fields` empty to avoid adding
stream labels. See [request metadata](./portkey.md#request-metadata) for field limits and indexing.

!!! warning "Review request metadata before enabling logs or upgrading"
    Enabled exports default to `metadata_mode: all`. Eligible scalar fields can reach the tenant's
    logs as soon as a producer adds them. A string can contain sensitive data under an ordinary name.
    Review a sample of keys and restrict producers to operational values.
    `metadata_mode: named` still requests the entire column and filters it locally.
    To skip the column for one tenant, set `metadata_mode: "off"` on its log override.
    This leaves operational logs and group queries enabled if configured.

## Adding, changing and removing a tenant

1. Create the tenant's Secret (see [Secrets and the restart command](#secrets-and-the-restart-command)).
2. Add the tenant under `config.tenants` in the chart values, with its identity, destination and
   targets. A tenant's stack must be its own: two tenants may not share a stack, and no scope name
   or id may appear in two tenants.
3. Run the config check on the new image and review the plan table (see
   [The config check and plan table](#the-config-check-and-plan-table)).
4. Roll the install. Every pipeline pauses for one or two leadership handovers and resumes from its
   checkpoints with no counted skips (see
   [Rollouts and rolling back a stopped one](#rollouts-and-rolling-back-a-stopped-one)).
5. The new pipeline asserts its scope before its first collect. Its metrics appear in its stack once
   the first buckets are older than `bucket_settle`, about ten minutes later (see
   [Idle and mismatched tenants](#idle-and-mismatched-tenants)).

Changing a tenant follows the same steps. Changing its identity starts new series in its stack.
Changing only a destination keeps the saved position. Changing the workspace affects log and metric
checkpoints differently (see [Renames](#renames)).

Removing a tenant stops its pipelines at the next rollout. Its data stays in its stack and its old
checkpoint keys stay in the checkpoint ConfigMap. Delete its Secret once the rollout has finished.

A tenant's API key, token and identity are the tenant's own. A tenant of one install cannot name
another tenant's objects or secret files: a secret file is a bare file name read from that tenant's
directory only.

## Secrets and the restart command

No secret goes in the config. A tenant's secrets are files in a Kubernetes Secret named
`genai-otel-bridge-tenant-<tenant id>`. The chart mounts one Secret per tenant, read-only and
optional, at `/var/run/secrets/genai-otel-bridge/tenants/<tenant id>/`. `token_file` on a destination
and `value_file` on a target name keys of that Secret. Using the file names of the example:

```bash
kubectl -n <namespace> create secret generic genai-otel-bridge-tenant-team-a \
  --from-file=otlp-token=<path to the token file> \
  --from-file=source-key=<path to the API key file>
```

The install's own Secret, which holds the self-telemetry credentials, is still required. A
tenant's Secret is optional: a missing one does not stop the pod, it blocks that tenant.

Secrets are read once, when the pod starts. They are not re-read while the pod runs, and the chart
restarts pods only when the config changes, so **changing a Secret does not restart anything**.
After you change a tenant's key or token, or create a missing Secret, restart the pods:

```bash
kubectl -n <namespace> rollout restart deployment/genai-otel-bridge
kubectl -n <namespace> rollout status deployment/genai-otel-bridge
```

Two cases block one tenant and leave every other tenant running. Each sets
`genai_otel_bridge_tenant_blocked{tenant, reason}` to 1 and pages
([GenaiOtelBridgeTenantBlocked](./alerts.md#genaiotelbridgetenantblocked)):

- `secret_unreadable`: a secret file of the tenant is missing, empty or too large.
- `duplicate_key`: two targets, in one tenant or in two, use the same source API key. Both tenants
  are blocked, because the correct half of a duplicated key is unknown. The log line names the
  pipeline ids that share a key and never the key.

If every tenant is blocked the process does not start. A blocked tenant has no loops and so no lag
series: alert on the blocked gauge, not on staleness. Its metrics have a permanent, counted gap
once the block outlasts the lookback, which is why the alert pages after five minutes.

## The config check and plan table

The config check runs the new image over the config file with no secrets and no network:

```bash
genai-otel-bridge -validate-config -config <config file>
```

It prints the plan table, one row per target, then `validate-config: OK (<path>) plan <hash>`. Run
it in CI before a config change merges, and review the table as a diff: each row shows the tenant,
target, source URL, scope name and id, pipeline id, destination name, destination endpoint and
instance id, identity and loops. The destination columns are where every target is sent, so a
tenant pointed at the wrong stack is visible in review. The table never prints a secret.

Compare the hash with the one the leader logs on election, using the same image. It covers the
table, including enabled loop names. Review the rendered settings separately. A change to metadata
selection alone leaves the hash unchanged.

An invalid override or missing setting required by an enabled loop fails the check and stops
startup. The check uses placeholder tenant credentials. The pod detects unreadable secrets and
duplicate keys at startup. The check cannot verify live workspace access or job details.

## What the scope assertion covers and re-running Q6

Before a pipeline's first collect, and again every ten minutes, the bridge asks the vendor which
workspaces the key saw traffic in over the last seven days. For Portkey that is the workspace
grouping with the target's slug. One workspace equal to the configured scope name is a match.
Another workspace, several, or a row with no workspace is a mismatch. No traffic at all is
unverifiable. A failed call is never treated as a result.

What it proves, and what it does not:

- A workspace key pasted under the wrong target, whose workspace has had traffic in seven days, is
  caught before anything is collected. This does not depend on timing.
- A remembered match is reused only for the same key, scope name and scope id, so a different key
  never inherits one.
- It sees which workspaces had traffic, not what a key is allowed to access. A wrong key whose
  workspace has been idle for seven days stays unverified and emits nothing until that workspace has
  traffic, and is then caught.
- It reads one endpoint. Nothing detects another endpoint ceasing to honour the slug.
- If the assertion endpoint, which Portkey does not document, changes or is removed, every matched
  pipeline rides out 20 minutes of failed calls and then the stale-poller alert fires for each.

Use a [workspace-level key](#least-privilege-keys) for each target. Log export also requires a
separate check on each job.

**Re-running Q6.** The [launch design](https://github.com/rknightion/genai-otel-bridge/blob/main/docs/designs/multi-tenancy.md)
records a test of whether every analytics and groups endpoint honours `workspace_slug` for an
organisation key. It requires two workspaces with traffic. Ask each endpoint for one workspace
and check that every row belongs to it. Organisation keys remain unsupported, even if the
scope assertion passes. Workspace keys can ignore the slug, so the bridge checks the workspace
returned by the API.

**Residual risk of a stale match.** A mismatch writes the remembered match empty. If the checkpoint
store fails both that clearing write and the re-read across a mismatch, and leadership then
changes, a new leader can restore the stale match and start the pipeline matched. It re-asserts
within the first ten minutes and returns to mismatched if the cause remains, so the exposure is up
to ten minutes of collection by a key that no longer matches. A scope mismatch alert that fired
earlier is the sign to look for.

## How Portkey log exports verify the workspace

For each target, check that `scope.name` is the workspace slug and `scope.id` is the ID of the
same workspace. Match both to the target's workspace key and the destination in its own tenant.
The bridge trusts this assignment. It cannot tell that a consistent assignment belongs to the
wrong team. Omit `settings.workspace_id` from both defaults and overrides. Even a matching
static ID prevents an enabled tenant export from starting.

After the analytics scope check, the bridge creates the export with `scope.id`. Check that your
Portkey edition returns both the job `id` and `workspace_id` in the authenticated job details.
Any reported workspace slug must also match `scope.name`. If `filters.workspace_slug` is
present, it may be a string or a list containing that string exactly once. An empty list or
a list with multiple values prevents verification. The bridge repeats these checks on resume.
It trusts Portkey to serve the verified job's file when rows lack workspace fields.
Request metadata never proves ownership or chooses a destination.

If job identity is missing or conflicts, the loop sends no records, cancels no job and keeps its
committed position for that step. A conflicting row stops the current chunk. Earlier chunks
stay in the destination and other tenants can continue. Check the workspace assignment and
disable that tenant's log loop if the API cannot provide both IDs. See
[Portkey job checks](./portkey.md#tenant-shape) for empty exports, retries and the lookback limit.

## The slug residual risk

The assertion compares slugs, because the workspace grouping returns a slug and no id. Portkey does
not document whether a slug is unique across organisations, and its documented slugs carry a random
suffix. A key from another Portkey organisation whose workspace has the configured slug would
return a match. The central team should create or review every key. The separate export job
check also compares the workspace ID, but it cannot protect the analytics endpoints.

## Idle and mismatched tenants

A pipeline's scope gate has one state per pipeline, shown by `genai_otel_bridge_scope_state`
(`matched`, `unverified` or `mismatched`; all 0 on a replica that is not leading).

- **Onboarded before its workspace has traffic.** The state is `unverified`: nothing is emitted, no
  watermark moves and no error is counted. It asserts again on a later tick, at most once a minute,
  and starts by itself once traffic arrives. A stack shows no data, not zeros, until then.
  [GenaiOtelBridgeScopeUnverified](./alerts.md#genaiotelbridgescopeunverified) is a low-severity alert after 24 hours.
- **After its first match.** The match is remembered for that key and scope, so a tenant goes on
  emitting zero-valued samples through idle spells and restarts. A rotated key has a new
  fingerprint, so it is asserted afresh and emits nothing until its workspace has traffic.
- **Mismatched.** Nothing is emitted. Each loop is retried every ten minutes until a match.
  [GenaiOtelBridgeScopeMismatched](./alerts.md#genaiotelbridgescopemismatched) pages. Only a later match ends it: for a workspace key, correct the key
  and restart the pods. Data older than the lookback when it ends is lost and counted under
  `samples_skipped_total`, so this loss is not silent.
- **Assertion failing.** A pipeline with no result and failing calls (for example a revoked key)
  shows as scope assertion errors for 30 minutes
  ([GenaiOtelBridgeScopeAssertionErrors](./alerts.md#genaiotelbridgescopeassertionerrors)). A 401 or 403 also counts as an auth error.

On a new install whose tenants have never matched, nothing has recorded a success yet, so
[GenaiOtelBridgeLeaderAbsent](./alerts.md#genaiotelbridgeleaderabsent) still fires. That is expected: it clears after the first
match, and does not recur after restarts because a matched pipeline emits through idle spells.

## Renames

A renamed tenant or target gets a new pipeline ID and new checkpoint keys. Analytics restarts from
`bootstrap_lookback` and log export starts with one export window. The old checkpoint keys remain.
Alerts, recording rules and dashboard series follow the new `tenant` and `pipeline` labels. If a
stack turns the pipeline attribute into a label, every series of that pipeline there becomes a
new series.

The store has no delete and refuses writes above 900 KiB, roughly 3,600 keys, so orphaned keys
count against that limit (an offline prune is future work). A tenant id that is removed and later
added again picks up its old watermark, and the time since then that is older than the lookback is
counted as skipped.

The checkpoint key contains the source instance `mt.<tenant>.<target>`. Changing only a workspace
keeps the analytics watermark. A tenant log checkpoint also depends on the source URL, scope name,
scope ID and set of indexed fields. Changing any of these can replay a window. Changes to record
selection alone reuse the saved position and can change the fields sent on a retry. A legacy
`source_instance` that begins with `mt.` could collide with a tenant's keys during conversion.
The binary logs a warning at startup for that prefix.

## Rollouts and rolling back a stopped one

A rollout pauses every pipeline for one or two leadership handovers of about 20 to 30 seconds each
(the 15 second lease, the 2 second retry period and a first collect). Each pipeline then resumes
from its checkpoints. A rollout also discards the in-memory scope result: a pipeline with a
remembered match resumes matched and the rest assert again before their first collect. The chart
needs `rollingUpdate.maxUnavailable: 0` for any tenant and refuses to render otherwise, so a new pod
must be ready before an old one is removed, and a pod that fails to load or assemble its config
never becomes ready. Run two replicas, a leader and a hot standby. About 25 tenants per install is
the planned ceiling.

When a new pod cannot start, the rollout stops and the old pods keep serving. A replacement pod
from the old ReplicaSet mounts its original [config revision](./installation.md#config-revisions),
not the bad config. Secret values can still change independently. Restore the last good tenant
config and compatible image to regain redundancy. Do not roll back to a version from before the
tenant shape: its binary does not know the config keys.

Load, resolve and most assemble rules stop the process and are found by the config check in CI. An
unreadable secret and a duplicate key are not: they block one tenant and are found at rollout.

## A narrowed NetworkPolicy

The chart's NetworkPolicy has one OTLP egress range, `networkPolicy.otlpEgressCIDR`, which defaults
to everything and is not changed by tenants. An install that has narrowed it must cover every
tenant's destination, and every target's source host through `sourceEgressCIDR`. For log exports
also allow the signed download host through `networkPolicy.exportEgressCIDR` if it lies outside
the source range. A missing range can stall one tenant's exports while others succeed.

## Converting a legacy install

Converting a running legacy install to the tenant shape is a migration, not an upgrade. Do it in
two steps:

1. Review enabled exports before upgrading. To keep only explicitly selected request metadata, set
   `logs_export.metadata.mode: named` in v2 or `metadata_mode: named` on the unversioned log loop
   in the config for the new image. Upgrade the image while keeping the standalone shape.
2. Change the config to the tenant shape. For unversioned configuration, remove
   `settings.expected_workspace` and `settings.workspace_id` and set each target's `scope`.
   For v2, omit `expected_workspace` and `logs_export.workspace_id` and set each target's
   `workspace`. Roll again.

Do not skip step one: verify the new binary on the current shape before changing the config and
checkpoint keys. The second step starts new checkpoints as for [renames](#renames). Analytics
resends settled buckets and log exports can repeat records. An idle workspace emits nothing
until its first match under the new keys.

## The tenant data contract

What a tenant can rely on in its own stack:

- **Optional logs.** Enabled Portkey exports send records to the same target destination as its
  metrics. Retries can repeat records. Use the upstream gauges for request and cost totals.
- **Its identity.** Metrics and logs carry `service.namespace`, `service.name` and
  `deployment.environment.name` from the tenant or target identity. Check which attributes
  the stack promotes to labels when onboarding.
- **The pipeline attribute.** Every product resource carries `genai_otel_bridge.pipeline` with
  value `<tenant>.<target>`. The target's configuration determines the destination.
- **Settled analytics.** Buckets appear after `bucket_settle`, about ten minutes behind real time, and
  are sent once, in a byte-identical form.
- **No data before first traffic.** A new tenant, or one with a rotated key, shows no data (not
  zeros) until its workspace has traffic. After that, idle spells emit zeros.
- **Gaps are counted.** A mismatch, a block or a long outage past the lookback ends in a counted
  skip, never silently.
- **Its health signals are the install's.** Self-telemetry goes to `emit.self`, never to a
  tenant's stack. Delivering them to a tenant is not part of this version.
- **Stable formats.** The checkpoint key format, the pipeline id format, the name of the pipeline
  attribute, the `tenant` and `pipeline` self-metric labels and the tenant config keys do not
  change after the first tenant-shape version.

To look for another tenant's data in your stack, query `target_info` for any pipeline id that is
not yours. For a tenant `team-a` the query is:

```promql
count by (genai_otel_bridge_pipeline) (
  target_info{genai_otel_bridge_pipeline!="", genai_otel_bridge_pipeline!~"team-a\\..+"}
)
```

It must return nothing. The label name assumes the stack converts the attribute dots to underscores,
as Grafana Cloud does, and that it keeps the attribute. Confirm both for your stack first.
For delivery counts, check `genai_otel_bridge_emitted_total` and
`genai_otel_bridge_emitted_logs_total` by `tenant` and `pipeline`. These counters cannot verify
the contents of a destination.

## Least-privilege keys

One process holds every tenant's source API key and destination token. Anyone who can read Secrets
in the install's namespace, or exec into its pods, can read all of them, so access to that namespace
belongs to the central team alone.

- **Source keys.** Use a workspace-level key with analytics read access for each target.
  Grant log export access only for enabled exports. Organisation keys are unsupported.
  Reusing a key blocks every affected tenant.
- **Destination tokens.** Grant metrics write access for that stack. Add logs write access only
  where a target exports logs.
- **Every credential is a file** in the tenant's own Secret and never in the config tree, so a config
  error cannot contain one. Emitters remove their own credentials from error text.
