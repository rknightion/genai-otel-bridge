// SPDX-License-Identifier: Apache-2.0

package langsmith

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/source"
)

func FuzzLangSmithRunsStrip(f *testing.F) {
	f.Add([]byte(`{"id":"run-1","trace_id":"tr-1","session_id":"sess-1","run_type":"llm","status":"success","start_time":"2026-06-19T13:22:24.560930","total_tokens":42,"total_cost":"0.0042","inputs":{"prompt":"secret"},"outputs":{"completion":"secret"},"inputs_preview":"secret","outputs_preview":"secret","gen_ai.input.messages":"secret","gen_ai.output.messages":"secret","gen_ai.system_instructions":"secret","name":"leaky-name"}`))
	f.Add([]byte(`{"status":"error","run_type":"chain","start_time":"2026-06-19T13:22:24Z","tags":["a","b"],"total_cost":null}`))
	f.Add([]byte(`{"status":"timeout","start_time":"","tags":["ok",{"nested":"drop"}]}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))

	fallback := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	defaults := defaultRunsFieldPolicy()
	withRecord := defaults
	withRecord.record = source.WithExtraLogFields(withRecord.record, "tags")
	withIndexed := defaults
	withIndexed.indexed = source.WithExtraLogFields(withIndexed.indexed, "trace_tier")
	policies := []runsFieldPolicy{defaults, withRecord, withIndexed}

	f.Fuzz(func(t *testing.T, data []byte) {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
			return
		}
		for _, pol := range policies {
			lr := pol.strip(raw, fallback)
			if lr.Body != "" {
				t.Fatalf("strip set Body=%q; must remain empty", lr.Body)
			}
			if lr.Timestamp.IsZero() {
				t.Fatalf("strip returned zero Timestamp")
			}
			if lr.Severity != "INFO" && lr.Severity != "ERROR" {
				t.Fatalf("unexpected Severity %q", lr.Severity)
			}
			if lr.RecordAttributes[source.LogSourceKey] != sourceAttrValue {
				t.Fatalf("source attr = %q, want %q", lr.RecordAttributes[source.LogSourceKey], sourceAttrValue)
			}
			for k := range lr.IndexedAttributes {
				if !pol.indexed[k] {
					t.Fatalf("indexed attribute %q escaped allow-list", k)
				}
				if source.IsContentFloorKey(k) || isHardDeniedRunsField(k) {
					t.Fatalf("content-floor key %q leaked into IndexedAttributes", k)
				}
			}
			for k := range lr.RecordAttributes {
				if k == source.LogSourceKey {
					continue
				}
				if !pol.record[k] {
					t.Fatalf("record attribute %q escaped allow-list", k)
				}
				if source.IsContentFloorKey(k) || isHardDeniedRunsField(k) {
					t.Fatalf("content-floor key %q leaked into RecordAttributes", k)
				}
			}
		}
	})
}

func FuzzLangSmithMoneyUnmarshal(f *testing.F) {
	f.Add([]byte(`0.0042`))
	f.Add([]byte(`"0.0042"`))
	f.Add([]byte(`null`))
	f.Add([]byte(`""`))
	f.Add([]byte(`"NaN"`))
	f.Add([]byte(`"Inf"`))
	f.Add([]byte(`"-Inf"`))
	f.Add([]byte(`1e9999`))
	f.Add([]byte(`"1e9999"`))
	f.Add([]byte(`{"nested":1}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var m money
		err := m.UnmarshalJSON(data)
		if err != nil {
			return
		}
		if m.set && (math.IsNaN(m.v) || math.IsInf(m.v, 0)) {
			t.Fatalf("money.UnmarshalJSON(%q) accepted non-finite value %v", data, m.v)
		}
	})
}

func FuzzLangSmithParseRunTime(f *testing.F) {
	f.Add([]byte(`"2026-06-19T13:22:24.560930"`))
	f.Add([]byte(`"2026-06-19T13:22:24"`))
	f.Add([]byte(`"2026-06-19T13:22:24.560930+02:00"`))
	f.Add([]byte(`null`))
	f.Add([]byte(`""`))
	f.Add([]byte(`12345`))

	f.Fuzz(func(t *testing.T, data []byte) {
		ts, ok := parseRunTime(json.RawMessage(data))
		if !ok {
			return
		}
		if ts.Location() != time.UTC {
			t.Fatalf("parseRunTime(%q) location = %v, want UTC", data, ts.Location())
		}
	})
}
