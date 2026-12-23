// SPDX-License-Identifier: Apache-2.0
package selfobs

import (
	"slices"
	"testing"

	"github.com/rknightion/genai-otel-bridge/internal/docs/signal"
)

// TestSelfObsSignalsParity compares the docs catalogue to what the SDK actually collects.
// A different unit can change the Prometheus-exposed name, and a different description or
// attribute set would misdocument a series.
func TestSelfObsSignalsParity(t *testing.T) {
	instruments := collectSelfMetrics(t)
	seen := map[string]bool{}
	for _, s := range Signals() {
		if s.Type != signal.KindMetric {
			continue
		}
		if s.Plane != signal.PlaneSelf {
			t.Errorf("self-obs metric %q has plane %q", s.Name, s.Plane)
		}
		if seen[s.Name] {
			t.Errorf("descriptor %q appears more than once", s.Name)
		}
		seen[s.Name] = true
		m, ok := instruments[s.Name]
		if !ok {
			t.Errorf("descriptor %q has no matching collected instrument", s.Name)
			continue
		}
		if s.Unit != m.unit || s.Instrument != m.kind {
			t.Errorf("descriptor %q is %s with unit %q, collected %s with unit %q", s.Name, s.Instrument, s.Unit, m.kind, m.unit)
		}
		if s.Description != m.description {
			t.Errorf("descriptor %q description %q differs from collected description %q", s.Name, s.Description, m.description)
		}
		if attrs := slices.Sorted(slices.Values(s.Attributes)); !slices.Equal(attrs, m.attrs) {
			t.Errorf("descriptor %q has attributes %v, collected %v", s.Name, attrs, m.attrs)
		}
	}
	for n := range instruments {
		if !seen[n] {
			t.Errorf("collected instrument %q has no descriptor", n)
		}
	}
}
