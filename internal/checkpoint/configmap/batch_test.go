// SPDX-License-Identifier: Apache-2.0

package configmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/rknightion/genai-otel-bridge/internal/checkpoint"
	"github.com/rknightion/genai-otel-bridge/internal/model"
)

func batchKey(i int) model.CheckpointKey {
	return model.CheckpointKey{SourceInstance: fmt.Sprintf("mt.t%04d.prod", i), Loop: "logs_export", OutputFingerprint: "abc"}
}

func batchValue(sec, epoch int64) model.Watermark {
	return model.Watermark{Time: time.Unix(sec, 0).UTC(), Epoch: epoch}
}

func storedBatch(sec, epoch int64) string {
	v, _ := json.Marshal(record{Time: time.Unix(sec, 0).UTC(), Epoch: epoch})
	return string(v)
}

func checkActions(t *testing.T, cs *fake.Clientset, want string) {
	t.Helper()
	var a []string
	for _, op := range cs.Actions() {
		a = append(a, op.GetVerb())
	}
	if got := strings.Join(a, ","); got != want {
		t.Fatalf("api operations: got %s, want %s", got, want)
	}
}

// No Save may acknowledge while the API request is on hold.
func TestBatch500WaitsForOneDurableWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cs := fake.NewSimpleClientset()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s := NewBatched(cs, "ns", "test", 100*time.Millisecond)
		for i := 1; i <= 500; i++ {
			if w, e := s.Load(ctx, batchKey(i)); e != nil || !w.Time.IsZero() {
				t.Fatal(w, e)
			}
		}
		checkActions(t, cs, "get")
		cs.ClearActions()
		started := make(chan struct{})
		release := make(chan struct{})
		cs.PrependReactor("create", "configmaps", func(a k8stesting.Action) (bool, runtime.Object, error) {
			close(started)
			<-release
			return false, nil, nil
		})
		start := time.Now()
		result := make(chan error, 500)
		for i := 1; i <= 500; i++ {
			// Like the tracing contexts used by the scheduler, these have distinct
			// values but share the leader's cancellation.
			go func() { result <- s.Save(context.WithValue(ctx, batchKey(i), i), batchKey(i), batchValue(int64(i), 1)) }()
		}
		<-started
		synctest.Wait()
		if elapsed := time.Since(start); elapsed != 100*time.Millisecond {
			t.Errorf("first write at %s, want 100ms", elapsed)
		}
		if len(result) != 0 {
			t.Errorf("acknowledged %d saves before Create landed", len(result))
		}
		close(release)
		for range 500 {
			if e := <-result; e != nil {
				t.Fatal(e)
			}
		}
		checkActions(t, cs, "get,create")
		cs.ClearActions()
		// Read through a fresh Store to establish durability.
		s = NewBatched(cs, "ns", "test", 100*time.Millisecond)
		next, cancel2 := context.WithCancel(t.Context())
		defer cancel2()
		for i := 1; i <= 500; i++ {
			got, err := s.Load(next, batchKey(i))
			if err != nil || got != batchValue(int64(i), 1) {
				t.Fatalf("not durable: %d", i)
			}
		}
		checkActions(t, cs, "get")
		time.Sleep(1100 * time.Millisecond) // simulated time in the test bubble
		if _, err := s.Load(next, batchKey(501)); err != nil {
			t.Fatal(err)
		}
		checkActions(t, cs, "get,get")
	})
}

func TestBatchMixedRefusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cm := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "ns"},
			Data:       map[string]string{dataKey(batchKey(1)): storedBatch(10, 2), dataKey(batchKey(2)): "not-json"},
		}
		cs := fake.NewSimpleClientset(cm)
		s := NewBatched(cs, "ns", "test", 100*time.Millisecond)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var result [4]chan error
		big := batchValue(100, 3)
		big.Cursor = strings.Repeat("x", 2<<20)
		for i, w := range []model.Watermark{batchValue(50, 1), batchValue(50, 3), big, batchValue(51, 3)} {
			result[i] = make(chan error, 1)
			go func() { result[i] <- s.Save(ctx, batchKey(i+1), w) }()
		}
		if e := <-result[0]; !errors.Is(e, checkpoint.ErrStaleWrite) {
			t.Fatal("stale", e)
		}
		if e := <-result[1]; e == nil || !strings.Contains(e.Error(), "corrupt") {
			t.Fatal("corrupt", e)
		}
		if e := <-result[2]; e == nil || !strings.Contains(e.Error(), "cap") {
			t.Fatal("oversize", e)
		}
		if e := <-result[3]; e != nil {
			t.Fatal("good", e)
		}
		checkActions(t, cs, "get,update")
		w, err := s.Load(ctx, batchKey(4))
		if err != nil || w != batchValue(51, 3) {
			t.Fatal("good write missing", err)
		}
		if v, _ := s.Load(ctx, batchKey(1)); v != batchValue(10, 2) {
			t.Fatal("overwrote newer epoch")
		}
		if _, err = s.Load(ctx, batchKey(2)); err == nil {
			t.Fatal("overwrote corrupt key")
		}
		if v, _ := s.Load(ctx, batchKey(3)); v != (model.Watermark{}) {
			t.Fatal("persisted oversized value")
		}
	})
}

