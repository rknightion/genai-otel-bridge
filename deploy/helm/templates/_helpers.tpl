{{/*
Shared template helpers for the genai-otel-bridge chart.

The chart deliberately deploys a single, fixed-name release (name: genai-otel-bridge) into one namespace —
it is not a general-purpose multi-tenant chart — so names stay hardcoded. These helpers exist only
to DRY the label blocks that were previously copy-pasted into every manifest.

IMPORTANT: genai-otel-bridge.selectorLabels is the immutable Deployment .spec.selector / PDB selector. It must
stay a stable, minimal subset (app: genai-otel-bridge) — never fold the version/instance/chart labels into it,
or a `helm upgrade` over an existing Deployment fails (selector is immutable post-create).
*/}}

{{- define "genai-otel-bridge.chart" -}}
{{ .Chart.Name }}-{{ .Chart.Version }}
{{- end -}}

{{/*
Container image shared by the Deployment and the post-delete cleanup Job. Default to the image built for
THIS chart release when .Values.image is unset: chart version == appVersion == release version ==
published image tag (all unprefixed, e.g. 3.0.1). A chart packaged for release X.Y.Z therefore
default-installs the X.Y.Z image, never the previous release's binary. Override .Values.image to pin a
digest or use a mirror/proxy.
*/}}
{{- define "genai-otel-bridge.image" -}}
{{ .Values.image | default (printf "ghcr.io/rknightion/genai-otel-bridge:%s" .Chart.AppVersion) }}
{{- end -}}

{{/*
Tenant ids as a JSON list from the parsed config that the Deployment mounts.
An id becomes a Secret name and a mount path, so it must match the tenant id rule of the config schema.
*/}}
{{- define "genai-otel-bridge.tenantIDs" -}}
{{- $tenants := .tenants -}}
{{- if not $tenants -}}
{{- $tenants = dict -}}
{{- end -}}
{{- if not (kindIs "map" $tenants) -}}
{{- fail "tenants must be a map keyed by tenant id" -}}
{{- end -}}
{{- range $id := keys $tenants -}}
{{- if not (regexMatch "^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$" $id) -}}
{{- fail (printf "tenant id %q must match [a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?" $id) -}}
{{- end -}}
{{- end -}}
{{- keys $tenants | sortAlpha | toJson -}}
{{- end -}}

{{/* This is the exact mounted file, not the CLI plan or the ConfigMap manifest. */}}
{{- define "genai-otel-bridge.configBytes" -}}
{{- if hasKey .Values "configV2" -}}
{{- if .Values.configOverride -}}
{{- fail "configV2 and configOverride cannot be used together" -}}
{{- end -}}
{{- if not (and (kindIs "map" .Values.configV2) (eq (toString .Values.configV2.version) "2")) -}}
{{- fail "configV2 requires a complete configuration with version: 2" -}}
{{- end -}}
{{- printf "%s\n" (toYaml .Values.configV2) -}}
{{- else if .Values.configOverride -}}
{{- .Values.configOverride -}}
{{- else if .Values.config.tenants -}}
{{- /* Tenant shape: sources and emit.telemetry belong to the legacy shape and must be absent. */ -}}
{{- $config := omit .Values.config "sources" -}}
{{- $_ := set $config "emit" (omit (get $config "emit" | default dict) "telemetry") -}}
{{- printf "%s\n" (toYaml $config) -}}
{{- else -}}
{{- printf "%s\n" (toYaml .Values.config) -}}
{{- end -}}
{{- end -}}

{{- define "genai-otel-bridge.configName" -}}
{{- printf "genai-otel-bridge-config-%s" (include "genai-otel-bridge.configBytes" . | sha256sum) -}}
{{- end -}}

{{- define "genai-otel-bridge.selectorLabels" -}}
app: genai-otel-bridge
{{- end -}}

{{- define "genai-otel-bridge.labels" -}}
{{ include "genai-otel-bridge.selectorLabels" . }}
helm.sh/chart: {{ include "genai-otel-bridge.chart" . }}
app.kubernetes.io/name: genai-otel-bridge
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}
