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

package cache

import (
	"fmt"
	"reflect"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"

	"reconciler.io/dies/client/v2"
)

// Labels makes an informer of the objects a label selector selects. The
// informers of a kind's scope share a source of the tightest selector each
// of theirs implies, which may hold objects none of them select; each
// informer's reads and handlers see only those its own selects.
func Labels(sel labels.Selector) InformOption { return labelsOption{sel} }

type labelsOption struct{ labels.Selector }

func (o labelsOption) applyToInform(r *registration) {
	if o.Selector != nil {
		r.labels = labelString(o.Selector)
	}
}

// Fields makes an informer of the objects a field selector selects, of the
// fields its kind is selected by, as [Labels] does of labels.
func Fields(sel fields.Selector) InformOption { return fieldsOption{sel} }

type fieldsOption struct{ fields.Selector }

func (o fieldsOption) applyToInform(r *registration) {
	if o.Selector != nil {
		r.fields = fieldString(o.Selector)
	}
}

// Resync re-delivers each object to the informer's handlers each period,
// as modified, unchanged, as a client-go informer's resync does, for
// handlers that reconcile what they don't otherwise see change.
type Resync time.Duration

func (o Resync) applyToInform(r *registration) { r.resync = time.Duration(o) }

// Handler is told of the changes of the objects an informer informs of.
type Handler interface {
	// OnAdd is told of an object added, or there when the handler was
	// added, of the initial list.
	OnAdd(obj *unstructured.Unstructured, initial bool)
	// OnUpdate is told of an object changed, or resynced, unchanged.
	OnUpdate(old, obj *unstructured.Unstructured)
	// OnDelete is told of an object deleted, or no longer informed of.
	OnDelete(obj *unstructured.Unstructured)
}

// HandlerFuncs is a [Handler] of functions, each of which may be nil.
type HandlerFuncs struct {
	AddFunc    func(obj *unstructured.Unstructured, initial bool)
	UpdateFunc func(old, obj *unstructured.Unstructured)
	DeleteFunc func(obj *unstructured.Unstructured)
}

func (f HandlerFuncs) OnAdd(obj *unstructured.Unstructured, initial bool) {
	if f.AddFunc != nil {
		f.AddFunc(obj, initial)
	}
}

func (f HandlerFuncs) OnUpdate(old, obj *unstructured.Unstructured) {
	if f.UpdateFunc != nil {
		f.UpdateFunc(old, obj)
	}
}

func (f HandlerFuncs) OnDelete(obj *unstructured.Unstructured) {
	if f.DeleteFunc != nil {
		f.DeleteFunc(obj)
	}
}

// AddHandler adds a handler of the changes of the objects the informer
// informs of, told of each object there, and then of each change, in
// order, across the cache's handovers between sources, until the informer
// is stopped, or the function returned is called. Each change is of a copy
// of the object, which the handler may keep.
func (i *Informer) AddHandler(h Handler) (remove func(), err error) {
	r, err := i.Handle(h)
	if err != nil {
		return nil, err
	}
	return r.Remove, nil
}

// Handle adds a handler as [Informer.AddHandler] does, returning its
// registration, which says when the handler has been told of every object
// there when it was added, as a client-go informer's registration does.
func (i *Informer) Handle(h Handler) (*Registration, error) {
	// with mu held, so that an informer that stops meanwhile stops it too
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.stopped {
		return nil, fmt.Errorf("cache: the informer of %s was stopped", i.kc.gvk)
	}
	v := i.kc.handle(i.r, h)
	i.handlers[v] = struct{}{}
	return &Registration{i: i, v: v}, nil
}

// Registration is a handler added to an informer.
type Registration struct {
	i *Informer
	v *view
}

// Remove removes the handler: it is told of nothing more, once what it is
// being told of, if anything, returns.
func (r *Registration) Remove() {
	r.v.Stop()
	r.i.mu.Lock()
	defer r.i.mu.Unlock()
	delete(r.i.handlers, r.v)
}

// HasSynced reports whether the handler has been told of every object
// there when it was added, as of the initial list. Once it has, it stays so.
func (r *Registration) HasSynced() bool { return r.v.synced() }

// TypedHandler is told of the changes of objects of type O.
type TypedHandler[O client.Object] struct {
	OnAdd    func(obj O, initial bool)
	OnUpdate func(old, obj O)
	OnDelete func(obj O)
}

// AddTypedHandler adds a handler of objects of type O to an informer, each
// object converted from what the cache holds as a typed client converts it.
//
// The handler isn't told of an object that doesn't convert, as of one that
// isn't what O has it as, until it does: then the object is added, not of the
// initial list, or if the handler was told of it before, updated, from the last
// it was told of. It is told of the deletion of each object it was told of: if
// the object no longer converted, of the last it was told of.
func AddTypedHandler[O client.Object](i *Informer, h TypedHandler[O]) (remove func(), err error) {
	scheme := i.kc.engine.Scheme()
	var zero O
	like := reflect.New(reflect.TypeOf(zero).Elem()).Interface().(client.Object)
	return i.AddHandler(&typedHandler[O]{
		h: h,
		as: func(u *unstructured.Unstructured) (O, bool) {
			obj, err := client.FromUnstructured(scheme, u, like)
			if err != nil {
				return zero, false
			}
			o, ok := obj.(O)
			return o, ok
		},
		last: map[client.ObjectKey]O{},
	})
}

// typedHandler is a [Handler] that tells a [TypedHandler] of the objects that
// convert. A handler is told of one change at a time.
type typedHandler[O client.Object] struct {
	h  TypedHandler[O]
	as func(u *unstructured.Unstructured) (O, bool)
	// last is what the handler was last told of each object that no longer
	// converts
	last map[client.ObjectKey]O
}

func (t *typedHandler[O]) OnAdd(u *unstructured.Unstructured, initial bool) {
	if o, ok := t.as(u); ok && t.h.OnAdd != nil {
		t.h.OnAdd(o, initial)
	}
}

func (t *typedHandler[O]) OnUpdate(oldU, u *unstructured.Unstructured) {
	key := client.KeyOf(u)
	old, told := t.last[key]
	if !told {
		old, told = t.as(oldU)
	}
	o, ok := t.as(u)
	if !ok {
		if told {
			t.last[key] = old
		}
		return
	}
	delete(t.last, key)
	switch {
	case !told && t.h.OnAdd != nil:
		t.h.OnAdd(o, false)
	case told && t.h.OnUpdate != nil:
		t.h.OnUpdate(old, o)
	}
}

func (t *typedHandler[O]) OnDelete(u *unstructured.Unstructured) {
	key := client.KeyOf(u)
	o, ok := t.as(u)
	if !ok {
		o, ok = t.last[key]
	}
	delete(t.last, key)
	if ok && t.h.OnDelete != nil {
		t.h.OnDelete(o)
	}
}

// StripManagedFields is a transform, for [WithTransform], that drops an
// object's managed fields, which a controller rarely reads, to hold less.
func StripManagedFields(u *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	u.SetManagedFields(nil)
	return u, nil
}
