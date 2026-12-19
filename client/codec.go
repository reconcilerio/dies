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

package client

import (
	"fmt"
	"reflect"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/schemes"
)

// A typed client sends and receives unstructured objects, by its untyped
// client. It converts the objects it is given to them, and what the server
// returns to new values of its type: a Go type by the unstructured
// converter, a die by feeding a new mutable die, which for an immutable die
// is then made immutable. These are exported for adapters of other clients,
// which convert objects of types known only when they're called.

// KindOf returns the kind of an object: the kind the scheme registers its
// type as, or else, for a type it doesn't register, or an unstructured
// object of any type, the object's own.
func KindOf(scheme *schemes.Composite, obj runtime.Object) (schema.GroupVersionKind, error) {
	if _, ok := obj.(runtime.Unstructured); !ok {
		if gvks, _, err := scheme.ObjectKinds(obj); err == nil && len(gvks) > 0 {
			return gvks[0], nil
		}
	}
	if gvk := obj.GetObjectKind().GroupVersionKind(); !gvk.Empty() {
		return gvk, nil
	}
	return schema.GroupVersionKind{}, fmt.Errorf("client: no kind for %T: it isn't registered, and doesn't say its kind", obj)
}

// ToUnstructured returns an object as an unstructured object, of a kind, or,
// if gvk is empty, of the object's, as [KindOf] says.
func ToUnstructured(scheme *schemes.Composite, obj Object, gvk schema.GroupVersionKind) (*unstructured.Unstructured, error) {
	if gvk.Empty() {
		var err error
		if gvk, err = KindOf(scheme, obj); err != nil {
			return nil, err
		}
	}
	var u *unstructured.Unstructured
	switch o := obj.(type) {
	case *unstructured.Unstructured:
		u = o.DeepCopy()
	case die.DieObject:
		var err error
		if u, err = die.ReleaseUnstructured(o); err != nil {
			return nil, err
		}
	default:
		content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
		if err != nil {
			return nil, fmt.Errorf("client: encoding %T: %w", obj, err)
		}
		u = &unstructured.Unstructured{Object: content}
	}
	u.SetGroupVersionKind(gvk)
	return u, nil
}

// FromUnstructured returns an unstructured object as a new value of like's
// type, which like may be a zero value of: of the type the scheme registers,
// or else made of the type itself; an unstructured die's of like's mold.
func FromUnstructured(scheme *schemes.Composite, u *unstructured.Unstructured, like Object) (Object, error) {
	switch l := like.(type) {
	case *unstructured.Unstructured:
		return u, nil
	case runtime.Unstructured:
		return fromUnstructuredAs(l, u)
	}
	_, cat, err := scheme.SchemeFor(like)
	if err != nil {
		// a type the scheme doesn't register is made of its own type
		return fromType(like, u)
	}
	gvk := u.GroupVersionKind()
	if kinds, _, err := scheme.ObjectKinds(like); err == nil && len(kinds) > 0 {
		gvk = kinds[0]
	}
	var out runtime.Object
	switch cat {
	case schemes.Types:
		if out, err = scheme.NewFor(gvk, schemes.Types); err != nil {
			return nil, err
		}
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.UnstructuredContent(), out); err != nil {
			return nil, fmt.Errorf("client: decoding %s as %T: %w", gvk, out, err)
		}
	case schemes.Dies, schemes.DieMuts:
		n, err := scheme.NewFor(gvk, schemes.DieMuts)
		if err != nil {
			return nil, err
		}
		m, ok := n.(interface {
			die.MutableDie
			die.DieObject
		})
		if !ok {
			return nil, fmt.Errorf("client: %T, registered as the mutable die of %s, isn't a mutable object die", n, gvk)
		}
		if err := die.FeedUnstructured(m, u); err != nil {
			return nil, err
		}
		out = m
		if cat == schemes.Dies {
			out = base.ImmutableOf(m).(runtime.Object)
		}
	}
	if reflect.TypeOf(out) != reflect.TypeOf(like) {
		return nil, fmt.Errorf("client: decoded %s as %T, want %T", gvk, out, like)
	}
	return out.(Object), nil
}

// fromUnstructuredAs returns an unstructured object as a new value of the
// type of like, an unstructured object other than an
// [unstructured.Unstructured], such as an unstructured die, which makes the
// new value itself: an unstructured die's is of its mold.
func fromUnstructuredAs(like runtime.Unstructured, u *unstructured.Unstructured) (Object, error) {
	n := like.NewEmptyInstance()
	var out runtime.Object = n
	if m, ok := n.(interface {
		die.MutableDie
		die.DieObject
	}); ok {
		if err := die.FeedUnstructured(m, u); err != nil {
			return nil, err
		}
		if _, ok := like.(die.ImmutableDie); ok {
			out = base.ImmutableOf(m).(runtime.Object)
		}
	} else {
		n.SetUnstructuredContent(u.UnstructuredContent())
	}
	if reflect.TypeOf(out) != reflect.TypeOf(like) {
		return nil, fmt.Errorf("client: decoded %s as %T, want %T", u.GroupVersionKind(), out, like)
	}
	return out.(Object), nil
}

// fromType returns an unstructured object as a new value of like's type,
// made of the type itself, for a type the scheme doesn't register: a Go
// type by the unstructured converter; a mutable die by feeding a new one;
// and an immutable die by feeding a mutable copy of a new one, made
// immutable.
func fromType(like Object, u *unstructured.Unstructured) (Object, error) {
	t := reflect.TypeOf(like)
	if t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("client: decoding %s as a %T: its type isn't a pointer to a struct", u.GroupVersionKind(), like)
	}
	fresh := reflect.New(t.Elem()).Interface()
	type mutableObject interface {
		die.MutableDie
		die.DieObject
	}
	switch d := fresh.(type) {
	case die.ImmutableDie:
		m, ok := base.MutableOf(d).(mutableObject)
		if !ok {
			return nil, fmt.Errorf("client: %T isn't an object die", like)
		}
		if err := die.FeedUnstructured(m, u); err != nil {
			return nil, err
		}
		return base.ImmutableOf(m).(Object), nil
	case mutableObject:
		if err := die.FeedUnstructured(d, u); err != nil {
			return nil, err
		}
		return d.(Object), nil
	case Object:
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.UnstructuredContent(), d); err != nil {
			return nil, fmt.Errorf("client: decoding %s as a %T: %w", u.GroupVersionKind(), like, err)
		}
		return d, nil
	}
	return nil, fmt.Errorf("client: %T isn't an object", like)
}

// StripToMetadata returns an object's metadata only, as an unstructured
// object of its apiVersion and kind, as a read with [MetadataOnly] returns
// it.
func StripToMetadata(u *unstructured.Unstructured) *unstructured.Unstructured {
	out := &unstructured.Unstructured{Object: map[string]any{}}
	for _, k := range []string{"apiVersion", "kind"} {
		if v, ok := u.Object[k]; ok {
			out.Object[k] = v
		}
	}
	if m, ok := u.Object["metadata"].(map[string]any); ok {
		out.Object["metadata"] = runtime.DeepCopyJSON(m)
	}
	return out
}
