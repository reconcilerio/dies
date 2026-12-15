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

package events_test

import (
	"context"
	"errors"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	eventsv1 "k8s.io/api/events/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	_ "reconciler.io/dies/apis/v2/events/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/events"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// An event of an object of any type is recorded by the client.
func TestRecorder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pod, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("web"),
		)
	})
	dietesting.NoError(t, err)
	c := fake.New(schemes.Default(), fake.WithObjects(pod))
	pod, err = client.For[*diecorev1.PodDie](c).Get(ctx, client.KeyOf(pod))
	dietesting.NoError(t, err)

	recorder := events.New(ctx, c, "tester")
	recorder.Eventf(pod, nil, corev1.EventTypeNormal, "Tested", "Test", "tested %d time", 1)
	// an object without a kind isn't the subject of an event
	recorder.Eventf(&unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"namespace": "default", "name": "x"}}}, nil, corev1.EventTypeNormal, "Tested", "Test", "ignored")

	evs := client.For[*eventsv1.Event](c)
	var got *eventsv1.Event
	deadline := time.Now().Add(5 * time.Second)
	for got == nil {
		l, err := evs.List(ctx, client.InNamespace("default"))
		dietesting.NoError(t, err)
		if len(l.Items) > 0 {
			got = l.Items[0]
			if len(l.Items) != 1 {
				t.Errorf("%d events", len(l.Items))
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no event")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Note != "tested 1 time" || got.Reason != "Tested" || got.Action != "Test" || got.ReportingController != "tester" {
		t.Errorf("event %+v", got)
	}
	// the event without a kind wasn't recorded
	time.Sleep(100 * time.Millisecond)
	if l, err := evs.List(ctx); err != nil || len(l.Items) != 1 {
		t.Errorf("events %v, %v", l, err)
	}
	// a repeated event is a series of it
	recorder.Eventf(pod, nil, corev1.EventTypeNormal, "Tested", "Test", "tested %d time", 1)
	deadline = time.Now().Add(5 * time.Second)
	for {
		e, err := evs.Get(ctx, client.KeyOf(got))
		dietesting.NoError(t, err)
		if e.Series != nil && e.Series.Count == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no series: %+v", e)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r := got.Regarding; r.Kind != "Pod" || r.APIVersion != "v1" || r.Name != "web" || r.UID != pod.GetUID() {
		t.Errorf("regarding %+v", r)
	}
}
