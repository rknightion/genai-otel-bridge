// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"errors"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/rknightion/genai-otel-bridge/internal/model"
)

func genWatermark(t *rapid.T) model.Watermark {
	sec := rapid.Int64Range(0, 10_000).Draw(t, "sec")
	// Mix zero timestamps (year 1) with normal UTC timestamps so both cursor-only and windowed
	// watermarks are exercised.
	var ts time.Time
	if rapid.Bool().Draw(t, "nonzero_time") {
		ts = time.Unix(1_700_000_000+sec, 0).UTC()
	}
	cursor := rapid.SampledFrom([]string{"", "c1", "c2", "page=1", "page=2"}).Draw(t, "cursor")
	epoch := rapid.Int64Range(0, 5).Draw(t, "epoch")
	return model.Watermark{Time: ts, Cursor: cursor, Epoch: epoch}
}

func TestCheckMonotonicProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		stored := genWatermark(t)
		incoming := genWatermark(t)

		err := CheckMonotonic(stored, incoming)

		wantAccept := incoming.Epoch >= stored.Epoch &&
			(incoming.Time.After(stored.Time) ||
				(incoming.Time.Equal(stored.Time) && incoming.Cursor != stored.Cursor))

		if wantAccept && err != nil {
			t.Fatalf("CheckMonotonic(%+v, %+v) = %v, want nil", stored, incoming, err)
		}
		if !wantAccept {
			if err == nil {
				t.Fatalf("CheckMonotonic(%+v, %+v) = nil, want ErrStaleWrite", stored, incoming)
			}
			if !errors.Is(err, ErrStaleWrite) {
				t.Fatalf("CheckMonotonic(%+v, %+v) error %v does not wrap ErrStaleWrite", stored, incoming, err)
			}
		}

		// Irreflexivity: re-saving the exact same watermark must always be rejected.
		if selfErr := CheckMonotonic(stored, stored); !errors.Is(selfErr, ErrStaleWrite) {
			t.Fatalf("CheckMonotonic(w, w) = %v, want ErrStaleWrite", selfErr)
		}

		// Strict time advance with equal epoch is strictly asymmetric.
		if stored.Epoch == incoming.Epoch && stored.Time.Before(incoming.Time) {
			if fwd := CheckMonotonic(stored, incoming); fwd != nil {
				t.Fatalf("forward time advance rejected: %v", fwd)
			}
			if rev := CheckMonotonic(incoming, stored); !errors.Is(rev, ErrStaleWrite) {
				t.Fatalf("backward time move accepted: %v", rev)
			}
		}
	})
}

func TestCheckEncodableProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		year := rapid.IntRange(-500, 12_000).Draw(t, "year")
		month := time.Month(rapid.IntRange(1, 12).Draw(t, "month"))
		day := rapid.IntRange(1, 28).Draw(t, "day")
		w := model.Watermark{
			Time:   time.Date(year, month, day, 0, 0, 0, 0, time.UTC),
			Cursor: rapid.StringN(0, 16, 16).Draw(t, "cursor"),
			Epoch:  rapid.Int64Range(0, 100).Draw(t, "epoch"),
		}
		err := CheckEncodable(w)
		wantOK := year >= 1 && year <= 9999
		if wantOK && err != nil {
			t.Fatalf("CheckEncodable(year=%d) = %v, want nil", year, err)
		}
		if !wantOK && !errors.Is(err, ErrUnencodable) {
			t.Fatalf("CheckEncodable(year=%d) = %v, want ErrUnencodable", year, err)
		}
	})
}
