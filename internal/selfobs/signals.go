// SPDX-License-Identifier: Apache-2.0

package selfobs

import (
	"github.com/rknightion/genai-otel-bridge/internal/docs/signal"
	"github.com/rknightion/genai-otel-bridge/internal/telemetry/semconv"
)

// Signals lists the registry's self-metrics and the bridge's tracer scope for the telemetry reference.
func Signals() []signal.Signal {
	return append(semconv.MetricSignals(), signal.Signal{
		Plane: signal.PlaneSelf, Type: signal.KindTrace, Source: "selfobs",
		Name:        "genai-otel-bridge/selfobs (tracer scope)",
		Description: "the bridge's own internal spans, exported via the self-observability OTLP TracerProvider (internal/selfobs/tracing.go)",
		DependsOn:   "self-observability tracing enabled in config",
	})
}
