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

// Package events records events, of the events.k8s.io/v1 API, by a dies
// client, by client-go's events broadcaster, which aggregates repeated
// events as a series and rate limits them:
//
//	recorder := events.New(ctx, c, "my-controller")
//	recorder.Eventf(pod, nil, corev1.EventTypeNormal, "Scheduled", "Bind", "bound to %s", node)
//
// The object an event is of, and the one it is related to, are of any type
// the client has: dies, Go types and unstructured objects.
package events

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	eventsv1 "k8s.io/api/events/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	toolsevents "k8s.io/client-go/tools/events"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die/schemes"
)

var eventGVK = eventsv1.SchemeGroupVersion.WithKind("Event")

// Sink is a client's events, as the sink a client-go events broadcaster
// writes to.
type Sink struct {
	events client.TypedClient[*eventsv1.Event]
}

var _ toolsevents.EventSink = (*Sink)(nil)

// NewSink returns the events of a client, as a sink of a client-go events
// broadcaster.
func NewSink(c client.Retypeable) *Sink {
	return &Sink{events: client.ForKind[*eventsv1.Event](c, eventGVK)}
}

func (s *Sink) Create(ctx context.Context, e *eventsv1.Event) (*eventsv1.Event, error) {
	if e.Namespace == "" {
		return nil, fmt.Errorf("events: an event needs a namespace")
	}
	return s.events.Create(ctx, e)
}

func (s *Sink) Update(ctx context.Context, e *eventsv1.Event) (*eventsv1.Event, error) {
	if e.Namespace == "" {
		return nil, fmt.Errorf("events: an event needs a namespace")
	}
	return s.events.Update(ctx, e)
}

func (s *Sink) Patch(ctx context.Context, e *eventsv1.Event, data []byte) (*eventsv1.Event, error) {
	if e.Namespace == "" {
		return nil, fmt.Errorf("events: an event needs a namespace")
	}
	return s.events.Patch(ctx, client.KeyOf(e), client.RawPatch(types.StrategicMergePatchType, data))
}

// Recorder records events by a client, as a reporting controller.
type Recorder struct {
	recorder toolsevents.EventRecorderLogger
	scheme   *schemes.Composite
}

var _ toolsevents.EventRecorder = (*Recorder)(nil)

// New returns a recorder of events by a client, as a reporting controller,
// which records them until ctx is done.
func New(ctx context.Context, c client.Retypeable, reportingController string) *Recorder {
	b := toolsevents.NewBroadcaster(NewSink(c))
	if err := b.StartRecordingToSinkWithContext(ctx); err != nil {
		// it only errs if it was started already, which it wasn't
		panic(err)
	}
	go func() {
		<-ctx.Done()
		b.Shutdown()
	}()
	scheme := c.Untyped().Scheme()
	return &Recorder{recorder: b.NewRecorder(scheme.Scheme(schemes.Types), reportingController), scheme: scheme}
}

// Eventf records an event of an object, regarding, related to another, if
// related isn't nil: of a type, corev1.EventTypeNormal or
// corev1.EventTypeWarning; of a reason, why it happened, and an action,
// what happened, each in UpperCamelCase; and of a note, formatted of args.
// An event that can't be of the objects, such as of an object without a
// namespace or a kind, isn't recorded.
func (r *Recorder) Eventf(regarding runtime.Object, related runtime.Object, eventtype, reason, action, note string, args ...any) {
	reg := r.reference(regarding)
	if reg == nil {
		return
	}
	var rel runtime.Object
	if related != nil {
		if ref := r.reference(related); ref != nil {
			rel = ref
		}
	}
	r.recorder.Eventf(reg, rel, eventtype, reason, action, note, args...)
}

// reference returns a reference to an object, of its kind as the client's
// scheme says, or nil if it hasn't one.
func (r *Recorder) reference(obj runtime.Object) *corev1.ObjectReference {
	if ref, ok := obj.(*corev1.ObjectReference); ok {
		return ref
	}
	o, ok := obj.(metav1.Object)
	if !ok {
		return nil
	}
	gvk, err := client.KindOf(r.scheme, obj)
	if err != nil {
		return nil
	}
	apiVersion, kind := gvk.ToAPIVersionAndKind()
	return &corev1.ObjectReference{
		APIVersion:      apiVersion,
		Kind:            kind,
		Namespace:       o.GetNamespace(),
		Name:            o.GetName(),
		UID:             o.GetUID(),
		ResourceVersion: o.GetResourceVersion(),
	}
}
