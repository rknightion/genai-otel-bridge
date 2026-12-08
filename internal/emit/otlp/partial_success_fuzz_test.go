// SPDX-License-Identifier: Apache-2.0

package otlp

import (
	"math"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func FuzzDecodePartialSuccess(f *testing.F) {
	// Valid partial_success with rejected count and error message.
	var validSub []byte
	validSub = protowire.AppendTag(validSub, 1, protowire.VarintType)
	validSub = protowire.AppendVarint(validSub, 7)
	validSub = protowire.AppendTag(validSub, 2, protowire.BytesType)
	validSub = protowire.AppendString(validSub, "out of order sample")
	var valid []byte
	valid = protowire.AppendTag(valid, 1, protowire.BytesType)
	valid = protowire.AppendBytes(valid, validSub)

	// Overflow varint (math.MaxUint64) must clamp cleanly without going negative.
	var overflowSub []byte
	overflowSub = protowire.AppendTag(overflowSub, 1, protowire.VarintType)
	overflowSub = protowire.AppendVarint(overflowSub, math.MaxUint64)
	var overflow []byte
	overflow = protowire.AppendTag(overflow, 1, protowire.BytesType)
	overflow = protowire.AppendBytes(overflow, overflowSub)

	f.Add([]byte{})
	f.Add(valid)
	f.Add(overflow)
	f.Add([]byte{0x0a, 0xff, 0xff})
	f.Add([]byte("not protobuf at all"))

	f.Fuzz(func(t *testing.T, body []byte) {
		rejected, _ := decodePartialSuccess(body)
		if rejected < 0 {
			t.Fatalf("decodePartialSuccess returned negative rejected=%d", rejected)
		}
	})
}
