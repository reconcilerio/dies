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

package core

import (
	"reflect"
	"slices"
)

// Binding binds a location of a view to a location of a source.
type Binding struct {
	view, src   Path
	vroot, root reflect.Type
	// tf transforms the source value into the view value, and back
	tf *Transform
	// agg aggregates the elements of several source locations
	agg *Aggregate
	// err is why the binding couldn't be made, reported where it's used
	err error
}

// RootOf returns the type of the root die a location is within.
func RootOf(l Located) (reflect.Type, error) {
	t, ok := RootTypeOf(l)
	if !ok {
		return nil, Errorf("die: %s is not a location within a die", l.DiePath())
	}
	return t, nil
}

// BindingErr returns why a binding couldn't be made, if it couldn't.
func BindingErr(b Binding) error { return b.err }

// WithErr returns a binding that couldn't be made, for err, if it's set.
func WithErr(b Binding, err error) Binding {
	if err != nil && b.err == nil {
		b.err = err
	}
	return b
}

type Transform struct {
	// stype is the source type, for sources with no types of their own
	Stype reflect.Type
	To    func(s reflect.Value) reflect.Value
	From  func(v, s reflect.Value) reflect.Value
}

// NewBinding binds a location of a view to a location of a source, through
// a transform or an aggregate if either is given. The source's root is nil
// for a path in an unstructured object.
func NewBinding(view, src Path, vroot, root reflect.Type, tf *Transform, agg *Aggregate) Binding {
	return Binding{view: view, src: src, vroot: vroot, root: root, tf: tf, agg: agg}
}

// WithTransform returns a binding through a transform.
func WithTransform(b Binding, tf *Transform) Binding {
	b.tf = tf
	return b
}

// BindingInfo returns where a binding binds, and the types of the roots of
// its locations.
func BindingInfo(b Binding) (view, src Path, vroot, root reflect.Type) {
	return b.view, b.src, b.vroot, b.root
}

// IsAggregate reports whether a binding binds a list map to the elements of
// sources, which is written element by element, by key.
func IsAggregate(b Binding) bool { return b.agg != nil }

// wholeView is a view of the whole of a location in a source, as a type t.
func WholeView(src source, at Path, t reflect.Type) *Viewing {
	return &Viewing{Src: src, At: at, Binds: []Binding{{}}, Vtype: t}
}

type SourceAt struct {
	Src   source
	At    Path
	Binds []Binding
}

// viewing is the state of a view: where its source is, and how it is bound.
type Viewing struct {
	Src   source
	At    Path
	Binds []Binding
	Vtype reflect.Type
}

var ErrReadOnlyJig = Errorf("die: a jig of an immutable die is read-only")

// within finds the binding that contains a view path, the longest if they
// nest, with the rest of the path below it.
func (v *Viewing) within(p Path) (Binding, Path, bool) {
	var best Binding
	found := false
	for _, b := range v.Binds {
		if p.hasPrefix(b.view) && (!found || len(b.view) > len(best.view)) {
			best, found = b, true
		}
	}
	if !found {
		return Binding{}, nil, false
	}
	return best, p[len(best.view):], true
}

// Bound reports whether a jig binds a location, at or within a binding or
// above some: a write elsewhere panics. Every location of a die that isn't a
// jig is bound.
func (h *Holder) Bound(p Path) bool {
	if h.View == nil {
		return true
	}
	_, _, within := h.View.within(p)
	return within || len(h.View.below(p)) > 0
}

// below finds the bindings for locations under a view path.
func (v *Viewing) below(p Path) []Binding {
	var out []Binding
	for _, b := range v.Binds {
		if len(b.view) > len(p) && b.view.hasPrefix(p) {
			out = append(out, b)
		}
	}
	return out
}

func (v *Viewing) source(b Binding, rest Path) Path { return v.At.join(b.src).join(rest) }

func (v *Viewing) valueAt(p Path) (reflect.Value, error) {
	if b, rest, ok := v.within(p); ok {
		return v.read(b, rest)
	}
	// a location above the bindings is assembled from them
	var ov *Onode
	for _, b := range v.below(p) {
		val, err := v.read(b, nil)
		if err != nil {
			return reflect.Value{}, err
		}
		ov = with(ov, b.view[len(p):], SetOp(OpSet, val))
	}
	out := reflect.New(TypeAt(v.Vtype, p)).Elem()
	if ov != nil {
		if err := applyKids(out, ov); err != nil {
			return reflect.Value{}, err
		}
	}
	return out, nil
}

