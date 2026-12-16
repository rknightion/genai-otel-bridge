// SPDX-License-Identifier: Apache-2.0

package v2

import (
	"maps"
	"strings"
)

// A block describes both the input schema and its reversible mapping. Paths
// are relative to a block. A named map keeps arbitrary user keys as data.
type block struct {
	fields   map[string]entry
	required []string
}

type entry struct {
	Field
	child      *block
	collection string // "map", "array" or "sources" (map backed by a runtime list)
	secret     bool
}

func object(required ...string) *block {
	return &block{fields: make(map[string]entry), required: required}
}

func (b *block) add(path, legacy, kind, description string, def any) {
	b.fields[path] = entry{Field: Field{Path: path, Legacy: legacy, Kind: kind, Description: description, Default: def}}
}

func (b *block) leaf(kind string, paths ...string) {
	for _, path := range paths {
		b.add(path, path, kind, "", nil)
	}
}

func (b *block) choice(path string, options ...string) {
	b.fields[path] = entry{Field: Field{Path: path, Legacy: path, Kind: "string", Enum: options}}
}

func (b *block) credential(path, legacy string) {
	b.fields[path] = entry{Field: Field{Path: path, Legacy: legacy, Kind: "string", Description: "A secret reference, such as ${TOKEN} or file:/run/secrets/token."}, secret: true}
}

func (b *block) nested(path, legacy, collection string, child *block) {
	b.fields[path] = entry{Field: Field{Path: path, Legacy: legacy}, child: child, collection: collection}
}

func identity() *block {
	b := object("service_namespace", "deployment_environment")
	b.leaf("string", b.required...)
	return b
}

func destination(tenant bool) *block {
	if tenant {
		b := object("endpoint", "instance_id", "token_file")
		for _, name := range b.required {
			b.add(name, "otlp."+name, "string", "", nil)
		}
		return b
	}
	b := object("otlp.endpoint")
	b.leaf("string", "otlp.endpoint", "otlp.instance_id")
	b.credential("otlp.token", "otlp.token")
	b.leaf("bool", "otlp.allow_insecure")
	return b
}

func connection(p Provider, tenant bool) *block {
	b := object("type", "credentials")
	prefix := ""
	if tenant {
		prefix = "source."
		b.required = append(b.required, "workspace", "destination")
		b.add("credentials", "source.auth.value_file", "string", "Bare file name in the tenant Secret.", nil)
		scope := object("name", "id")
		scope.leaf("string", "name", "id")
		b.nested("workspace", "scope", "", scope)
		b.leaf("string", "destination")
		b.nested("identity", "identity", "", identity())
	} else {
		b.credential("credentials", "auth.value")
		b.add("source_instance", "source_instance", "string", "Checkpoint namespace. Defaults to the source map key.", nil)
		b.fields["enabled"] = entry{Field: Field{Path: "enabled", Legacy: "enabled", Kind: "bool", Default: true, Apply: true}}
		useCase := object("label", "api_key_ids")
		useCase.leaf("string", "label")
		useCase.leaf("list", "api_key_ids")
		b.nested("api_key_use_cases", "api_key_use_cases", "array", useCase)
		maps.Copy(b.fields, collections(p, false, false).fields)
	}
	b.fields["type"] = entry{Field: Field{Path: "type", Legacy: prefix + "type", Kind: "string", Enum: []string{p.Name}}}
	for path, f := range map[string]Field{
		"base_url":           {Legacy: "base_url", Kind: "string", Default: p.BaseURL, Apply: true},
		"auth_header":        {Legacy: "auth.header", Kind: "string", Default: p.AuthHeader, Apply: true},
		"rate_limit.rps":     {Legacy: "rate_limit.rps", Kind: "number", Default: 1},
		"rate_limit.burst":   {Legacy: "rate_limit.burst", Kind: "int", Default: 3},
		"http.user_agent":    {Legacy: "http.user_agent", Kind: "string"},
		"http.allow_hosts":   {Legacy: "http.allow_hosts", Kind: "list"},
		"http.allow_private": {Legacy: "http.allow_private", Kind: "bool"},
	} {
		f.Path = path
		f.Legacy = prefix + f.Legacy
		b.fields[path] = entry{Field: f}
	}
	return b
}

