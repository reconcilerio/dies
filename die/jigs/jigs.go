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

// Package jigs holds dies and unstructured objects in the shape of another
// type, so the same tools work on each of them. As a jig in a workshop holds
// material in place for an operation, a jig here holds a source die so that
// it can be worked through a die of the jig's type: the locations of the
// jig's type are bound to those of each source type or kind, directly,
// through transforms, or as an aggregate of several sources.
package jigs

import (
	"errors"
	"fmt"
	"reflect"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// A jig holds a source die as a die of another type, V. Each location of V
// is bound to a location of the source, separately for each source type, so
// one jig can hold different types the same way: the template of a
// Deployment is at .spec.template, of a CronJob at
// .spec.jobTemplate.spec.template.
//
// A jig holds no state of its own. Reads and writes go to the source, so a
// write through a jig is recorded as intent on the source, and the source's
// patches carry it. The jig of an immutable die is an immutable die, which
// reads; of a mutable die, a mutable die, which also writes.

// Jig holds sources as dies of type V. Typed sources are bound by their
// type; unstructured objects by their kind, with a fallback for kinds without
// bindings of their own.
type Jig[V any, VD base.DieOf[V, VD, VDM], VDM base.DieMutOf[V, VD, VDM]] struct {
	sources map[reflect.Type][]Binding
	kinds   map[schema.GroupVersionKind][]Binding
	unknown []Binding
}

// Binding binds a location of a jig to a location of a source: made by
// [Bind], [BindVia], [BindPath], [BindPathVia] and [BindAll].
type Binding = core.Binding

// NewJig returns a jig with no sources, of the type of a blank, such as
// PodSpecableBlank: the blank gives the jig's types, so they needn't be
// spelled out.
//
//	var PodSpecableJig = jigs.NewJig(PodSpecableBlank).
//		MustClamp(dieappsv1.DeploymentBlank, …)
func NewJig[V any, VD base.DieOf[V, VD, VDM], VDM base.DieMutOf[V, VD, VDM]](blank VD) *Jig[V, VD, VDM] {
	return &Jig[V, VD, VDM]{sources: map[reflect.Type][]Binding{}, kinds: map[schema.GroupVersionKind][]Binding{}}
}

// Bind binds a location of a jig to a location of a source. Both are
// locations navigated from blanks, and must hold the same type of value, so
// a binding of mismatched types does not compile:
//
//	Bind(PodSpecableBlank.Template(), dieappsv1.DeploymentBlank.Spec().Template())
func Bind[X any](jig, source base.LocatedAs[X]) Binding { return bind(jig, source) }

// bind binds a jig location to a source location, recording why it can't, if
// it can't, for the jig to report.
func bind(jig, source base.Located) Binding {
	vroot, verr := core.RootOf(jig)
	root, serr := core.RootOf(source)
	return core.WithErr(core.NewBinding(jig.DiePath(), source.DiePath(), vroot, root, nil, nil),
		errors.Join(verr, serr, core.One(jig.DiePath()), core.One(source.DiePath())))
}

// BindPath binds a location of a jig to a path in an unstructured object,
// for [Jig.ClampKind] and [Jig.ClampUnknownKinds].
func BindPath[X any](jig base.LocatedAs[X], path string) Binding {
	vroot, err := core.RootOf(jig)
	return core.WithErr(core.NewBinding(jig.DiePath(), core.ParsePath(path), vroot, nil, nil, nil), err)
}

// BindPathVia binds a location of a jig to a path in an unstructured object
// through a transform.
func BindPathVia[S, V any](jig base.LocatedAs[V], path string, t Transform[S, V]) Binding {
	b := BindPath[V](jig, path)
	b = core.WithTransform(b, newTransform(t))
	return b
}

// Transform converts between a source value S and a jig value V. It must be
// lossless both ways:
//
//   - get-put: writing back what was read changes nothing,
//     From(To(s), s) == s
//   - put-get: what was written reads back unchanged, To(From(v, s)) == v
//
// [Transform.From] receives the current source value, so that what the jig
// does not show is kept. Put-get is checked on every write through a
// transform: a jig value the source cannot represent is an error, rather than
// being changed. Check get-put with [CheckTransform].
type Transform[S, V any] struct {
	// To presents a source value as a jig value.
	To func(s S) V
	// From updates a source value from a jig value.
	From func(v V, s S) S
}

// Elements lifts a transform of elements to one of lists of them: each jig
// element is presented of its source element, and written back over the
// source element of the same key, so that what the jig doesn't show of each,
// as a legacy condition's lastUpdateTime, is kept, as a transform's From
// keeps what the jig doesn't show of a value. A jig element of a key the
// source hasn't is written over the zero source element. The lists are in
// the jig's order; a nil list is nil.
//
//	var Conditions = jigs.Elements(Condition,
//		func(c appsv1.DeploymentCondition) string { return string(c.Type) },
//		func(c metav1.Condition) string { return c.Type },
//	)
func Elements[S, V any, K comparable](t Transform[S, V], sourceKey func(S) K, jigKey func(V) K) Transform[[]S, []V] {
	return Transform[[]S, []V]{
		To: func(s []S) []V {
			if s == nil {
				return nil
			}
			out := make([]V, len(s))
			for i, e := range s {
				out[i] = t.To(e)
			}
			return out
		},
		From: func(v []V, s []S) []S {
			if v == nil {
				return nil
			}
			prev := make(map[K]S, len(s))
			for _, e := range s {
				prev[sourceKey(e)] = e
			}
			out := make([]S, len(v))
			for i, e := range v {
				out[i] = t.From(e, prev[jigKey(e)])
			}
			return out
		},
	}
}

// CheckTransform checks the laws of a transform over sample source values,
// and jig values written to each of them.
func CheckTransform[S, V any](t Transform[S, V], sources []S, jigs []V) error {
	var errs []error
	for _, s := range sources {
		if got := t.From(t.To(s), s); !reflect.DeepEqual(got, s) {
			errs = append(errs, fmt.Errorf("get-put: writing back %+v read from %+v changed it to %+v", t.To(s), s, got))
		}
		for _, v := range jigs {
			if got := t.To(t.From(v, s)); !reflect.DeepEqual(got, v) {
				errs = append(errs, fmt.Errorf("put-get: %+v written to %+v reads back as %+v", v, s, got))
			}
		}
	}
	return errors.Join(errs...)
}

// BindVia binds a location of a jig to a location of a source through a
// transform between their values:
//
//	BindVia(ContainerImageBlank.Image(), diecorev1.ContainerBlank.Image(), imageReference)
func BindVia[S, V any](jig base.LocatedAs[V], source base.LocatedAs[S], t Transform[S, V]) Binding {
	return core.WithTransform(bind(jig, source), newTransform(t))
}

func newTransform[S, V any](t Transform[S, V]) *core.Transform {
	return &core.Transform{
		Stype: reflect.TypeFor[S](),
		To:    func(s reflect.Value) reflect.Value { return reflect.ValueOf(t.To(s.Interface().(S))) },
		From: func(v, s reflect.Value) reflect.Value {
			return reflect.ValueOf(t.From(v.Interface().(V), s.Interface().(S)))
		},
	}
}

// IsBound reports whether a location within a die, such as a jig's field, is
// bound by its jig to its source: within a binding, or above some. A jig
// needn't bind every location of its type for every source, and writing a
// location it doesn't bind panics, so code that writes through a jig of any
// source checks first. Reading a location it doesn't bind reads as absent.
// Every location of a die that isn't a jig is bound.
func IsBound(l base.Located) bool {
	h, _, ok := core.StateOf(l)
	if r, handle := l.(interface{ DieRoot() base.Die }); handle {
		h, _, ok = core.StateOf(r.DieRoot())
	}
	return ok && h.Bound(l.DiePath())
}

// Clamp binds the jig to a source type, given as its blank. It returns an
// error if a binding is from another type, or couldn't be made.
func (v *Jig[V, VD, VDM]) Clamp(source base.Located, bindings ...Binding) (*Jig[V, VD, VDM], error) {
	st, err := core.RootOf(source)
	if err != nil {
		return nil, err
	}
	vt := reflect.TypeFor[V]()
	for _, b := range bindings {
		if err := core.BindingErr(b); err != nil {
			return nil, err
		}
		if jig, src, vroot, root := core.BindingInfo(b); vroot != vt || root != st {
			return nil, core.Errorf("die: binding %s to %s is from %s to %s, not %s to %s", jig, src, vroot, root, vt, st)
		}
	}
	v.sources[st] = append(v.sources[st], bindings...)
	return v, nil
}

// MustClamp is [Jig.Clamp], panicking rather than returning an error.
func (v *Jig[V, VD, VDM]) MustClamp(source base.Located, bindings ...Binding) *Jig[V, VD, VDM] {
	return core.Must(v.Clamp(source, bindings...))
}

// ClampKind binds the jig to unstructured objects of a kind, by path.
func (v *Jig[V, VD, VDM]) ClampKind(gvk schema.GroupVersionKind, bindings ...Binding) (*Jig[V, VD, VDM], error) {
	if err := v.untyped(gvk.String(), bindings); err != nil {
		return nil, err
	}
	v.kinds[gvk] = append(v.kinds[gvk], bindings...)
	return v, nil
}

// MustClampKind is [Jig.ClampKind], panicking rather than returning an error.
func (v *Jig[V, VD, VDM]) MustClampKind(gvk schema.GroupVersionKind, bindings ...Binding) *Jig[V, VD, VDM] {
	return core.Must(v.ClampKind(gvk, bindings...))
}

// ClampUnknownKinds binds the jig to unstructured objects of any kind without
// bindings of its own, by path.
func (v *Jig[V, VD, VDM]) ClampUnknownKinds(bindings ...Binding) (*Jig[V, VD, VDM], error) {
	if err := v.untyped("unknown kinds", bindings); err != nil {
		return nil, err
	}
	v.unknown = append(v.unknown, bindings...)
	return v, nil
}

// MustClampUnknownKinds is [Jig.ClampUnknownKinds], panicking rather than returning an
// error.
func (v *Jig[V, VD, VDM]) MustClampUnknownKinds(bindings ...Binding) *Jig[V, VD, VDM] {
	return core.Must(v.ClampUnknownKinds(bindings...))
}

func (v *Jig[V, VD, VDM]) untyped(what string, bindings []Binding) error {
	vt := reflect.TypeFor[V]()
	for _, b := range bindings {
		if err := core.BindingErr(b); err != nil {
			return err
		}
		if jig, _, vroot, root := core.BindingInfo(b); vroot != vt || root != nil {
			return core.Errorf("die: binding %s for %s must be from %s to a path", jig, what, vt)
		}
	}
	return nil
}

// Hold returns the jig of an immutable die, an immutable die of the jig's type,
// if the jig has bindings for the source's type, or for an unstructured die,
// its kind. A mutable die has [Jig.HoldMut].
//
// The source is checked once, here, so that the jig's reads can't fail. It
// returns an error when an unstructured die's kind can't be read, or the
// source can't be held as V, such as unstructured content of another shape
// than V's bindings read, or an element in more than one list an aggregate
// binds. A change made to the source directly, not through the jig, that
// leaves it unable to be held so makes the jig's reads panic.
func (v *Jig[V, VD, VDM]) Hold(source base.ImmutableDie) (VD, bool, error) {
	var zero VD
	src, ok, err := v.sourceOf(source)
	if !ok || err != nil {
		return zero, ok, err
	}
	h, err := v.checked(src)
	if err != nil {
		return zero, true, err
	}
	return dies.Wrap[VD](h, nil), true, nil
}

// MustHold is [Jig.Hold], panicking rather than returning an error.
func (v *Jig[V, VD, VDM]) MustHold(source base.ImmutableDie) (VD, bool) {
	d, ok, err := v.Hold(source)
	core.Check(err)
	return d, ok
}

// HoldMut returns the jig of a mutable die, a mutable die of the jig's type
// whose writes are writes to the source, if the jig has bindings for the
// source's type, or for an unstructured die, its kind, checking the source as
// [Jig.Hold] does. An immutable die has [Jig.Hold].
func (v *Jig[V, VD, VDM]) HoldMut(source base.MutableDie) (VDM, bool, error) {
	var zero VDM
	src, ok, err := v.sourceOf(source)
	if !ok || err != nil {
		return zero, ok, err
	}
	h, err := v.checked(src)
	if err != nil {
		return zero, true, err
	}
	return dies.Wrap[VDM](h, nil), true, nil
}

// MustHoldMut is [Jig.HoldMut], panicking rather than returning an error.
func (v *Jig[V, VD, VDM]) MustHoldMut(source base.MutableDie) (VDM, bool) {
	d, ok, err := v.HoldMut(source)
	core.Check(err)
	return d, ok
}

func (v *Jig[V, VD, VDM]) sourceOf(source base.Die) (core.SourceAt, bool, error) {
	h, at, ok := core.StateOf(source)
	if !ok {
		return core.SourceAt{}, false, nil
	}
	if len(at) == 0 && core.UnstructuredValue(h.Base.Type()) {
		ds := core.DieSource{H: h}
		gvk, err := ds.GVK()
		if err != nil {
			return core.SourceAt{}, false, err
		}
		binds, ok := v.forKind(gvk)
		return core.SourceAt{Src: ds, Binds: binds}, ok, nil
	}
	binds, ok := v.sources[core.Deref(core.TypeAt(h.Base.Type(), at))]
	return core.SourceAt{Src: core.HolderSource{H: h}, At: at, Binds: binds}, ok, nil
}

// HoldUnstructured returns the jig of an unstructured object, if the jig has
// bindings for its kind: a mutable die, which changes the object in place, as
// an unstructured object has no intent to record, unlike an unstructured die.
// The object is checked as [Jig.Hold] checks a source.
func (v *Jig[V, VD, VDM]) HoldUnstructured(u *unstructured.Unstructured) (VDM, bool, error) {
	var zero VDM
	binds, ok := v.forKind(u.GroupVersionKind())
	if !ok {
		return zero, false, nil
	}
	h, err := v.checked(core.SourceAt{Src: core.UnstructuredSource{Obj: u}, Binds: binds})
	if err != nil {
		return zero, true, err
	}
	return dies.Wrap[VDM](h, nil), true, nil
}

// MustHoldUnstructured is [Jig.HoldUnstructured], panicking rather than returning an
// error.
func (v *Jig[V, VD, VDM]) MustHoldUnstructured(u *unstructured.Unstructured) (VDM, bool) {
	d, ok, err := v.HoldUnstructured(u)
	core.Check(err)
	return d, ok
}

// checked returns the holder of the jig of a source, once its value is read
// through every binding.
func (v *Jig[V, VD, VDM]) checked(src core.SourceAt) (*core.Holder, error) {
	h := v.holder(src)
	if err := h.View.CheckShapes(); err != nil {
		return nil, core.Errorf("die: the source can't be held as a %s: %w", reflect.TypeFor[V](), err)
	}
	val, err := h.ValueAt(nil)
	if err == nil {
		// unstructured content, read as V, has no schema of its own to
		// refuse duplicate keys with
		err = core.CheckKeys(val)
	}
	if err != nil {
		return nil, core.Errorf("die: the source can't be held as a %s: %w", reflect.TypeFor[V](), err)
	}
	return h, nil
}

// holder returns the holder of the jig of a source.
func (v *Jig[V, VD, VDM]) holder(src core.SourceAt) *core.Holder {
	var base V
	h := &core.Holder{
		Base:    reflect.ValueOf(base),
		Mutable: src.Src.Mutable(),
		View:    &core.Viewing{Src: src.Src, At: src.At, Binds: src.Binds, Vtype: reflect.TypeFor[V]()},
	}
	// a jig of one die is made from it; of several, from none of them
	if ds, ok := src.Src.(core.DieSource); ok {
		h.DerivedFrom(ds.H, src.At)
	}
	return h
}

func (v *Jig[V, VD, VDM]) forKind(gvk schema.GroupVersionKind) ([]Binding, bool) {
	if binds, ok := v.kinds[gvk]; ok {
		return binds, true
	}
	return v.unknown, v.unknown != nil
}
