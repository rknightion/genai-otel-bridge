// SPDX-License-Identifier: Apache-2.0

package portkey

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

// A custom operational projection must still fetch the metadata column in
// both enabled modes. Even when the server supplies it unasked, off ignores it.
func TestLogsMetadataExportProjection(t *testing.T) {
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	for _, mode := range []string{"all", "named", "off"} {
		t.Run(mode, func(t *testing.T) {
			f := newFakeExport(t, 1, func(int) string {
				return `{"id":"r1","metadata":{"feature":"search"}}` + "\n"
			})
			l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{
				"requested_data": "id", "extra_record_fields": "", "metadata_mode": mode,
			}), now)
			rows, _ := drive(t, l, model.Watermark{Time: now.Add(-time.Hour)}, 10)
			requested := f.checkRequestedData(t, mode != "off")
			want := []string{"id"}
			if mode != "off" {
				want = append(want, "metadata")
			}
			slices.Sort(requested)
			if !slices.Equal(requested, want) {
				t.Fatalf("requested_data = %v, want %v", requested, want)
			}
			attrs := map[string]string{"source": "portkey", "id": "r1"}
			if mode == "all" {
				attrs["portkey_meta_feature"] = "search"
			}
			if len(rows) != 1 || !maps.Equal(rows[0].RecordAttributes, attrs) || len(rows[0].IndexedAttributes) != 0 {
				t.Fatalf("unexpected metadata selection: %+v", rows)
			}
		})
	}
}

// Exercise a full export with no metadata settings. A producer-added key must
// appear without changing the request, the labels or the metric series.
func TestLogsMetadataAutomaticExport(t *testing.T) {
	f := newFakeExport(t, 3, func(int) string {
		return `{"id":"r1","ai_model":"m","metadata":{` +
			`"feature":"search","cache.hit":true,"big":9007199254740993,"rate":1.0e-5,` +
			`"owner":"x","RITM-number":"x","data.classification":"x","_user":"x","error":"x","S3-URLs":"x",` +
			`"prompt":"x","GEN_AI.Prompt.0.content":"x","input-value":"x","completion":"x","portkeyHeaders":"x",` +
			`"nested":{"feature":"x"},"list":["x"],"empty":null}}` + "\n" +
			`{"id":"r2","portkey_meta_feature":"fake","metadata":null}` + "\n" +
			`{"id":"r3","portkey_meta_feature":"fake"}` + "\n"
	})
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	var chunks []source.MetadataStats
	l := mkLogsLoopDeps(t, logsCfg(f.srv, nil), source.Deps{
		OnMetadata: func(loop, instance string, stats source.MetadataStats) {
			if loop != "logs_export" || instance != "pk-test" {
				t.Fatalf("unexpected metadata attribution %q %q", loop, instance)
			}
			chunks = append(chunks, stats)
		},
	}, now)
	rows, _ := drive(t, l, model.Watermark{Time: now.Add(-time.Hour)}, 10)
	if len(rows) != 3 {
		t.Fatalf("got %d records, want three", len(rows))
	}
	want := map[string]string{
		"source": "portkey", "id": "r1", "portkey_meta_feature": "search", "portkey_meta_cache_hit": "true",
		"portkey_meta_big": "9007199254740993", "portkey_meta_rate": "1.0e-5",
	}
	if !maps.Equal(rows[0].RecordAttributes, want) || !maps.Equal(rows[0].IndexedAttributes, map[string]string{"ai_model": "m"}) || rows[0].Body != "" {
		t.Fatalf("wrong automatic selection: %+v", rows[0])
	}
	for i, row := range rows[1:] {
		if !maps.Equal(row.RecordAttributes, map[string]string{"source": "portkey", "id": "r" + strconv.Itoa(i+2)}) || len(row.IndexedAttributes) != 0 {
			t.Fatalf("missing metadata changed the base record: %+v", row)
		}
	}
	requested := f.checkRequestedData(t, true)
	if slices.Contains(l.IndexedKeys(), "metadata") {
		t.Fatal("raw metadata column appeared in stream labels")
	}
	for _, key := range []string{"feature", "portkey_meta_feature", "portkeyHeaders"} {
		if slices.Contains(requested, key) || slices.Contains(l.IndexedKeys(), key) {
			t.Fatalf("automatic selector %q appeared in export request or stream labels", key)
		}
	}
	bytes := len("portkey_meta_featuresearchportkey_meta_cache_hittrueportkey_meta_big9007199254740993portkey_meta_rate1.0e-5")
	if len(chunks) != 1 || chunks[0].SelectedBytes != bytes || !maps.Equal(chunks[0].Omitted, map[string]int{"denied": 11, "non_scalar": 3}) {
		t.Fatalf("chunk accounting = %+v, want %d selected bytes and 14 omissions", chunks, bytes)
	}
}