func collections(p Provider, tenant, overrides bool) *block {
	b := object()
	for name, fields := range p.Loops {
		loop := object()
		for _, f := range fields {
			if tenant && f.StandaloneOnly {
				continue
			}
			if overrides {
				if f.Legacy != "enabled" && !strings.HasPrefix(f.Legacy, "settings.") {
					continue
				}
				f.Default, f.Apply = nil, false
			}
			loop.fields[f.Path] = entry{Field: f}
		}
		b.nested(name, "loops."+name, "", loop)
	}
	return b
}

func catalogue(p Provider) *block {
	b := object("version", "ha.coordinator", "ha.checkpoint", "emit")
	b.add("version", "", "version", "Typed bridge configuration.", 2)
	b.nested("identity", "identity", "", identity())
	b.nested("emit.telemetry", "emit.telemetry", "", destination(false))
	self := destination(false)
	self.leaf("duration", "metric_interval")
	b.nested("emit.self", "emit.self", "", self)
	b.choice("ha.coordinator", "lease", "none", "dynamodb")
	b.choice("ha.checkpoint", "configmap", "file", "dynamodb")
	b.add("ha.checkpoint_batch_interval", "ha.checkpoint_batch_interval", "duration", "Group pending ConfigMap saves for this long. Set 0s for immediate writes.", "750ms")
	b.leaf("string", "ha.dynamodb.table", "ha.dynamodb.region", "ha.dynamodb.endpoint", "ha.dynamodb.lock_name", "ha.dynamodb.key_prefix")
	b.leaf("duration", "ha.dynamodb.lease_duration", "ha.dynamodb.renew_deadline", "ha.dynamodb.retry_period")
	b.choice("log.format", "logfmt", "json")
	b.choice("log.level", "debug", "info", "warn", "error")
	b.leaf("bool", "selfobs.tracing.enabled", "selfobs.profiling.enabled")
	b.choice("selfobs.profiling.mode", "pull", "push")
	b.leaf("string", "selfobs.profiling.pull.addr", "selfobs.profiling.push.endpoint", "selfobs.profiling.push.instance_id")
	b.credential("selfobs.profiling.push.token", "selfobs.profiling.push.token")
	b.add("queue.max_batches", "queue.max_batches", "int", "Compatibility setting. Single-flight delivery buffers at most one batch.", 256)
	b.add("queue.max_batch_bytes", "queue.max_batch_bytes", "bytes", "Split large batches before sending.", "1MiB")
	b.fields["queue.emit_workers"] = entry{Field: Field{Path: "queue.emit_workers", Legacy: "queue.emit_workers", Kind: "int", Default: 1, Apply: true, Min: 1, Max: 1}}
	b.add("limits.max_series_per_metric", "governance.per_metric_cardinality_budget", "int", "Distinct label sets allowed for each metric.", 10000)
	b.add("limits.max_stream_label_keys", "governance.max_stream_label_keys", "int", "Identity and indexed attributes together must fit the Loki budget.", 15)
	b.add("limits.max_dpm", "governance.max_dpm", "int", "Maximum data points per series per minute.", 1)
	b.add("limits.max_catchup_per_tick", "governance.max_catchup_per_tick", "int", "Windows or pages per tick when catching up.", 1)
	b.add("limits.max_concurrent_downloads", "governance.max_concurrent_downloads", "int", "Shared limit on log chunks being downloaded or delivered. Zero uses the default.", 32)
	b.add("fields.allow_label_keys", "governance.allow_label_keys", "list", "Additional content-free label keys allowed by the guard.", nil)
	b.nested("sources", "sources", "sources", connection(p, false))
	b.nested("defaults."+p.Name, "defaults."+p.Name, "", collections(p, true, false))
	t := object("identity", "destinations", "targets")
	t.nested("identity", "identity", "", identity())
	t.nested("destinations", "destinations", "map", destination(true))
	t.nested("targets", "targets", "map", connection(p, true))
	t.nested(p.Name, "overrides."+p.Name, "", collections(p, true, true))
	b.nested("tenants", "tenants", "map", t)
	return b
}