// read returns the view value at a path within a binding.
func (v *Viewing) read(b Binding, rest Path) (reflect.Value, error) {
	if b.agg != nil {
		return v.readAggregate(b, rest)
	}
	t := TypeAt(v.Vtype, b.view.join(rest))
	if b.tf == nil {
		return v.Src.valueAt(v.source(b, rest), t)
	}
	sv, err := v.sourceValue(b)
	if err != nil {
		return reflect.Value{}, err
	}
	val := adapt(b.tf.To(sv), TypeAt(v.Vtype, b.view))
	for _, s := range rest {
		if val, err = descend(val, s); err != nil {
			return reflect.Value{}, err
		}
	}
	return adapt(DeepCopy(val), t), nil
}

// sourceValue is the source value of a binding with a transform.
func (v *Viewing) sourceValue(b Binding) (reflect.Value, error) {
	sp := v.source(b, nil)
	t := v.Src.typeAt(sp)
	if t == nil {
		t = b.tf.Stype
	}
	return v.Src.valueAt(sp, t)
}

func (v *Viewing) has(p Path) (bool, error) {
	if b, rest, ok := v.within(p); ok {
		if b.agg != nil {
			return v.hasAggregate(b, rest)
		}
		if b.tf != nil && len(rest) > 0 {
			val, err := v.read(b, rest)
			return err == nil && !val.IsZero(), err
		}
		return v.Src.has(v.source(b, rest))
	}
	for _, b := range v.below(p) {
		has, err := v.Src.has(v.source(b, nil))
		if err != nil || has {
			return has, err
		}
	}
	return false, nil
}

// fieldAt returns the field a view path ends at, or nil if it ends elsewhere.
func (v *Viewing) fieldAt(p Path) *FieldDesc { return listFieldAt(v.Vtype, p) }

// presence returns the presence of the value at a view path: its source's,
// through its bindings, but for one with a transform, whose value is another.
func (v *Viewing) presence(p Path) *pnode {
	if b, rest, ok := v.within(p); ok {
		switch {
		case b.agg != nil:
			return v.presenceOfAggregate(b, rest)
		case b.tf != nil:
			return nil
		}
		return v.Src.presence(v.source(b, rest), TypeAt(v.Vtype, p), v.fieldAt(p))
	}
	var out *pnode
	for _, b := range v.below(p) {
		w := v.presence(b.view)
		gone := w == nil && v.gone(b)
		if w == nil && !gone {
			continue
		}
		if out == nil {
			out = &pnode{loose: true}
		}
		at := out
		rel := b.view[len(p):]
		for _, s := range rel[:len(rel)-1] {
			k := at.kid(s)
			if k == nil {
				k = &pnode{loose: true}
				at.setKid(s, k)
			}
			at = k
		}
		if at.setKid(rel[len(rel)-1], w); gone {
			at.setGone(rel[len(rel)-1])
		}
	}
	return out
}

// gone reports whether a binding is to a field that its source, a typed die,
// knows is absent, whatever its value, as it was decoded without it or cleared.
func (v *Viewing) gone(b Binding) bool {
	src := v.source(b, nil)
	n := len(src) - 1
	if b.agg != nil || b.tf != nil || n < 0 || src[n].kind != stepField || v.Src.typeAt(src[:n]) == nil {
		return false
	}
	w := v.Src.presence(src[:n], nil, nil)
	return !w.follows(&src[n])
}

// write writes a node's value, and the fields its type doesn't have, at a view
// path.
func (v *Viewing) write(p Path, n *Onode) error {
	if !v.Src.Mutable() {
		// the types don't allow it: a jig of an immutable die is immutable
		panic(ErrReadOnlyJig)
	}
	if b, rest, ok := v.within(p); ok {
		return v.writeBinding(b, rest, n)
	}
	// a write above the bindings is split across them
	bs := v.below(p)
	if len(bs) == 0 {
		// a fact of the jig and the source's type, not the data: check with
		// IsBound first, where a jig may not bind a location
		panic(Errorf("die: %s is not bound in this jig of %s", p, v.Src))
	}
	if n.Op == opNone {
		// fields a view's type doesn't have aren't bound to any of a source's
		return nil
	}
	for _, b := range bs {
		sub := &Onode{Op: n.Op, Val: n.Val, Wire: n.Wire}
		if n.Op == OpSet {
			for _, s := range b.view[len(p):] {
				var err error
				if sub.Val, err = descend(sub.Val, s); err != nil {
					return err
				}
				sub.Wire = sub.Wire.kid(s)
			}
		}
		if err := v.writeBinding(b, nil, sub); err != nil {
			return err
		}
	}
	return nil
}

