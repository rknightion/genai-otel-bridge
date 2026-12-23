// SPDX-License-Identifier: Apache-2.0

package emit

import (
	"errors"
	"fmt"
	"testing"
)

func TestRejectOutcome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		want   Outcome
		reason string
	}{
		{"none", &RejectError{Reason: ReasonNone}, Retry, ""},
		{"duplicate timestamp", &RejectError{Reason: ReasonDuplicateTimestamp}, AdvancePast, "duplicate_timestamp"},
		{"too old (wrapped)", fmt.Errorf("send: %w", &RejectError{Reason: ReasonTooOld}), AdvancePast, "too_old"},
		{"payload too large", &RejectError{Reason: ReasonPayloadTooLarge}, AdvancePast, "payload_too_large"},
		{"bad encoding", &RejectError{Reason: ReasonBadEncoding}, Halt, "bad_encoding"}, // F9: halt + alert, no advance
		{"unknown rejection", &RejectError{Reason: ReasonUnknown}, Halt, "unknown_4xx"}, // [CP-C7] halt, no silent advance
		{"unclassified reason", &RejectError{Reason: RejectReason(99)}, Retry, ""},
		{"retryable", &RetryableError{Status: 500}, Retry, ""},
		{"other error", errors.New("send failed"), Retry, ""},
		{"success", nil, Delivered, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, reason := OutcomeOf(tc.err); got != tc.want || reason != tc.reason {
				t.Errorf("OutcomeOf(%v) = (%v, %q), want (%v, %q)", tc.err, got, reason, tc.want, tc.reason)
			}
		})
	}
}