func TestBatchCancellationAndError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cs := fake.NewSimpleClientset()
		s := NewBatched(cs, "ns", "test", 100*time.Millisecond)
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 8)
		for i := range 8 {
			go func() { result <- s.Save(ctx, batchKey(i), batchValue(1, 1)) }()
		}
		failure := errors.New("synthetic API unavailable")
		cs.PrependReactor("create", "configmaps", func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, failure })
		synctest.Wait()
		ctx2, cancel2 := context.WithCancel(t.Context())
		defer cancel2()
		result2 := make(chan error, 8)
		for i := range 8 {
			go func() { result2 <- s.Save(ctx2, batchKey(i+8), batchValue(1, 2)) }()
		}
		synctest.Wait()
		cancel() // Cancelling the first term must leave the second term intact.
		for range 8 {
			if err := <-result; !errors.Is(err, context.Canceled) {
				t.Fatal("lost leadership", err)
			}
		}
		checkActions(t, cs, "")
		for range 8 {
			if err := <-result2; !errors.Is(err, failure) {
				t.Fatal("missing flush error", err)
			}
		}
		checkActions(t, cs, "get,create")
		w, e := s.Load(ctx2, batchKey(8))
		if e != nil || w != (model.Watermark{}) {
			t.Fatal("failed write leaked", e, w)
		}
	})
}

// A conflict may mean a newer leader advanced one of the keys. Recheck the
// whole batch against the latest version and preserve unrelated advances.
func TestBatchConflictRecheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cm := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "ns"},
			Data:       map[string]string{dataKey(batchKey(1)): storedBatch(10, 1)},
		}
		cs := fake.NewSimpleClientset(cm)
		conflict := true
		cs.PrependReactor("update", "configmaps", func(a k8stesting.Action) (bool, runtime.Object, error) {
			if !conflict {
				return false, nil, nil
			}
			conflict = false
			newer := cm.DeepCopy()
			newer.Data[dataKey(batchKey(1))] = storedBatch(20, 4)
			if err := cs.Tracker().Update(a.GetResource(), newer, "ns"); err != nil {
				return true, nil, err
			}
			return true, nil, apiConflict()
		})
		s := NewBatched(cs, "ns", "test", 100*time.Millisecond)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 1)
		go func() { result <- s.Save(ctx, batchKey(1), batchValue(60, 3)) }()
		if e := s.Save(ctx, batchKey(2), batchValue(61, 3)); e != nil {
			t.Fatal(e)
		}
		if e := <-result; !errors.Is(e, checkpoint.ErrStaleWrite) {
			t.Fatal(e)
		}
		checkActions(t, cs, "get,update,get,update")
		if w, _ := s.Load(ctx, batchKey(1)); w != batchValue(20, 4) {
			t.Fatal("overwrote after conflict", w)
		}
		if w, _ := s.Load(ctx, batchKey(2)); w != batchValue(61, 3) {
			t.Fatal("sibling lost", w)
		}
	})
}

func TestBatchSameKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cs := fake.NewSimpleClientset()
		s := NewBatched(cs, "ns", "test", 100*time.Millisecond)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 2)
		for range 2 {
			go func() { result <- s.Save(ctx, batchKey(2), batchValue(1, 1)) }()
		}
		a, b := <-result, <-result
		if b == nil {
			a, b = b, a
		}
		if a != nil || !errors.Is(b, checkpoint.ErrStaleWrite) {
			t.Fatal("duplicate acknowledgements", a, b)
		}
		checkActions(t, cs, "get,create,get")
	})
}

// A timeout can hide an accepted update. Neither a sibling's epoch refusal
// nor the prior startup snapshot may hide what the server actually stored.
func TestBatchRereadsAfterLostResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		cs := fake.NewSimpleClientset()
		s := NewBatched(cs, "ns", "test", 100*time.Millisecond)
		if _, err := s.Load(ctx, batchKey(0)); err != nil {
			t.Fatal(err)
		}
		if err := New(cs, "ns", "test").Save(ctx, batchKey(1), batchValue(10, 4)); err != nil {
			t.Fatal(err)
		}
		cs.PrependReactor("update", "configmaps", func(a k8stesting.Action) (bool, runtime.Object, error) {
			if err := cs.Tracker().Update(a.GetResource(), a.(k8stesting.UpdateAction).GetObject(), "ns"); err != nil {
				return true, nil, err
			}
			return true, nil, context.DeadlineExceeded
		})
		result := make(chan error, 1)
		go func() { result <- s.Save(ctx, batchKey(1), batchValue(20, 3)) }()
		if err := s.Save(ctx, batchKey(2), batchValue(30, 3)); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("unacknowledged save returned %v", err)
		}
		if err := <-result; !errors.Is(err, checkpoint.ErrStaleWrite) {
			t.Fatalf("lost epoch refusal: %v", err)
		}
		for i, want := range []model.Watermark{batchValue(10, 4), batchValue(30, 3)} {
			if got, err := s.Load(ctx, batchKey(i+1)); err != nil || got != want {
				t.Fatalf("after timeout got %+v, %v, want %+v", got, err, want)
			}
		}
	})
}

func TestBatchSnapshotScope(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cs := fake.NewSimpleClientset()
		s := NewBatched(cs, "ns", "test", time.Second)
		ctx := t.Context()
		next, cancel := context.WithCancel(ctx)
		defer cancel()
		for i, tc := range []struct {
			first, second context.Context
			key           int
		}{
			{ctx, ctx, 1},  // repeat key
			{ctx, next, 2}, // new leader
			{context.Background(), context.Background(), 3}, // no shared lifetime
		} {
			if _, err := s.Load(tc.first, batchKey(1)); err != nil {
				t.Fatal(err)
			}
			want := batchValue(50, 2)
			if err := New(cs, "ns", "test").Save(ctx, batchKey(tc.key), want); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Load(tc.second, batchKey(tc.key)); err != nil || got != want {
				t.Fatalf("case %d reused a stale snapshot: %+v, %v", i, got, err)
			}
		}
	})
}
