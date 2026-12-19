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

// Package observability is an example of the dies client's hooks, of
// metrics by Prometheus and tracing by OpenTelemetry, which the dies module
// doesn't depend on:
//
//	c := client.WithHooks(client.WithHooks(engine, observability.NewMetrics(registry)), observability.NewTracing(tracer))
package observability

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"reconciler.io/dies/client/v2"
)

// Metrics counts requests, and observes their durations, by verb, kind and
// outcome.
type Metrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

var _ client.Hooks = (*Metrics)(nil)

// NewMetrics returns the metrics of requests, registered with a registry.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "dies_client_requests_total",
			Help: "Requests of the dies client, by verb, group, kind and outcome.",
		}, []string{"verb", "group", "kind", "outcome"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "dies_client_request_duration_seconds",
			Help:    "Durations of requests of the dies client, by verb, group and kind.",
			Buckets: prometheus.DefBuckets,
		}, []string{"verb", "group", "kind"}),
	}
	reg.MustRegister(m.requests, m.duration)
	return m
}

func (m *Metrics) Before(ctx context.Context, _ client.Request) context.Context { return ctx }

func (m *Metrics) After(_ context.Context, r client.Request, o client.Outcome) {
	m.requests.WithLabelValues(r.Verb, r.GVK.Group, r.GVK.Kind, outcome(o.Err)).Inc()
	m.duration.WithLabelValues(r.Verb, r.GVK.Group, r.GVK.Kind).Observe(o.Duration.Seconds())
}

// outcome returns the outcome of a request: ok, or the reason of its error,
// such as NotFound or Conflict.
func outcome(err error) string {
	if err == nil {
		return "ok"
	}
	if reason := apierrors.ReasonForError(err); reason != "" {
		return string(reason)
	}
	return "error"
}

// Tracing traces each request, as a span of the context it is sent with.
type Tracing struct {
	tracer trace.Tracer
}

var _ client.Hooks = Tracing{}

// NewTracing returns the tracing of requests by a tracer.
func NewTracing(tracer trace.Tracer) Tracing { return Tracing{tracer: tracer} }

func (t Tracing) Before(ctx context.Context, r client.Request) context.Context {
	ctx, _ = t.tracer.Start(ctx, "dies "+r.Verb+" "+r.GVK.Kind,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("k8s.verb", r.Verb),
			attribute.String("k8s.group", r.GVK.Group),
			attribute.String("k8s.version", r.GVK.Version),
			attribute.String("k8s.kind", r.GVK.Kind),
			attribute.String("k8s.namespace", r.Namespace),
			attribute.String("k8s.name", r.Name),
			attribute.String("k8s.subresource", r.Subresource),
		))
	return ctx
}

func (t Tracing) After(ctx context.Context, _ client.Request, o client.Outcome) {
	span := trace.SpanFromContext(ctx)
	if o.Err != nil {
		span.RecordError(o.Err)
		span.SetStatus(codes.Error, outcome(o.Err))
	}
	span.End()
}
