// SPDX-License-Identifier: Apache-2.0

package file

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/rknightion/genai-otel-bridge/internal/checkpoint"
	"github.com/rknightion/genai-otel-bridge/internal/model"
)

type fileStoreMachine struct {
	path  string
	store *Store
	keys  []model.CheckpointKey
	model map[string]model.Watermark
}

func (m *fileStoreMachine) Save(t *rapid.T) {
	key := rapid.SampledFrom(m.keys).Draw(t, "key")
	var ts time.Time
	switch rapid.IntRange(0, 4).Draw(t, "ts_kind") {
	case 0:
		// Zero watermark (cursor-only progress).
		ts = time.Time{}
	case 1:
		// Unencodable out-of-range year.
		ts = time.Date(10_500, 1, 1, 0, 0, 0, 0, time.UTC)
	default:
		sec := rapid.Int64Range(0, 1_000).Draw(t, "sec")
		ts = time.Unix(1_700_000_000+sec, 0).UTC()
	}
	wm := model.Watermark{
		Time:   ts,
		Cursor: rapid.SampledFrom([]string{"", "c1", "c2", "c3"}).Draw(t, "cursor"),
		Epoch:  rapid.Int64Range(0, 5).Draw(t, "epoch"),
	}

	prev := m.model[key.String()]
	encErr := checkpoint.CheckEncodable(wm)
	monoErr := checkpoint.CheckMonotonic(prev, wm)

	err := m.store.Save(context.Background(), key, wm)
	switch {
	case encErr != nil:
		if !errors.Is(err, checkpoint.ErrUnencodable) {
			t.Fatalf("Save(%s, %+v) = %v, want ErrUnencodable", key, wm, err)
		}
	case monoErr != nil:
		if !errors.Is(err, checkpoint.ErrStaleWrite) {
			t.Fatalf("Save(%s, %+v) = %v, want ErrStaleWrite (stored=%+v)", key, wm, err, prev)
		}
	default:
		if err != nil {
			t.Fatalf("Save(%s, %+v) unexpected error: %v (stored=%+v)", key, wm, err, prev)
		}
		// Monotonicity invariants on every accepted transition.
		if wm.Epoch < prev.Epoch {
			t.Fatalf("epoch regressed: %d < %d", wm.Epoch, prev.Epoch)
		}
		if wm.Time.Before(prev.Time) {
			t.Fatalf("time regressed: %s < %s", wm.Time, prev.Time)
		}
		m.model[key.String()] = model.Watermark{Time: wm.Time.UTC(), Cursor: wm.Cursor, Epoch: wm.Epoch}
	}
}

func (m *fileStoreMachine) Load(t *rapid.T) {
	key := rapid.SampledFrom(m.keys).Draw(t, "key")
	got, err := m.store.Load(context.Background(), key)
	if err != nil {
		t.Fatalf("Load(%s): %v", key, err)
	}
	want := m.model[key.String()]
	if !got.Time.Equal(want.Time) || got.Cursor != want.Cursor || got.Epoch != want.Epoch {
		t.Fatalf("Load(%s) = %+v, want %+v", key, got, want)
	}
}

func (m *fileStoreMachine) Reopen(t *rapid.T) {
	reopened, err := New(m.path, false)
	if err != nil {
		t.Fatalf("New(%s) after writes failed: %v", m.path, err)
	}
	m.store = reopened
}

func (m *fileStoreMachine) Check(t *rapid.T) {
	for _, key := range m.keys {
		got, err := m.store.Load(context.Background(), key)
		if err != nil {
			t.Fatalf("Check Load(%s): %v", key, err)
		}
		want := m.model[key.String()]
		if !got.Time.Equal(want.Time) || got.Cursor != want.Cursor || got.Epoch != want.Epoch {
			t.Fatalf("Check Load(%s) = %+v, want %+v", key, got, want)
		}
	}
}

func TestFileStoreMonotonicStateMachine(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		path := filepath.Join(t.TempDir(), "checkpoints.yaml")
		store, err := New(path, false)
		if err != nil {
			rt.Fatalf("New: %v", err)
		}
		sm := &fileStoreMachine{
			path:  path,
			store: store,
			keys: []model.CheckpointKey{
				{SourceInstance: "pk", Loop: "analytics", OutputFingerprint: "fp-a"},
				{SourceInstance: "pk", Loop: "logs_export", OutputFingerprint: "fp-b"},
				{SourceInstance: "ls", Loop: "runs", OutputFingerprint: "fp-c"},
			},
			model: map[string]model.Watermark{},
		}
		rt.Repeat(rapid.StateMachineActions(sm))
	})
}