// Exclusion and off must suppress even a valid trace and a configured label.
// Only changes to effective indexed destinations affect checkpoint identity.
func TestLogsMetadataModesAndFingerprint(t *testing.T) {
	const uuid = "00112233-4455-6677-8899-aabbccddeeff"
	f := newFakeExport(t, 1, func(int) string {
		return `{"id":"r1","portkey_meta_team":"forged","metadata":{"team":"alpha","new":"other","ref-id":"` + uuid + `","error":"ok"}}` + "\n"
	})
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)
	base := mkLogsLoop(t, logsCfg(f.srv, nil), now)
	for _, mode := range []string{"named", "off", "excluded", "limited"} {
		t.Run(mode, func(t *testing.T) {
			settings := map[string]string{
				"metadata_mode": "named", "metadata_record_fields": "error",
				"metadata_trace_id_field": "ref-id", "metadata_indexed_fields": "team",
			}
			want := map[string]string{"source": "portkey", "id": "r1"}
			var wantIndex map[string]string
			var omitted map[string]int
			var selected int
			switch mode {
			case "named":
				want["error"], want["ref-id"], want["portkey_meta_team"] = "ok", uuid, "alpha"
				wantIndex = map[string]string{"portkey_meta_team": "alpha"}
				selected = len("errorok") + len("ref-id"+uuid) + 2*len("portkey_meta_teamalpha")
			case "off":
				settings["metadata_mode"] = "off"
			case "excluded":
				settings["metadata_exclude_fields"] = "ref.id, team, error"
				omitted = map[string]int{"excluded": 3}
			case "limited":
				settings["metadata_max_fields"] = "1"
				want["error"] = "ok"
				selected = len("errorok")
				omitted = map[string]int{"field_limit": 2}
			}
			var stats source.MetadataStats
			l := mkLogsLoopDeps(t, logsCfg(f.srv, settings), source.Deps{
				OnMetadata: func(_, _ string, s source.MetadataStats) { stats = s },
				OnDataIncomplete: func(_, _ string, r source.IncompleteReason) {
					t.Errorf("unexpected incomplete reason for %s: %s", mode, r)
				},
			}, now)
			rows, _ := drive(t, l, model.Watermark{Time: now.Add(-time.Hour)}, 10)
			if len(rows) != 1 || !maps.Equal(rows[0].RecordAttributes, want) || !maps.Equal(rows[0].IndexedAttributes, wantIndex) {
				t.Fatalf("unexpected attributes in %s: %+v", mode, rows)
			}
			if (len(rows[0].TraceID) == 16) != (mode == "named") {
				t.Fatalf("unexpected trace in %s: %x", mode, rows[0].TraceID)
			}
			if stats.SelectedBytes != selected || !maps.Equal(stats.Omitted, omitted) {
				t.Fatalf("unexpected accounting in %s: %+v", mode, stats)
			}
			promoted := mode == "named" || mode == "limited"
			if (l.Key() != base.Key()) != promoted || slices.Contains(l.IndexedKeys(), "portkey_meta_team") != promoted {
				t.Fatalf("checkpoint does not match effective promotion in %s: %v", mode, l.IndexedKeys())
			}
			requested := f.checkRequestedData(t, mode != "off")
			for _, key := range []string{"team", "error", "ref-id", "portkey_meta_team"} {
				if slices.Contains(requested, key) {
					t.Fatalf("metadata selector %q appeared in the export request: %v", key, requested)
				}
			}
		})
	}
}