func (v *Viewing) writeBinding(b Binding, rest Path, n *Onode) error {
	if b.agg != nil {
		return v.writeAggregate(b, rest, n)
	}
	if b.tf == nil {
		at := b.view.join(rest)
		return v.Src.write(v.source(b, rest), n, TypeAt(v.Vtype, at), v.fieldAt(at))
	}
	if n.Op == opNone {
		// a transform is of a value of its type
		return nil
	}
	// apply the write to the view value, transform it back, and record only
	// what changed in the source as intent
	sp := v.source(b, nil)
	before, err := v.sourceValue(b)
	if err != nil {
		return err
	}
	st := before.Type()
	view := DeepCopy(adapt(b.tf.To(before), TypeAt(v.Vtype, b.view)))
	if err := apply(view, with(nil, rest, SetOp(n.Op, n.Val))); err != nil {
		return err
	}
	after := adapt(b.tf.From(view, before), st)
	if got := adapt(b.tf.To(after), view.Type()); !reflect.DeepEqual(got.Interface(), view.Interface()) {
		return Errorf("die: the transform for %s cannot represent %+v in its source; it would read back as %+v", b.view, view.Interface(), got.Interface())
	}
	// the zero value a field was set to is what its source's is, too
	how := Became(n.Op == OpClear || n.Val.IsValid() && holdsStructs(n.Val.Type()))
	d, err := v.diffSource(sp, st, before, after, how)
	if err != nil {
		return err
	}
	// from the location that was diffed, as what leads to it may be of an
	// element that was renamed
	at := sp
	if n := len(sp); n > 0 && sp[n-1].kind != stepKey {
		at = sp[:n-1]
	}
	return v.replaySource(NodeAt(d, at), at)
}

// diffSource records the change to a source value as intent. A field is
// diffed as part of its struct, so that a change within a list map is
// recorded on its elements rather than as the whole list.
func (v *Viewing) diffSource(sp Path, st reflect.Type, before, after reflect.Value, how Became) (*Onode, error) {
	w := nest(sp, v.Src.presence(sp, st, nil))
	if len(sp) == 0 || sp[len(sp)-1].kind != stepField || v.Src.typeAt(sp) == nil {
		return DiffInto(nil, w, nil, sp, st, before, after, how)
	}
	pp := sp[:len(sp)-1]
	pt := v.Src.typeAt(pp)
	pbefore, err := v.Src.valueAt(pp, nil)
	if err != nil {
		return nil, err
	}
	pafter := DeepCopy(pbefore)
	target := pafter
	if target.Kind() == reflect.Pointer {
		if target.IsNil() {
			return DiffInto(nil, w, nil, sp, st, before, after, how)
		}
		target = target.Elem()
	}
	target.FieldByIndex(Describe(target.Type()).Field(sp[len(sp)-1].name).index).Set(after)
	return DiffInto(nil, w, nil, pp, pt, pbefore, pafter, how)
}

// replaySource writes each operation of an overlay to the source.
func (v *Viewing) replaySource(n *Onode, p Path) error {
	if n == nil {
		return nil
	}
	if n.Op != opNone || len(n.Extra) > 0 {
		if err := v.Src.write(p, n, nil, nil); err != nil {
			return err
		}
	}
	for _, id := range n.replayed(p) {
		if err := v.replaySource(n.Kids[id], p.child(n.Steps[id].exactly())); err != nil {
			return err
		}
	}
	return nil
}

// replay writes each operation of an overlay, such as the changes die.StampValue
// finds, through the view.
func (v *Viewing) replay(n *Onode, p Path) error {
	if n == nil {
		return nil
	}
	if n.Op != opNone || len(n.Extra) > 0 {
		if err := v.write(p, n); err != nil {
			return err
		}
	}
	if n.Present {
		if has, err := v.has(p); err != nil {
			return err
		} else if !has {
			if err := v.write(p, &Onode{Op: OpEmpty}); err != nil {
				return err
			}
		}
	}
	for _, id := range n.replayed(p) {
		if err := v.replay(n.Kids[id], p.child(n.Steps[id].exactly())); err != nil {
			return err
		}
	}
	return nil
}

// replayed returns the ids of the kids of the node at p in the order to replay
// them: an element's key last, as the rest is written by the one it has.
func (n *Onode) replayed(p Path) []string {
	if len(p) == 0 || p[len(p)-1].kind != stepKey {
		return n.Order
	}
	isKey := func(id string) bool { return p[len(p)-1].hasKey(n.Steps[id]) }
	return append(slices.DeleteFunc(slices.Clone(n.Order), isKey),
		slices.DeleteFunc(slices.Clone(n.Order), func(id string) bool { return !isKey(id) })...)
}

