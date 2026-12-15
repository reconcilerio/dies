/*
Copyright 2026 the original author or authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package observability_test

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/examples/clients/observability"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func TestHooks(t *testing.T) {
	ctx := context.Background()
	reg := prometheus.NewRegistry()
	spans := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)).Tracer("test")
	c := client.WithHooks(client.WithHooks(fake.New(schemes.Default()), observability.NewMetrics(reg)), observability.NewTracing(tracer))
	pods := client.For[*diecorev1.PodDie](c)
	pod, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("web"),
		)
	})
	dietesting.NoError(t, err)
	_, err = pods.Create(ctx, pod)
	dietesting.NoError(t, err)
	_, err = pods.Get(ctx, client.KeyOf(pod))
	dietesting.NoError(t, err)
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "default", Name: "missing"}); err == nil {
		t.Fatal("got a missing pod")
	}

	if n := testutil.CollectAndCount(reg, "dies_client_requests_total"); n != 3 {
		t.Errorf("%d series", n)
	}
	if v := testutil.ToFloat64(observabilityCounter(t, reg, "get", "NotFound")); v != 1 {
		t.Errorf("not found gets %v", v)
	}
	ended := spans.Ended()
	if len(ended) != 3 || ended[0].Name() != "dies create Pod" || ended[2].Status().Code.String() != "Error" {
		var names []string
		for _, s := range ended {
			names = append(names, s.Name()+" "+s.Status().Code.String())
		}
		t.Errorf("spans %v", names)
	}
}

// observabilityCounter returns the request counter of a verb and outcome
// of pods.
func observabilityCounter(t *testing.T, reg *prometheus.Registry, verb, outcome string) prometheus.Collector {
	t.Helper()
	families, err := reg.Gather()
	dietesting.NoError(t, err)
	for _, f := range families {
		if f.GetName() != "dies_client_requests_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			labels := map[string]string{}
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			if labels["verb"] == verb && labels["outcome"] == outcome && labels["kind"] == "Pod" {
				c := prometheus.NewCounter(prometheus.CounterOpts{Name: "x"})
				c.Add(m.GetCounter().GetValue())
				return c
			}
		}
	}
	t.Fatalf("no counter of %s %s", verb, outcome)
	return nil
}
