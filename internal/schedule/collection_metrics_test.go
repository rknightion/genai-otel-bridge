// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rknightion/genai-otel-bridge/internal/model"
	"github.com/rknightion/genai-otel-bridge/internal/source"
)

type collectionRecorder struct {
	NoopMetrics
	done, errs []string
}

func (r *collectionRecorder) CollectionDone(_ LoopID, _ time.Duration, errorType string) {
	r.done = append(r.done, errorType)
}
func (r *collectionRecorder) CollectorError(_ LoopID, errorType string) {
	r.errs = append(r.errs, errorType)
}

type resultLoop struct {
	fakeLoop
	err error
}

func (l resultLoop) Collect(context.Context, model.Watermark) (model.Batch, error) {
	return model.Batch{Key: l.key}, l.err
}

// Every collection records its duration; a failed one carries its error.type and counts one error.
func TestTickRecordsCollectionDurationAndErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{source.ErrQuotaExceeded, "quota_exceeded"},
		{source.ErrGranularityUnexpected, "granularity_unexpected"},
		{source.ErrAuth, "auth"},
		{context.DeadlineExceeded, "timeout"},
		{errors.New("upstream said no"), "_OTHER"},
	} {
		key := model.CheckpointKey{SourceInstance: "s", Loop: "analytics", OutputFingerprint: "fp"}
		m := &collectionRecorder{}
		loop := resultLoop{fakeLoop: fakeLoop{key: key}, err: tc.err}
		r := NewLoopRunner(loop, &fakeEmitter{byTS: map[int64]error{}}, newMemCP(), source.NewGuard(source.GuardConfig{}), 4, 1, m)
		NewScheduler(nil, m).tick(context.Background(), LoopSpec{Loop: loop, Runner: r}, time.Now())

		var wantErrs []string
		if tc.want != "" {
			wantErrs = []string{tc.want}
		}
		if !slices.Equal(m.done, []string{tc.want}) || !slices.Equal(m.errs, wantErrs) {
			t.Errorf("Collect error %v: durations=%q errors=%q, want one duration %q", tc.err, m.done, m.errs, tc.want)
		}
	}
}
