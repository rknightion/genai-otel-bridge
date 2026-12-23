// SPDX-License-Identifier: Apache-2.0

package source

import (
	"bytes"
	"encoding/json"
	"strconv"

	"github.com/rknightion/genai-otel-bridge/internal/model"
)

// LogFieldSet makes a set of exact field names, without normalising them.
func LogFieldSet(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

// WithExtraLogFields adds validated opt-ins to one tier without mutating the default set.
// The caller chooses the tier and checks the vendor's content policy.
func WithExtraLogFields(fields map[string]bool, extra ...string) map[string]bool {
	if len(extra) == 0 {
		return fields
	}
	out := LogFieldSet(extra...)
	for k := range fields {
		out[k] = true
	}
	return out
}

// LogSourceKey is the record attribute that identifies the vendor that produced the log.
const LogSourceKey = "source"

// StampLogSource records the vendor type, never a value derived from the upstream record.
func StampLogSource(lr *model.LogRecord, vendor string) {
	if lr.RecordAttributes == nil {
		lr.RecordAttributes = map[string]string{}
	}
	lr.RecordAttributes[LogSourceKey] = vendor
}

// LogScalarString renders a single JSON string, number or bool for a log attribute.
// Objects, arrays and null are not scalars; callers decide whether to handle lists separately.
func LogScalarString(raw json.RawMessage) (string, bool) {
	// Unmarshalling null into a string would otherwise succeed with an empty value.
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return strconv.FormatFloat(f, 'f', -1, 64), true
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return strconv.FormatBool(b), true
	}
	return "", false
}
