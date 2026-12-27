// SPDX-License-Identifier: Apache-2.0

package otlp

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"sync"
	"testing"
)

func gunzipAll(t *testing.T, gz []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer func() { _ = zr.Close() }()
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("io.ReadAll(gzip): %v", err)
	}
	return out
}

func TestGzipBytesRoundTrip(t *testing.T) {
	payloads := [][]byte{
		nil,
		{},
		[]byte("hello otlp"),
		bytes.Repeat([]byte("metric_name_0123456789abcdef"), 512),
	}
	// Include a real encoded OTLP payload so we exercise representative protobuf byte patterns.
	if encoded, err := Encode(map[string]string{"service.namespace": "genai-otel-bridge"}, uniqueSamples(16)); err != nil {
		t.Fatalf("Encode: %v", err)
	} else {
		payloads = append(payloads, encoded)
	}

	// Capture every compressed slice before decompressing to prove consecutive calls do not alias
	// or overwrite previously returned buffers.
	compressed := make([][]byte, len(payloads))
	for i, p := range payloads {
		gz, err := gzipBytes(p)
		if err != nil {
			t.Fatalf("case %d: gzipBytes: %v", i, err)
		}
		compressed[i] = gz
	}

	for i, p := range payloads {
		got := gunzipAll(t, compressed[i])
		if !bytes.Equal(got, p) {
			t.Fatalf("case %d: round-trip mismatch: got %d bytes, want %d bytes", i, len(got), len(p))
		}
	}
}

func TestGzipBytesConcurrent(t *testing.T) {
	const workers = 16
	const iters = 40

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range iters {
				in := bytes.Repeat([]byte(fmt.Sprintf("worker-%02d-iter-%02d;", id, i)), (i%8)+1)
				gz, err := gzipBytes(in)
				if err != nil {
					errs <- fmt.Errorf("worker %d iter %d: gzipBytes: %w", id, i, err)
					return
				}
				zr, err := gzip.NewReader(bytes.NewReader(gz))
				if err != nil {
					errs <- fmt.Errorf("worker %d iter %d: NewReader: %w", id, i, err)
					return
				}
				got, err := io.ReadAll(zr)
				_ = zr.Close()
				if err != nil {
					errs <- fmt.Errorf("worker %d iter %d: ReadAll: %w", id, i, err)
					return
				}
				if !bytes.Equal(got, in) {
					errs <- fmt.Errorf("worker %d iter %d: mismatch: got %q, want %q", id, i, got, in)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func BenchmarkGzipBytes(b *testing.B) {
	payload, err := Encode(map[string]string{"service.namespace": "genai-otel-bridge"}, uniqueSamples(50))
	if err != nil {
		b.Fatalf("Encode: %v", err)
	}
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	for b.Loop() {
		out, err := gzipBytes(payload)
		if err != nil {
			b.Fatal(err)
		}
		if len(out) == 0 {
			b.Fatal("empty gzip output")
		}
	}
}
