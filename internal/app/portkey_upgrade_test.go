// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"net"
	"testing"

	"github.com/rknightion/genai-otel-bridge/internal/coordinate"
	"github.com/rknightion/genai-otel-bridge/internal/emit"
	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/schedule"
)

// Fail the first delivery after the guard, leaving its download uncommitted.
type retryLogEmitter struct{ attempts []model.LogRecord }

func (e *retryLogEmitter) Emit(_ context.Context, b model.Batch) error {
	e.attempts = append(e.attempts, b.Logs...)
	if len(e.attempts) == 1 {
		return &emit.RetryableError{Status: 503}
	}
	return nil
}

func TestPortkeyMetadataUpgradeResumesExport(t *testing.T) {
	f := newFakeLogsExport(t)
	const id = "00112233-4455-6677-8899-aabbccddeeff"
	f.record = `{"id":"r1","metadata":{"correlation_id":"` + id + `","feature":"search"}}` + "\n"
	host, _, err := net.SplitHostPort(f.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cfg := logsExportConfig(f.URL, host)
	ctx := coordinate.WithEpoch(t.Context(), 1)
	cp := assemblyCheckpointer(t)
	sink := &retryLogEmitter{}
	ef, tf := fixedFactories(sink, schedule.NoopMetrics{})
	build := func() schedule.LoopSpec {
		t.Helper()
		a, err := Build(ctx, cfg, cp, coordinate.Noop{}, ef, tf, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Specs()) != 1 {
			t.Fatalf("got %d loops, want one export", len(a.Specs()))
		}
		return a.Specs()[0]
	}
	since := func(sp schedule.LoopSpec) model.Watermark {
		t.Helper()
		w, err := sp.Runner.Since(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}

	// The legacy selectors still name only correlation_id.
	legacy := build()
	var saved model.Watermark
	for i := 0; i < 12 && len(sink.attempts) == 0; i++ {
		saved = since(legacy)
		cycleOnce(t, legacy)
	}
	if len(sink.attempts) != 1 || sink.attempts[0].RecordAttributes["portkey_meta_feature"] != "search" ||
		sink.attempts[0].RecordAttributes["correlation_id"] != id {
		t.Fatalf("legacy configuration lost discovered or named fields: %+v", sink.attempts)
	}

	settings := cfg.Sources[0].Loops["logs_export"].Settings
	settings["metadata_mode"] = "named"
	named := build()
	resume := since(named)
	if saved.Cursor == "" || resume != saved {
		t.Fatalf("named mode resumed at %+v, want pending download %+v", resume, saved)
	}
	cycleOnce(t, named)
	if len(sink.attempts) != 2 || sink.attempts[1].RecordAttributes["correlation_id"] != id {
		t.Fatalf("retry lost the bare selector: %+v", sink.attempts)
	}
	for _, key := range []string{"feature", "portkey_meta_feature"} {
		_, record := sink.attempts[1].RecordAttributes[key]
		_, indexed := sink.attempts[1].IndexedAttributes[key]
		if record || indexed {
			t.Fatalf("named mode retained %s on retry", key)
		}
	}
	if after := since(named); after.Cursor != "" || !after.Time.After(saved.Time) {
		t.Fatalf("retry did not commit the export: %+v", after)
	}

	settings["metadata_indexed_fields"] = "feature"
	if w := since(build()); w != (model.Watermark{}) {
		t.Fatalf("new indexed schema reused the old checkpoint: %+v", w)
	}
}
