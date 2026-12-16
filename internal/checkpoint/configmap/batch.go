// SPDX-License-Identifier: Apache-2.0

package configmap

import (
	"context"
	"time"
)

type saveBatch struct {
	done    chan struct{}
	ids     map[string]bool
	changes []*change
	err     error
}

// A leader's loops share its cancellation channel, even through tracing
// contexts. The first caller owns the timer and the API request. No writer
// goroutine or pending work survives the callers.
func (s *Store) enqueue(ctx context.Context, e *change) error {
	scope := ctx.Done()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.queueMu.Lock()
		b := s.pending[scope]
		first := b == nil
		if first {
			b = &saveBatch{done: make(chan struct{}), ids: make(map[string]bool)}
			s.pending[scope] = b
		}
		if b.ids[e.id] {
			// Two updates to one durable key need separate acknowledgements.
			s.queueMu.Unlock()
			select {
			case <-b.done:
				continue
			case <-scope:
				return ctx.Err()
			}
		}
		b.ids[e.id] = true
		b.changes = append(b.changes, e)
		s.queueMu.Unlock()

		if first {
			select {
			case <-time.After(s.interval):
			case <-scope:
			}
			s.queueMu.Lock()
			delete(s.pending, scope)
			s.queueMu.Unlock()

			b.err = ctx.Err()
			if b.err == nil {
				b.err = s.flush(ctx, b.changes)
			}
			close(b.done)
		} else {
			<-b.done
		}
		// A refusal belongs to this key even if a sibling's write failed.
		if e.err != nil {
			return e.err
		}
		return b.err
	}
}
