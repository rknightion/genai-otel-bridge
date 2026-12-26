// SPDX-License-Identifier: Apache-2.0

package otlp

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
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

func referenceLabelKey(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%d:%s%d:%s", len(k), k, len(m[k]), m[k])
	}
	return b.String()
}

func TestLabelKeyMatchesFormatContract(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		want   string
	}{
		{"nil", nil, ""},
		{"empty", map[string]string{}, ""},
		{"empty-key-and-val", map[string]string{"": ""}, "0:0:"},
		{"single", map[string]string{"ai_model": "gpt-5"}, "8:ai_model5:gpt-5"},
		{"utf8-byte-len", map[string]string{"clé": "valé"}, "4:clé5:valé"},
		{"two-unsorted", map[string]string{"b": "2", "a": "10"}, "1:a2:101:b1:2"},
		{"collision-a", map[string]string{"a": "b;c=d"}, "1:a5:b;c=d"},
		{"collision-b", map[string]string{"a": "b", "c": "d"}, "1:a1:b1:c1:d"},
		{"eight-keys", map[string]string{
			"k8": "v8", "k1": "v1", "k5": "v5", "k3": "v3",
			"k7": "v7", "k2": "v2", "k6": "v6", "k4": "v4",
		}, ""},
		{"twelve-keys", map[string]string{
			"k12": "v12", "k01": "v01", "k11": "v11", "k02": "v02",
			"k10": "v10", "k03": "v03", "k09": "v09", "k04": "v04",
			"k08": "v08", "k05": "v05", "k07": "v07", "k06": "v06",
		}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := labelKey(tc.labels)
			want := referenceLabelKey(tc.labels)
			if got != want {
				t.Fatalf("labelKey(%v) = %q, want %q", tc.labels, got, want)
			}
			if tc.want != "" && got != tc.want {
				t.Fatalf("labelKey(%v) = %q, want %q", tc.labels, got, tc.want)
			}
		})
	}
}

func BenchmarkLabelKey(b *testing.B) {
	cases := []struct {
		name   string
		labels map[string]string
	}{
		{"single", map[string]string{"ai_model": "gpt-5"}},
		{"two", map[string]string{"dimension": "example", "variant": "1042"}},
		{"ten", map[string]string{
			"k01": "v01", "k02": "v02", "k03": "v03", "k04": "v04", "k05": "v05",
			"k06": "v06", "k07": "v07", "k08": "v08", "k09": "v09", "k10": "v10",
		}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = labelKey(tc.labels)
			}
		})
	}
}

func BenchmarkEncodeLogsIndexedFewTies(b *testing.B) {
	logs := make([]model.LogRecord, labelSortBatchSize)
	ts := time.Unix(1_700_000_000, 0).UTC()
	for i := range logs {
		id := (73*i + 64) % labelSortBatchSize
		logs[i] = model.LogRecord{
			Timestamp:         ts.Add(time.Duration(max(id, 1)) * time.Second),
			Severity:          "INFO",
			IndexedAttributes: map[string]string{"dimension": "example", "variant": strconv.Itoa(1000 + id%4)},
			RecordAttributes:  map[string]string{"trace": strconv.Itoa(1000 + id)},
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := EncodeLogs(nil, logs); err != nil {
			b.Fatal(err)
		}
	}
}
