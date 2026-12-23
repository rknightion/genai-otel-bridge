// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

const metadataPrefix = "portkey_meta_"

// MetadataPrefix tells the independent guard which attribute names to check as metadata.
func (l *logsExportLoop) MetadataPrefix() string { return metadataPrefix }

type metadataLimits struct {
	fields, valueBytes, totalBytes int
}

func defaultMetadataLimits() metadataLimits {
	return metadataLimits{fields: 64, valueBytes: 512, totalBytes: 16 * 1024}
}

// metadataName mirrors the ASCII label alphabet accepted by Loki. The prefix
// supplies a valid first character even for keys starting with a digit.
func metadataName(k string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '_'
	}, k)
}

func validMetadataKey(k string) bool {
	return strings.TrimSpace(k) != "" && utf8.ValidString(k) &&
		!strings.ContainsRune(k, utf8.RuneError) && strings.IndexFunc(k, unicode.IsControl) < 0
}

func exactSelector(k string) bool {
	return validMetadataKey(k) && !strings.ContainsAny(k, "*?[]")
}

func metadataSelectors(setting, csv string) ([]string, error) {
	if strings.TrimSpace(csv) == "" {
		return nil, nil // an empty override clears an inherited list
	}
	seen := map[string]bool{}
	var keys []string
	for field := range strings.SplitSeq(csv, ",") {
		k := strings.TrimSpace(field)
		if !exactSelector(k) || seen[k] {
			return nil, fmt.Errorf("portkey: %s requires distinct, non-empty exact names", setting)
		}
		seen[k] = true
		keys = append(keys, k)
	}
	return keys, nil
}

// Known personal and free-text fields require a deliberate bare record opt-in.
// They cannot be automatically discovered or promoted to a stream label.
func privateMetadataKey(k string) bool {
	switch source.ComparableField(k) {
	case "owner", "ritmnumber", "dataclassification", "user":
		return true
	}
	return source.IsGrayField(k)
}

func (ls logsSettings) validateMetadata() error {
	switch ls.metadataMode {
	case "all", "named", "off":
	default:
		return fmt.Errorf("portkey logs_export: metadata_mode must be all, named or off")
	}
	// Leave room for the operational record and resource attributes.
	for _, limit := range []struct {
		name           string
		value, maximum int
	}{
		{"metadata_max_fields", ls.metadataLimits.fields, 96},
		{"metadata_max_value_bytes", ls.metadataLimits.valueBytes, 2048},
		{"metadata_max_total_bytes", ls.metadataLimits.totalBytes, 48 * 1024},
	} {
		if limit.value < 1 || limit.value > limit.maximum {
			return fmt.Errorf("portkey logs_export: %s must be in [1, %d]", limit.name, limit.maximum)
		}
	}
	for _, key := range ls.metadataIndexedFields {
		if isHardDeniedLogField(key) || privateMetadataKey(key) {
			return fmt.Errorf("portkey logs_export: metadata_indexed_fields cannot promote a hard-denied or private field")
		}
	}
	if k := ls.metadataTraceIDField; k != "" && !exactSelector(k) {
		return fmt.Errorf("portkey logs_export: metadata_trace_id_field requires one exact name")
	}
	if k := ls.metadataTraceIDField; k != "" && privateMetadataKey(k) && !slices.Contains(ls.metadataRecordFields, k) {
		return fmt.Errorf("portkey logs_export: metadata_trace_id_field requires an explicit metadata_record_fields opt-in for a private field")
	}
	if k := ls.traceIDField; k != "" && source.IsGrayField(k) && !slices.Contains(ls.extraRecordFields, k) && !slices.Contains(ls.extraIndexedFields, k) {
		return fmt.Errorf("portkey logs_export: trace_id_field requires an explicit opt-in for a private field")
	}
	// Reject ambiguous output names at startup, including fields that might
	// be absent on a given row. Top-level fields must never provide metadata.
	top := source.LogFieldSet(source.LogSourceKey, useCaseLabelKey)
	for _, k := range mergeSortedUnique(defaultRequestedData(), ls.extraRecordFields, ls.extraIndexedFields,
		[]string{ls.traceIDField}) {
		name := metadataName(k)
		if !exactSelector(k) || strings.HasPrefix(name, metadataPrefix) || top[name] {
			return fmt.Errorf("portkey logs_export: reserved or ambiguous top-level field %q", k)
		}
		top[name] = true
	}
	bare := source.LogFieldSet(ls.metadataRecordFields...)
	bare[ls.metadataTraceIDField] = true
	declared := map[string]string{}
	for _, k := range mergeSortedUnique(ls.metadataRecordFields, ls.metadataIndexedFields, []string{ls.metadataTraceIDField}) {
		name := metadataName(k)
		if bare[k] && (strings.HasPrefix(name, metadataPrefix) || top[name]) {
			return fmt.Errorf("portkey logs_export: metadata record or trace field %q collides with a reserved attribute", k)
		}
		if declared[name] != "" {
			return fmt.Errorf("portkey logs_export: metadata fields %q and %q have the same normalised name", declared[name], k)
		}
		declared[name] = k
	}
	return nil
}

