// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/source"
)

func FuzzPortkeyLogsStrip(f *testing.F) {
	f.Add([]byte(`{"ai_org":"openai","ai_model":"gpt-4o","response_status_code":200,"id":"rec-1","trace_id":"550e8400-e29b-41d4-a716-446655440000","created_at":"2026-06-18T14:23:45Z","cost":0.01,"total_units":42,"metadata":{"correlation_id":"550e8400-e29b-41d4-a716-446655440000","owner":"redacted","gen_ai.prompt":"secret"},"portkeyHeaders":{"x-portkey-api-key":"secret"},"request":{"messages":[{"role":"user","content":"secret"}]}}`))
	f.Add([]byte(`{"created_at":"Thu Jun 18 2026 14:23:45 GMT+0000 (Coordinated Universal Time)","ai_org":null,"response_status_code":["nested"],"metadata":"not-an-object"}`))
	f.Add([]byte(`{"gen_ai.prompt":"leak","gen_ai.completion":"leak","gen_ai.input.messages":"leak","gen_ai.output.messages":"leak","gen_ai.system_instructions":"leak","inputs":"leak","outputs":"leak"}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))

	fallback := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	policies := []fieldPolicy{
		defaultLogFieldPolicy(),
		defaultLogFieldPolicy().withMetadataFields([]string{"correlation_id", "gen_ai.prompt"}, "correlation_id"),
		defaultLogFieldPolicy().withTraceIDField("trace_id"),
	}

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
			if lr.RecordAttributes[source.LogSourceKey] != sourceAttrValue {
				t.Fatalf("source attr = %q, want %q", lr.RecordAttributes[source.LogSourceKey], sourceAttrValue)
			}
			for k := range lr.IndexedAttributes {
				if !pol.indexed[k] {
					t.Fatalf("indexed attribute %q escaped allow-list", k)
				}
				if source.IsContentFloorKey(k) || isHardDeniedLogField(k) {
					t.Fatalf("content-floor key %q leaked into IndexedAttributes", k)
				}
			}
			for k := range lr.RecordAttributes {
				if k == source.LogSourceKey {
					continue
				}
				if !pol.record[k] && !pol.metadataRecord[k] {
					t.Fatalf("record attribute %q escaped allow-list", k)
				}
				if source.IsContentFloorKey(k) || isHardDeniedLogField(k) {
					t.Fatalf("content-floor key %q leaked into RecordAttributes", k)
				}
			}
			if lr.TraceID != nil {
				if len(lr.TraceID) != 16 {
					t.Fatalf("TraceID length = %d, want 16", len(lr.TraceID))
				}
				if bytes.Equal(lr.TraceID, make([]byte, 16)) {
					t.Fatalf("TraceID is all-zero")
				}
			}
		}
	})
}

func FuzzPortkeyGraphDerive(f *testing.F) {
	f.Add([]byte(`{"data_points":[{"timestamp":"2026-06-18T12:01:00Z","total":10,"total_request_units":6,"total_response_units":4,"avg":120.5,"p50":100,"p90":200,"p99":300}]}`), "requests", true)
	f.Add([]byte(`{"data_points":[{"timestamp":"2026-06-18T12:01:00Z","avg":50,"p50":40,"p90":80,"p99":95}]}`), "latency", false)
	f.Add([]byte(`{"data_points":[{"timestamp":"2026-06-18T12:01:00Z","total":150,"total_request_units":100,"total_response_units":50}]}`), "tokens", true)
	f.Add([]byte(`{"is_quota_exceeded":true,"data_points":[]}`), "cost", true)
	f.Add([]byte(`{"data_points":[{"timestamp":"bad-ts","total":1}]}`), "errors", true)

	since := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	cutoff := since.Add(15 * time.Minute)
	validGraphs := map[string]bool{"requests": true, "cost": true, "tokens": true, "latency": true, "errors": true, "users": true}

	f.Fuzz(func(t *testing.T, body []byte, graph string, startSemantics bool) {
		if !validGraphs[graph] {
			graph = "requests"
		}
		var gr graphResponse
		if err := json.Unmarshal(body, &gr); err != nil {
			return
		}
		samples, err := derive(map[string]graphResponse{graph: gr}, "portkey_api", since, cutoff, time.Minute, startSemantics)
		if err != nil {
			return
		}
		for _, s := range samples {
			if math.IsNaN(s.Value) || math.IsInf(s.Value, 0) {
				t.Fatalf("non-finite sample value %v for %s", s.Value, s.Name)
			}
			if !s.Timestamp.After(since) || s.Timestamp.After(cutoff) {
				t.Fatalf("sample timestamp %s outside (%s, %s]", s.Timestamp, since, cutoff)
			}
		}
	})
}

func FuzzPortkeyExportParsers(f *testing.F) {
	f.Add([]byte("line1\nline2\n"), "bytes 10-20/30", "550e8400-e29b-41d4-a716-446655440000", 64)
	f.Add([]byte("unterminated-long-line"), "bytes */1234", "00000000000000000000000000000000", 8)
	f.Add([]byte(""), "bytes -5-10/20", "not-a-uuid", 16)
	f.Add([]byte("\n\n\n"), "bytes */-1", "550e8400e29b41d4a716446655440000", 4)

	f.Fuzz(func(t *testing.T, stream []byte, header, traceStr string, limit int) {
		if limit < 1 {
			limit = 1
		}
		if limit > 4096 {
			limit = 4096
		}
		if start, _, _, ok := parseContentRange(header); ok && start < 0 {
			t.Fatalf("parseContentRange(%q) returned negative start %d", header, start)
		}
		if n, ok := contentRangeUnsatisfiedTotal(header); ok && n < 0 {
			t.Fatalf("contentRangeUnsatisfiedTotal(%q) returned negative %d", header, n)
		}
		if tid, ok := parseTraceID(traceStr); ok {
			if len(tid) != 16 || bytes.Equal(tid, make([]byte, 16)) {
				t.Fatalf("parseTraceID(%q) returned invalid id %x", traceStr, tid)
			}
		}
		_, _ = parseExportTime(json.RawMessage(stream))
		_, _ = source.LogScalarString(json.RawMessage(stream))

		br := bufio.NewReaderSize(bytes.NewReader(stream), 32)
		var totalConsumed int
		for {
			line, tooLong, consumed, err := readLine(br, limit)
			totalConsumed += consumed
			if errors.Is(err, io.EOF) {
				if len(line) > 0 && !tooLong && len(line) > limit {
					t.Fatalf("EOF line length %d exceeded limit %d", len(line), limit)
				}
				break
			}
			if err != nil {
				t.Fatalf("unexpected readLine error: %v", err)
			}
			if !tooLong && len(line) > limit {
				t.Fatalf("line length %d exceeded limit %d without tooLong", len(line), limit)
			}
			if consumed <= 0 {
				t.Fatalf("readLine made no progress (consumed=%d)", consumed)
			}
		}
		if totalConsumed != len(stream) {
			t.Fatalf("readLine consumed %d bytes, want %d", totalConsumed, len(stream))
		}
	})
}
