// SPDX-License-Identifier: Apache-2.0

package source

import "time"

// PlanLogWindow plans a fresh window from the saved frontier (or one span back
// on first start). The caller supplies the oldest collectable time. requestedStart
// is the start before clamping, so callers can report the skipped interval.
func PlanLogWindow(since, now, floor time.Time, span, settle time.Duration) (start, end, requestedStart time.Time, settled bool) {
	requestedStart = since
	if requestedStart.IsZero() {
		requestedStart = now.Add(-span)
	}
	start = requestedStart
	if start.Before(floor) {
		start = floor
	}
	end = start.Add(span)
	if cutoff := now.Add(-settle); end.After(cutoff) {
		end = cutoff
	}
	return start, end, requestedStart, end.After(start)
}

// ParseLogWindowBounds reads the stored bounds of an in-flight log window.
func ParseLogWindowBounds(minTime, maxTime string) (start, end time.Time, ok bool) {
	start, validStart := ParseCursorTime(minTime)
	end, validEnd := ParseCursorTime(maxTime)
	return start, end, validStart && validEnd
}

// ParseCursorTime reads an RFC3339Nano timestamp from a saved log cursor.
func ParseCursorTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}