func TestLogsMetadataCollisionsAndOrder(t *testing.T) {
	f := newFakeExport(t, 0, nil)
	l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{
		"metadata_max_fields": "3", "metadata_record_fields": "z", "metadata_indexed_fields": "zone.id",
	}), time.Time{})
	for _, fields := range []string{
		`"b":2,"dup":1,"dup":2,"z":3,"a":1,"zone.id":"ok","zone_id":"fake","x.y":1,"x-y":2,"":0`,
		`"":0,"x-y":2,"x.y":1,"zone_id":"fake","zone.id":"ok","a":1,"z":3,"dup":2,"dup":1,"b":2`,
	} {
		var stats source.MetadataStats
		r := l.policy.stripWithStats(rawRecord(t, `{"metadata":{`+fields+`}}`), time.Time{}, &stats)
		want := map[string]string{"source": "portkey", "z": "3", "portkey_meta_zone_id": "ok", "portkey_meta_a": "1"}
		if !maps.Equal(r.RecordAttributes, want) || !maps.Equal(r.IndexedAttributes, map[string]string{"portkey_meta_zone_id": "ok"}) {
			t.Fatalf("unstable selection: %+v", r)
		}
		if !maps.Equal(stats.Omitted, map[string]int{"collision": 5, "field_limit": 1, "invalid": 1}) {
			t.Fatalf("wrong omissions: %+v", stats)
		}
	}
	for _, row := range []string{
		`{"portkey_meta_zone_id":"fake","metadata":{"zone-id":"fake"}}`,
		`{"portkey_meta_zone_id":"fake","metadata":{"zone.id":"x","zone.id":"y"}}`,
	} {
		r := l.policy.strip(rawRecord(t, row), time.Time{})
		if len(r.IndexedAttributes) != 0 || !maps.Equal(r.RecordAttributes, map[string]string{"source": "portkey"}) {
			t.Fatalf("ambiguous or top-level column supplied a promoted key: %+v", r)
		}
	}
}

func TestLogsMetadataUTF8AndPromotionBudget(t *testing.T) {
	f := newFakeExport(t, 0, nil)
	cost := len("teaméportkey_meta_teamé")
	for _, limit := range []int{cost - 1, cost} {
		l := mkLogsLoop(t, logsCfg(f.srv, map[string]string{
			"metadata_max_total_bytes": strconv.Itoa(limit), "metadata_max_value_bytes": "2",
			"metadata_indexed_fields": "team", "metadata_record_fields": "team",
		}), time.Time{})
		raw := rawRecord(t, `{"id":"kept","metadata":{"team":"é","too_big":"€","invalid":"`+string([]byte{0xff})+`"}}`)
		var stats source.MetadataStats
		r := l.policy.stripWithStats(raw, time.Time{}, &stats)
		want := map[string]string{"source": "portkey", "id": "kept"}
		omitted := map[string]int{"value_bytes": 1, "invalid": 1}
		var labels map[string]string
		selected := 0
		if limit < cost {
			omitted["total_bytes"] = 1
		} else {
			want["team"] = "é"
			labels = map[string]string{"portkey_meta_team": "é"}
			selected = cost
		}
		if !maps.Equal(r.RecordAttributes, want) || !maps.Equal(r.IndexedAttributes, labels) || !maps.Equal(stats.Omitted, omitted) || stats.SelectedBytes != selected {
			t.Fatalf("limit %d: unexpected selection: %+v, %+v", limit, r, stats)
		}
	}
}

func TestLogsMetadataDefaultLimits(t *testing.T) {
	f := newFakeExport(t, 0, nil)
	l := mkLogsLoop(t, logsCfg(f.srv, nil), time.Time{})
	for _, tc := range []struct {
		valueSize, keep int
		reason          string
	}{
		{1, 64, "field_limit"},
		{512, 31, "total_bytes"},
		{513, 0, "value_bytes"},
	} {
		fields := map[string]string{}
		for i := 100; i < 170; i++ {
			fields[strconv.Itoa(i)] = strings.Repeat("x", tc.valueSize)
		}
		encoded, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		var stats source.MetadataStats
		r := l.policy.stripWithStats(map[string]json.RawMessage{"metadata": encoded}, time.Time{}, &stats)
		if len(r.RecordAttributes) != tc.keep+1 || stats.Omitted[tc.reason] != 70-tc.keep {
			t.Fatalf("unexpected default limit for %d-byte values: kept %d and stats %+v", tc.valueSize, len(r.RecordAttributes)-1, stats)
		}
		for i := 100; i < 100+tc.keep; i++ {
			if r.RecordAttributes["portkey_meta_"+strconv.Itoa(i)] != fields[strconv.Itoa(i)] {
				t.Fatalf("missing selected field %d", i)
			}
		}
	}
}
