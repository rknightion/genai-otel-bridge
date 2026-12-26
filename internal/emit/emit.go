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

// Delivery separates records accepted by the gateway from the decision to advance a
// bucket or page. A rejection only becomes a skipped gap if that unit advances.
type Delivery struct {
	Outcome      Outcome
	Reason       string
	FailureClass string // bounded diagnostic for the final outcome; empty on success
	Emitted      int
	Skipped      map[string]int
}

type deliveryKey struct{}

// Deliver tracks the final chunks of one plane synchronously within Emit. Emitters
// that don't split report the whole unit through their return value alone.
func Deliver(ctx context.Context, em Emitter, b model.Batch) Delivery {
	total := len(b.Samples) + len(b.Logs)
	var d Delivery
	split := false
	var unsplitRejected int64
	record := func(n int, rejected int64, err error) {
		if n == total {
			if outcome, _ := OutcomeOf(err); outcome == Delivered && rejected > 0 {
				unsplitRejected = min(rejected, int64(total))
			}
			return // unsplit: preserve whole-request accounting
		}
		split = true
		switch outcome, reason := OutcomeOf(err); outcome {
		case Delivered:
			d.Emitted += n - int(min(max(rejected, 0), int64(n)))
		case AdvancePast:
			if d.Skipped == nil {
				d.Skipped = make(map[string]int)
			}
			d.Skipped[reason] += n
		}
	}
	err := em.Emit(context.WithValue(ctx, deliveryKey{}, record), b)
	d.Outcome, d.Reason = OutcomeOf(err)
	d.FailureClass = d.Reason
	if d.Outcome == Retry {
		d.FailureClass = retryClass(err)
	}
	if !split {
		switch d.Outcome {
		case Delivered:
			d.Emitted = total - int(unsplitRejected)
		case AdvancePast:
			d.Skipped = map[string]int{d.Reason: total}
		}
	} else if d.Outcome != AdvancePast {
		d.Skipped = nil // a retry or halt leaves this unit pending
	}
	return d
}

// RecordChunk reports one final request during Deliver, excluding attempts retried
// or split again. A 2xx partial rejection has its own counter, not a skip reason.
func RecordChunk(ctx context.Context, n int, rejected int64, err error) {
	if record, ok := ctx.Value(deliveryKey{}).(func(int, int64, error)); ok {
		record(n, rejected, err)
	}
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

// retryClass reports only the HTTP class or absence of a response, never the error text.
func retryClass(err error) string {
	var retry *RetryableError
	if errors.As(err, &retry) {
		switch {
		case retry.Status == 0:
			return "transport"
		case retry.Status >= 100 && retry.Status < 600:
			return fmt.Sprintf("%dxx", retry.Status/100)
		}
	}
	return "unknown"
}