// adapt converts between a value and a pointer to it, as a view and its
// source may hold the same type either way.
func adapt(val reflect.Value, t reflect.Type) reflect.Value {
	switch {
	case !val.IsValid() || val.Type() == t:
		return val
	case val.Kind() == reflect.Pointer && val.Type().Elem() == t:
		if val.IsNil() {
			return reflect.Zero(t)
		}
		return val.Elem()
	case t.Kind() == reflect.Pointer && t.Elem() == val.Type():
		p := reflect.New(val.Type())
		p.Elem().Set(val)
		return p
	}
	return val
}

func (p Path) hasPrefix(q Path) bool {
	if len(q) > len(p) {
		return false
	}
	for i := range q {
		if p[i].id() != q[i].id() {
			return false
		}
	}
	return true
}

// IntentOf returns a holder's intent. A view records none of its own, as its
// writes go to its source: its intent is its source's, through its bindings.
func IntentOf(h *Holder) *Onode {
	if h.View != nil {
		return h.View.intent()
	}
	return h.Ov
}

// intent is the view's intent, derived from its source's through its
// bindings. Through a binding without a transform or an aggregate, the
// source's intent at the bound location is the view's at its own, operation
// for operation. A transform or an aggregate can't map operations, so where
// the source has any intent below such a binding, the view's intent sets the
// binding's whole value, as the view reads it. A binding nested in another
// replaces the outer binding's intent below it, as its reads do.
func (v *Viewing) intent() *Onode {
	src := v.Src.intent()
	if src == nil {
		return nil
	}
	binds := slices.Clone(v.Binds)
	slices.SortStableFunc(binds, func(a, b Binding) int { return len(a.view) - len(b.view) })
	var out *Onode
	for _, b := range binds {
		var n *Onode
		switch {
		case b.agg != nil:
			for _, m := range b.agg.Members {
				if NodeAt(src, v.At.join(m.Src.fixed())) != nil {
					n = v.setsBinding(b)
					break
				}
			}
		case b.tf != nil:
			if NodeAt(src, v.source(b, nil)) != nil {
				n = v.setsBinding(b)
			}
		default:
			n = NodeAt(src, v.source(b, nil))
		}
		out = graft(out, b.view, n)
	}
	return out
}

// setsBinding is intent that sets a binding's whole value as the view reads
// it, or that sets nothing if it can't be read.
func (v *Viewing) setsBinding(b Binding) *Onode {
	val, err := v.read(b, nil)
	if err != nil {
		return nil
	}
	return &Onode{Op: OpSet, Val: val, Wire: v.presence(b.view)}
}

// graft returns a copy of n with the node at p replaced by k, or removed if k
// is nil.
func graft(n *Onode, p Path, k *Onode) *Onode {
	if len(p) == 0 {
		return k
	}
	if k == nil && NodeAt(n, p) == nil {
		return n
	}
	last := p[len(p)-1]
	return with(n, p[:len(p)-1], func(c *Onode) *Onode {
		c.setKid(last, k)
		return c
	})
}

// CheckShapes returns an error if the path of a binding into an untyped
// source steps into a value of another kind, such as a field of a string,
// which the jig couldn't write through. A typed source's shape is its type's.
func (v *Viewing) CheckShapes() error {
	for _, b := range v.Binds {
		paths := []Path{v.source(b, nil)}
		if b.agg != nil {
			paths = nil
			for _, m := range b.agg.Members {
				paths = append(paths, v.At.join(m.Src.fixed()))
			}
		}
		for _, p := range paths {
			for i := 1; i < len(p); i++ {
				raw, err := rawAt(v.Src, p[:i])
				if err != nil {
					return err
				}
				if raw == nil {
					break
				}
				val := reflect.ValueOf(raw)
				if !stepsInto(val.Kind(), p[i].kind) {
					return Errorf("die: %s is %s, which the binding to %s can't step into", p[:i], aKind(val), p)
				}
			}
		}
	}
	return nil
}

// rawAt returns the unstructured value at a path within an untyped source,
// or nil for a typed one, whose shape its type gives.
func rawAt(s source, p Path) (any, error) {
	switch s := s.(type) {
	case DieSource:
		v, err := s.H.ValueAt(p)
		if err != nil || !v.IsValid() || (v.Kind() == reflect.Interface && v.IsNil()) {
			return nil, err
		}
		return v.Interface(), nil
	case UnstructuredSource:
		raw, _, err := s.get(p)
		return raw, err
	}
	return nil, nil
}
