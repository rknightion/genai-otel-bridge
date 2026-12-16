// SPDX-License-Identifier: Apache-2.0

// Package configmap is the default prod Checkpointer: a single ConfigMap, one data key per
// CheckpointKey, RMW with resource-version optimistic concurrency, serialized through one
// writer (M1), monotonic+epoch fenced (Cdx-C14). Size-guarded against the 1 MiB ConfigMap cap.
package configmap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"

	"github.com/rknightion/genai-otel-bridge/internal/checkpoint"
	"github.com/rknightion/genai-otel-bridge/internal/model"
)

const maxConfigMapBytes = 900 * 1024 // headroom under the 1 MiB API limit

type record struct {
	Time   time.Time `json:"time"`
	Cursor string    `json:"cursor"`
	Epoch  int64     `json:"epoch"`
}

// Store is the ConfigMap-backed Checkpointer. Each writer checks the latest
// durable version under a single lock, including on every conflict retry.
type Store struct {
	cs       kubernetes.Interface
	ns, name string
	retries  int
	interval time.Duration

	mu       sync.Mutex // serialises RMW and invalidates the bootstrap snapshot
	snapshot readSnapshot

	queueMu sync.Mutex // released before waiting for the timer or the API
	pending map[<-chan struct{}]*saveBatch
}

// New creates a Store with immediate writes and uncached reads.
func New(cs kubernetes.Interface, namespace, name string) *Store {
	return NewBatched(cs, namespace, name, 0)
}

// NewBatched groups saves during the interval starting at the first pending
// save. A non-positive interval gives the same behaviour as New.
func NewBatched(cs kubernetes.Interface, namespace, name string, interval time.Duration) *Store {
	return &Store{cs: cs, ns: namespace, name: name, retries: 5, interval: interval,
		pending: make(map[<-chan struct{}]*saveBatch)}
}

type readSnapshot struct {
	leader  <-chan struct{}
	expires time.Time
	data    map[string]string
	seen    map[string]bool
}

// Each leader loads hundreds of different keys in quick succession. Share
// one short-lived GET across that startup burst. A repeat key, a new leader
// or any write attempt forces a fresh read, including after ambiguous writes.
func (s *Store) read(ctx context.Context, id string) (map[string]string, error) {
	share := s.interval > 0 && ctx.Done() != nil
	if share {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := &s.snapshot
		if r.leader == ctx.Done() && time.Now().Before(r.expires) && !r.seen[id] {
			r.seen[id] = true
			return r.data, nil
		}
		*r = readSnapshot{}
	}
	cm, err := s.cs.CoreV1().ConfigMaps(s.ns).Get(ctx, s.name, metav1.GetOptions{})
	var data map[string]string
	if err == nil {
		data = cm.Data
	} else if !apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("checkpoint/configmap: get: %w", err)
	}
	if share {
		s.snapshot = readSnapshot{leader: ctx.Done(), expires: time.Now().Add(time.Second),
			data: data, seen: map[string]bool{id: true}}
	}
	return data, nil
}

// Load returns the persisted watermark, or zero if the key is absent.
func (s *Store) Load(ctx context.Context, key model.CheckpointKey) (model.Watermark, error) {
	id := dataKey(key)
	data, err := s.read(ctx, id)
	if err != nil {
		return model.Watermark{}, err
	}
	raw, ok := data[id]
	if !ok {
		return model.Watermark{}, nil
	}
	var r record
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		// present-but-unreadable ⇒ refuse (do not bootstrap over a real watermark, C1).
		return model.Watermark{}, fmt.Errorf("checkpoint/configmap: corrupt key %s (refusing): %w", key, err)
	}
	return model.Watermark{Time: r.Time.UTC(), Cursor: r.Cursor, Epoch: r.Epoch}, nil
}

// Save waits for the API to acknowledge the durable change before returning
// success. Each key can independently be refused by the write fence or cap.
func (s *Store) Save(ctx context.Context, key model.CheckpointKey, w model.Watermark) error {
	// Reject a Time that cannot round-trip BEFORE touching the store, so a bad input is a loud
	// per-write error rather than a durable poison value (an empty/unparseable key). [#81]
	if err := checkpoint.CheckEncodable(w); err != nil {
		return err
	}
	enc, err := json.Marshal(record{Time: w.Time.UTC(), Cursor: w.Cursor, Epoch: w.Epoch})
	if err != nil {
		return fmt.Errorf("checkpoint/configmap: encode watermark for %s: %w", key, err)
	}
	e := &change{key: key, id: dataKey(key), encoded: string(enc), watermark: w}
	if s.interval > 0 {
		return s.enqueue(ctx, e)
	}
	if err := s.flush(ctx, []*change{e}); err != nil {
		return err
	}
	return e.err
}