type metadataPolicy struct {
	mode     string
	limits   metadataLimits
	excluded map[string]bool   // normalised names, including aliases
	indexed  map[string]bool   // exact keys from the metadata object only
	declared map[string]string // normalised name to reserved exact key
}

func (p fieldPolicy) withMetadataPolicy(ls logsSettings) fieldPolicy {
	if ls.metadataMode == "off" {
		return p
	}
	p = p.withMetadataFields(ls.metadataRecordFields, ls.metadataTraceIDField)
	m := metadataPolicy{
		mode: ls.metadataMode, limits: ls.metadataLimits,
		excluded: map[string]bool{}, indexed: map[string]bool{}, declared: map[string]string{},
	}
	for _, k := range ls.metadataExcludeFields {
		m.excluded[metadataName(k)] = true
	}
	for k := range p.metadataRecord {
		m.declared[metadataName(k)] = k
	}
	for _, k := range ls.metadataIndexedFields {
		name := metadataName(k)
		m.declared[name] = k
		if !m.excluded[name] {
			m.indexed[k] = true
		}
	}
	if m.excluded[metadataName(p.metadataTraceID)] {
		p.metadataTraceID = ""
	}
	p.metadata = m
	return p
}

func (p fieldPolicy) promotedKeys() []string {
	var keys []string
	for k := range p.metadata.indexed {
		keys = append(keys, metadataPrefix+metadataName(k))
	}
	slices.Sort(keys)
	return keys
}

type metadataField struct {
	key, name string
	explicit  bool
	raw       json.RawMessage
}

// Read members individually so duplicate JSON keys cannot silently select the last
// value. Never flatten a nested object or turn an array into an attribute.
func (p fieldPolicy) liftMetadata(raw json.RawMessage, lr *model.LogRecord, stats *source.MetadataStats) {
	if p.metadata.mode == "" || len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		stats.Omit("non_scalar")
		return
	}
	var fields []metadataField
	counts := map[string]int{}
	for dec.More() {
		token, err := dec.Token()
		k, ok := token.(string)
		var value json.RawMessage
		if err != nil || !ok || dec.Decode(&value) != nil {
			stats.Omit("invalid")
			return
		}
		name := metadataName(k)
		explicit := p.metadataRecord[k] || p.metadata.indexed[k]
		switch {
		case p.metadata.excluded[name]:
			stats.Omit("excluded")
		case !explicit && p.metadata.mode == "named":
			continue
		case !validMetadataKey(k):
			stats.Omit("invalid")
		case isHardDeniedLogField(k) || (!p.metadataRecord[k] && privateMetadataKey(k)):
			stats.Omit("denied")
		case p.metadata.declared[name] != "" && p.metadata.declared[name] != k:
			stats.Omit("collision")
		default:
			counts[name]++
			fields = append(fields, metadataField{key: k, name: name, explicit: explicit, raw: value})
		}
	}
	slices.SortFunc(fields, func(a, b metadataField) int {
		if a.explicit != b.explicit {
			if a.explicit {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.key, b.key)
	})
	remaining := p.metadata.limits
	for _, f := range fields {
		if counts[f.name] > 1 {
			stats.Omit("collision")
			continue
		}
		p.selectMetadataField(f, &remaining, lr, stats)
	}
}

// The decoder has validated the JSON. Keep number literals exact, including
// large integers that would lose precision in a float64 round trip.
func metadataScalar(raw json.RawMessage) (string, string) {
	switch raw[0] {
	case '{', '[', 'n':
		return "", "non_scalar"
	case '"':
		var v string
		if !utf8.Valid(raw) || json.Unmarshal(raw, &v) != nil {
			return "", "invalid"
		}
		return v, ""
	default:
		return string(raw), ""
	}
}

func (p fieldPolicy) selectMetadataField(f metadataField, remaining *metadataLimits, lr *model.LogRecord, stats *source.MetadataStats) {
	value, reason := metadataScalar(f.raw)
	if reason != "" {
		stats.Omit(reason)
		return
	}
	prefixed := metadataPrefix + f.name
	record := prefixed
	if p.metadataRecord[f.key] {
		record = f.key
	}
	n := len(record) + len(value)
	if p.metadata.indexed[f.key] {
		n += len(prefixed) + len(value)
	}
	_, inRecord := lr.RecordAttributes[record]
	_, inIndex := lr.IndexedAttributes[record]
	switch {
	case inRecord || inIndex:
		stats.Omit("collision")
	case len(value) > remaining.valueBytes:
		stats.Omit("value_bytes")
	case remaining.fields == 0:
		stats.Omit("field_limit")
	case n > remaining.totalBytes:
		stats.Omit("total_bytes")
	default:
		lr.RecordAttributes[record] = value
		if p.metadata.indexed[f.key] {
			if lr.IndexedAttributes == nil {
				lr.IndexedAttributes = map[string]string{}
			}
			lr.IndexedAttributes[prefixed] = value
		}
		if f.key == p.metadataTraceID {
			lr.TraceID, _ = parseTraceID(value)
		}
		remaining.fields--
		remaining.totalBytes -= n
		if stats != nil {
			stats.SelectedBytes += n
		}
	}
}
