// SPDX-License-Identifier: Apache-2.0

// Package file is the dev/non-k8s Checkpointer: a YAML map persisted with atomic temp-then-
// rename. DISCOURAGED for HA/critical prod (Cdx-M5) — prefer the configmap impl.
package file

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/rknightion/genai-otel-bridge/internal/checkpoint"
	"github.com/rknightion/genai-otel-bridge/internal/model"
)

type record struct {
	Time   time.Time `yaml:"time"`
	Cursor string    `yaml:"cursor"`
	Epoch  int64     `yaml:"epoch"`
}

// Store is the file-backed Checkpointer. All access is mutex-guarded; writes are atomic
// via temp-then-rename so a crash mid-write leaves the old file intact.
type Store struct {
	path string
	mu   sync.Mutex
	data map[string]record
}

// New loads the file. Absent ⇒ empty store. Corrupt ⇒ error unless ignoreInvalid (loud bootstrap).
func New(path string, ignoreInvalid bool) (*Store, error) {
	s := &Store{path: path, data: map[string]record{}}
	b, err := os.ReadFile(path) //nolint:gosec // G304: operator-configured checkpoint file path.
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("checkpoint/file: read: %w", err)
	}
	if err := yaml.Unmarshal(b, &s.data); err != nil {
		if ignoreInvalid {
			fmt.Fprintf(os.Stderr, "WARN checkpoint/file: corrupt %s ignored, bootstrapping: %v\n", path, err)
			s.data = map[string]record{}
			return s, nil
		}
		return nil, fmt.Errorf("checkpoint/file: corrupt %s (refusing start): %w", path, err)
	}
	if s.data == nil {
		// A document that is only `null`, `~` or `---` unmarshals to a nil map; the first Save would
		// then panic on the map write. It holds no watermark, so it is an empty store.
		s.data = map[string]record{}
	}
	return s, nil
}

func (s *Store) Load(_ context.Context, key model.CheckpointKey) (model.Watermark, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.data[key.String()]
	if !ok {
		return model.Watermark{}, nil
	}
	return model.Watermark{Time: r.Time.UTC(), Cursor: r.Cursor, Epoch: r.Epoch}, nil
}

func (s *Store) Save(_ context.Context, key model.CheckpointKey, w model.Watermark) error {
	// Same guard as the configmap and dynamodb backends: a Time yaml cannot parse back would make the
	// next New refuse the whole file, for every loop.
	if err := checkpoint.CheckEncodable(w); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key.String()
	prev, had := s.data[k]
	if err := checkpoint.CheckMonotonic(model.Watermark{Time: prev.Time, Cursor: prev.Cursor, Epoch: prev.Epoch}, w); err != nil {
		return err
	}
	// Mutate, flush, and ROLL BACK the in-memory entry if the durable write fails. Otherwise a failed
	// flush (disk full, unwritable dir) would leave the map advanced while the file stays stale: the
	// retry of the same watermark would then trip CheckMonotonic and return the BENIGN ErrStaleWrite,
	// masking the lost durable write as "already committed". Rolling back restores the seam contract
	// "Save error ⇒ not saved", so the retry genuinely re-attempts the write. [#82]
	s.data[k] = record{Time: w.Time.UTC(), Cursor: w.Cursor, Epoch: w.Epoch}
	if err := s.flushLocked(); err != nil {
		if had {
			s.data[k] = prev
		} else {
			delete(s.data, k)
		}
		return err
	}
	return nil
}

func (s *Store) flushLocked() error {
	b, err := yaml.Marshal(s.data)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.MkdirAll(filepath.Dir(s.path), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path) // atomic on the same filesystem
}

var _ checkpoint.Checkpointer = (*Store)(nil)
