// SPDX-License-Identifier: Apache-2.0

package otlp

import (
	"strconv"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/model"
)

const labelSortBatchSize = 128

// Build equivalent metric and log batches: either every record reaches the label
// tiebreaker, or only one pair shares the preceding sort fields.
func labelSortCases(fewTies bool) []struct {
	name   string
	encode func() ([]byte, error)
} {
	samples := make([]model.Sample, labelSortBatchSize)
	logs := make([]model.LogRecord, labelSortBatchSize)
	ts := time.Unix(1_700_000_000, 0).UTC()
	for i := range samples {
		// Scramble the order to exercise swaps, keeping label values equally wide.
		id := (73*i + 64) % labelSortBatchSize
		labels := map[string]string{"dimension": "example", "variant": strconv.Itoa(1000 + id)}
		name, at := "synthetic_metric", ts
		if fewTies {
			// IDs 0 and 1 share a primary key; the rest are distinct.
			key := max(id, 1)
			name += strconv.Itoa(1000 + key)
			at = ts.Add(time.Duration(key) * time.Second)
		}
		samples[i] = model.Sample{Name: name, Kind: model.Gauge, Labels: labels, Timestamp: ts}
		logs[i] = model.LogRecord{Timestamp: at, Severity: "INFO", RecordAttributes: labels}
	}
	return []struct {
		name   string
		encode func() ([]byte, error)
	}{
		{"metrics", func() ([]byte, error) { return Encode(nil, samples) }},
		{"logs", func() ([]byte, error) { return EncodeLogs(nil, logs) }},
	}
}

func TestEncoderLabelSortAllocationBudget(t *testing.T) {
	// Leave room for protobuf and label encoding, but not for rebuilding keys
	// at every comparison in the tie-heavy batches.
	const budget = 32 * labelSortBatchSize
	for _, tc := range labelSortCases(false) {
		t.Run(tc.name, func(t *testing.T) {
			allocs := testing.AllocsPerRun(5, func() {
				if _, err := tc.encode(); err != nil {
					t.Fatal(err)
				}
			})
			if allocs > budget {
				t.Errorf("allocations exceed tie-heavy batch budget: got %.0f, want at most %d", allocs, budget)
			}
		})
	}
}

func BenchmarkEncoderLabelSort(b *testing.B) {
	for _, batch := range []struct {
		name    string
		fewTies bool
	}{{"tie-heavy", false}, {"few-ties", true}} {
		b.Run(batch.name, func(b *testing.B) {
			for _, tc := range labelSortCases(batch.fewTies) {
				b.Run(tc.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						if _, err := tc.encode(); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}
