// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"

	"github.com/rknightion/genai-otel-bridge/internal/model"
)

// A loop can mark the steps that fetch log payloads. The source owns the
// cursor format. Control-plane steps and other loops use no download slots.
type downloadLoop interface {
	IsDownload(model.Watermark) bool
}

// SetMaxConcurrentDownloads bounds log chunks across all pipelines from
// collection through OTLP delivery. Call before Run. A non-positive limit
// leaves the scheduler unbounded.
func (s *Scheduler) SetMaxConcurrentDownloads(n int) {
	s.downloads = nil
	if n > 0 && len(s.specs) > 0 {
		s.downloads = make(downloadSlots, min(n, len(s.specs)))
	}
}

// Each successful send holds one slot. Only the ticker owns it until
// enqueue succeeds, then only the worker (or a shutdown drain) owns it.
type downloadSlots chan struct{}

func (slots downloadSlots) acquire(ctx context.Context) (waited, acquired bool) {
	select {
	case slots <- struct{}{}:
		return false, true
	default:
	}
	select {
	case slots <- struct{}{}:
		return true, true
	case <-ctx.Done():
		return true, false
	}
}

func (slots downloadSlots) release() {
	if slots != nil {
		<-slots
	}
}