type change struct {
	key         model.CheckpointKey
	id, encoded string
	watermark   model.Watermark
	err         error
}

// apply checks one candidate against this version of the ConfigMap. A
// refused candidate leaves the object and the running size unchanged.
func (e *change) apply(data map[string]string, size *int) error {
	old, exists := data[e.id]
	var stored record
	if exists {
		if err := json.Unmarshal([]byte(old), &stored); err != nil {
			// [CP-C10] Do not overwrite a present-but-unreadable checkpoint.
			return fmt.Errorf("checkpoint/configmap: refusing to overwrite corrupt key %s: %w", e.key, err)
		}
	}
	if err := checkpoint.CheckMonotonic(model.Watermark{Time: stored.Time, Cursor: stored.Cursor, Epoch: stored.Epoch}, e.watermark); err != nil {
		return err
	}
	after := *size + len(e.encoded) - len(old)
	if !exists {
		after += len(e.id)
	}
	if after > maxConfigMapBytes {
		return fmt.Errorf("checkpoint/configmap: %d bytes exceeds cap %d (too many keys - use an external store)", after, maxConfigMapBytes)
	}
	data[e.id], *size = e.encoded, after
	return nil
}

func (s *Store) flush(ctx context.Context, changes []*change) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot = readSnapshot{}
	for attempt := 0; attempt <= s.retries; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		cm, err := s.cs.CoreV1().ConfigMaps(s.ns).Get(ctx, s.name, metav1.GetOptions{})
		create := apierrors.IsNotFound(err)
		if err != nil && !create {
			return fmt.Errorf("checkpoint/configmap: get: %w", err)
		}
		if create {
			cm = &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: s.name, Namespace: s.ns}}
		}
		if cm.Data == nil {
			cm.Data = map[string]string{}
		}
		size := dataBytes(cm.Data)
		changed := false
		for _, e := range changes {
			e.err = e.apply(cm.Data, &size)
			if e.err == nil {
				changed = true
			}
		}
		if !changed {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if create {
			_, err = s.cs.CoreV1().ConfigMaps(s.ns).Create(ctx, cm, metav1.CreateOptions{})
		} else {
			_, err = s.cs.CoreV1().ConfigMaps(s.ns).Update(ctx, cm, metav1.UpdateOptions{})
		}
		if err == nil {
			return nil
		}
		if apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err) {
			continue // resource-version race — re-read and retry
		}
		return fmt.Errorf("checkpoint/configmap: write: %w", err)
	}
	return fmt.Errorf("checkpoint/configmap: exhausted RMW after %d attempts for %d keys", s.retries+1, len(changes))
}

// dataKey maps a CheckpointKey to a VALID ConfigMap data key. [ext-review-1] CheckpointKey.String()
// joins fields with '/' — fine as a YAML map key (file store) and readable in logs, but k8s rejects
// '/' in a ConfigMap data key (must match [-._a-zA-Z0-9]+). The fake clientset does NOT enforce this,
// so the invalid key only surfaces against a real API server. We sanitise the readable form (any
// disallowed byte → '_') and append a short hash of the FULL logical key, so two logical keys can
// never collide after sanitisation. Deterministic + stable across restarts (the durable identity).
func dataKey(k model.CheckpointKey) string {
	s := k.String()
	sum := sha256.Sum256([]byte(s))
	var b strings.Builder
	b.Grow(len(s) + 13)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
			b.WriteByte(c)
		default:
			b.WriteByte('_')
		}
	}
	prefix := b.String()
	if len(prefix) > 200 { // keep well under the 253-char key cap; the hash suffix preserves uniqueness
		prefix = prefix[:200]
	}
	return prefix + "." + hex.EncodeToString(sum[:])[:12]
}

func dataBytes(d map[string]string) int {
	n := 0
	for k, v := range d {
		n += len(k) + len(v)
	}
	return n
}

// apiConflict returns a Conflict API error for use in tests that inject a conflict to
// exercise the RMW retry loop.
func apiConflict() error {
	return apierrors.NewConflict(schema.GroupResource{Resource: "configmaps"}, "genai-otel-bridge-checkpoints", fmt.Errorf("resourceVersion mismatch"))
}

var _ checkpoint.Checkpointer = (*Store)(nil)
