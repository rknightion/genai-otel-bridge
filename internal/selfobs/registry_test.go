// SPDX-License-Identifier: Apache-2.0

package selfobs

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.yaml.in/yaml/v3"

	"github.com/rknightion/genai-otel-bridge/internal/loopid"
	"github.com/rknightion/genai-otel-bridge/internal/telemetry/semconv"
)

const collectorName = string(semconv.IoM7kniExporterCollectorNameKey)

type registeredMetric struct {
	kind, unit, description string
	attrs                   []string
}

// TestInstrumentsMatchTelemetryRegistry compares telemetry/registry with the instruments NewMetrics
// registers, both ways: names, kinds, units and attribute keys. The generated constants cannot catch a
// metric present on only one side, a wrong kind or a wrong attribute.
func TestInstrumentsMatchTelemetryRegistry(t *testing.T) {
	var local struct {
		Groups []struct {
			Name       string `yaml:"metric_name"`
			Instrument string `yaml:"instrument"`
			Unit       string `yaml:"unit"`
			Attributes []struct {
				Ref string `yaml:"ref"`
			} `yaml:"attributes"`
		} `yaml:"groups"`
	}
	var shared struct {
		Imports struct {
			Metrics []string `yaml:"metrics"`
		} `yaml:"imports"`
	}
	for file, out := range map[string]any{"metrics.yaml": &local, "shared.yaml": &shared} {
		data, err := os.ReadFile("../../telemetry/registry/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(data, out); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}

	want := map[string]registeredMetric{}
	for _, m := range local.Groups {
		var attrs []string
		for _, a := range m.Attributes {
			attrs = append(attrs, a.Ref)
		}
		slices.Sort(attrs)
		want[m.Name] = registeredMetric{kind: m.Instrument, unit: m.Unit, attrs: attrs}
	}
	// The shared registry defines these. This exporter also records its own source, tenant and pipeline
	// on them, so that same-named loops keep distinct series.
	sharedWant := map[string]registeredMetric{
		"io.m7kni.exporter.collector.last_success.timestamp": {kind: "gauge", unit: "s", attrs: []string{collectorName, "pipeline", "source", "tenant"}},
		"io.m7kni.exporter.collector.duration":               {kind: "histogram", unit: "s", attrs: []string{"error.type", collectorName, "pipeline", "source", "tenant"}},
		"io.m7kni.exporter.collector.errors":                 {kind: "counter", unit: "{error}", attrs: []string{"error.type", collectorName, "pipeline", "source", "tenant"}},
	}
	for _, name := range shared.Imports.Metrics {
		m, ok := sharedWant[name]
		if !ok {
			t.Errorf("shared.yaml imports %s: add its expected shape to this test", name)
		}
		want[name] = m
	}

	got := collectSelfMetrics(t)
	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("%s is in the registry but not registered", name)
		} else if g.kind != w.kind || g.unit != w.unit || !slices.Equal(g.attrs, w.attrs) {
			t.Errorf("%s is %+v, registry says %+v", name, g, w)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is registered but not in the registry", name)
		}
	}
}

func collectSelfMetrics(t *testing.T) map[string]registeredMetric {
	t.Helper()
	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader), metric.WithView(selfHistogramView()))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	base, err := NewMetrics(mp)
	if err != nil {
		t.Fatal(err)
	}
	m := base.With("tenant", "pipeline")
	driveAll(m)
	m.CollectionDone(loopid.ID{Source: "src-a", Loop: "analytics"}, time.Second, "auth")
	m.ScopeState("matched")
	m.ScopeAssertion("matched")
	m.ScopeMatchWriteFailed()
	m.TenantBlocked("tenant", "duplicate_key", true)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	got := map[string]registeredMetric{}
	for _, sm := range rm.ScopeMetrics {
		for _, mt := range sm.Metrics {
			var kind string
			var sets []string
			add := func(k string, keys []string) {
				kind = k
				sets = append(sets, keys...)
			}
			switch d := mt.Data.(type) {
			case metricdata.Sum[int64]:
				for _, dp := range d.DataPoints {
					add("counter", sortedLabelKeys(dp.Attributes))
				}
			case metricdata.Gauge[float64]:
				for _, dp := range d.DataPoints {
					add("gauge", sortedLabelKeys(dp.Attributes))
				}
			case metricdata.ExponentialHistogram[float64]:
				for _, dp := range d.DataPoints {
					add("histogram", sortedLabelKeys(dp.Attributes))
				}
			default:
				t.Fatalf("%s: unexpected data type %T", mt.Name, mt.Data)
			}
			slices.Sort(sets)
			if _, ok := got[mt.Name]; ok {
				t.Errorf("instrument %q collected more than once", mt.Name)
			}
			got[mt.Name] = registeredMetric{kind, mt.Unit, mt.Description, slices.Compact(sets)}
		}
	}
	return got
}
