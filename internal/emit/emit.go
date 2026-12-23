// SPDX-License-Identifier: Apache-2.0

// Package emit defines the Emitter seam (ARCHITECTURE.md §5) and the delivery outcomes:
// success, advance past with a counted gap (F9), halt or retry.
package emit

import (
	"context"
	"errors"
	"fmt"

	"github.com/rknightion/genai-otel-bridge/internal/model"
)

// Emitter ships a Batch to a backend. v1: hand-encoded OTLP/HTTP. FROZEN.
type Emitter interface {
	Emit(ctx context.Context, b model.Batch) error
}

type RejectReason int

const (
	ReasonNone RejectReason = iota
	ReasonDuplicateTimestamp
	ReasonTooOld
	ReasonPayloadTooLarge // 413 after splitting to a minimal chunk
	ReasonBadEncoding     // POSITIVELY-identified malformed payload — a real bug, halt + alert (no advance)
	ReasonUnknown         // [CP-C7] unrecognised request-level 4xx — HALT + alert (degrade), NOT advance-past
) //         (advancing past a generic 400 = silent data loss on misconfig; the loop backs off)

// RejectError describes a gateway rejection or an encoding failure.
type RejectError struct {
	Reason RejectReason
	Status int
	Msg    string
}

func (e *RejectError) Error() string {
	return fmt.Sprintf("emit rejected (status=%d reason=%d): %s", e.Status, e.Reason, e.Msg)
}

// Outcome tells the caller what to do after attempting delivery.
type Outcome uint8

const (
	Delivered Outcome = iota
	AdvancePast
	Halt
	Retry
)

// OutcomeOf interprets an emission error (including wrapped rejections). The reason is the
// stable telemetry label for an advance-past or halt rejection; other outcomes have no reason.
func OutcomeOf(err error) (Outcome, string) {
	if err == nil {
		return Delivered, ""
	}
	var reject *RejectError
	if errors.As(err, &reject) {
		return reject.outcome()
	}
	return Retry, ""
}

func (e *RejectError) outcome() (Outcome, string) {
	switch e.Reason {
	case ReasonDuplicateTimestamp:
		return AdvancePast, "duplicate_timestamp"
	case ReasonTooOld:
		return AdvancePast, "too_old"
	case ReasonPayloadTooLarge:
		return AdvancePast, "payload_too_large"
	case ReasonBadEncoding:
		return Halt, "bad_encoding"
	case ReasonUnknown: // [CP-C7] halt + degrade on unrecognised 4xx, never silently lose data
		return Halt, "unknown_4xx"
	default: // No classified reason (including ReasonNone) cannot advance the watermark.
		return Retry, ""
	}
}

// RetryableError is a transient failure whose retry budget was exhausted (5xx/429/transport).
// The scheduler does NOT advance the watermark; the window is re-pulled next tick.
type RetryableError struct {
	Status int
	Err    error
}

func (e *RetryableError) Error() string {
	return fmt.Sprintf("emit retryable-exhausted (status=%d): %v", e.Status, e.Err)
}
func (e *RetryableError) Unwrap() error { return e.Err }
