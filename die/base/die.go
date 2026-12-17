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

// Package base has the bases dies embed, which give every die its methods,
// and blanks.
//
// A die is an immutable base value plus a persistent overlay of intent. Writes
// record intent (set, clear, empty) by wire path and copy only the overlay
// nodes along that path; the base is never copied. Reads apply the overlay
// along the path being read. Patches are encoded from the overlay, so they
// contain exactly what was stamped.
//
// Every die type comes in two: an immutable die, such as DeploymentDie, which
// only reads, and a mutable die, such as DeploymentDieMut, which also writes,
// in place. Blanks are immutable; [DieBase.DieStamp] passes a mutable copy to
// functions and returns an immutable die of the result. [DieBase.DieMutable]
// and [DieMutBase.DieImmutable] convert, always by copying, so an immutable
// die never sees a write.
//
// A child die returned by an accessor is attached to its root: it addresses
// into the root by path, reads never create anything, and the first write
// creates whatever the path needs. The children of an immutable die are
// immutable, and those of a mutable die mutable.
package base

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"unsafe"

	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/refs"
)

// dieOf is what immutable and mutable dies of a T share: reading.
type dieOf[T any] interface {
	Die
	LocatedAs[T]

	DieRelease() *T
}

// DieOf carries an immutable die's types for generic code: T is the die's
// value type, D its own pointer type, so its methods return the concrete
// die, and M the pointer type of its mutable counterpart. It has every method
// of an immutable die. Generic code constrains a die by it,
// D DieOf[T, D, M]; code that takes a die of any type takes a [Die].
type DieOf[T any, D DieOf[T, D, M], M DieMutOf[T, D, M]] interface {
	dieOf[T]
	ImmutableDie
	// DieFrom wraps state in a new die. It is called on a nil receiver.
	DieFrom(DieBase[*T, D, M]) D

	DieStamp(fn func(m M)) D
	DieStampE(fn func(m M) error) (D, error)
	DieStampAtomic(fns ...func(m M) error) (D, error)
	DieMutable() M
	DeepCopy() D
	Equal(o D) bool
}

// DieMutOf carries a mutable die's types for generic code, as [DieOf] does an
// immutable die's. It has every method of a mutable die.
type DieMutOf[T any, D DieOf[T, D, M], M DieMutOf[T, D, M]] interface {
	dieOf[T]
	MutableDie
	json.Unmarshaler
	// DieFrom wraps state in a new die. It is called on a nil receiver.
	DieFrom(DieMutBase[*T, D, M]) M

	DieFeed(r *T) error
	DieStamp(fn func(m M)) M
	DieStampE(fn func(m M) error) (M, error)
	DieStampAtomic(fns ...func(m M) error) (M, error)
	DieImmutable() D
	DeepCopy() M
	Equal(o M) bool
}

// Die is a die of any type, immutable or mutable: the methods every die has
// that don't name its types, for functions that take any die. Handles,
// collections and nodes have some of them, but aren't dies. [DieOf] and
// [DieMutOf] have the rest, for generic code; functions, such as [Has] and
// [Intent], the rest of what a die does, as each method of a die is compiled
// for every die type.
type Die interface {
	// MarshalJSON encodes the die's value as its presence says.
	json.Marshaler

	DiePath() Path
	DieRootType() reflect.Type
	DieRoot() Die
}

// ImmutableDie is an immutable die of any type, for functions that take only
// immutable dies, such as jigs.Jig.Of. Only the dies of [DieBase], and the
// typed and object bases that embed it, are ImmutableDies.
type ImmutableDie interface {
	Die
	// dieMutableAny is [DieBase.DieMutable], without the die's types: it
	// marks the immutable dies, and is [MutableOf].
	dieMutableAny() MutableDie
}

// MutableDie is a mutable die of any type, for functions that take only
// mutable dies, such as jigs.Jig.HoldMut. Only the dies of [DieMutBase], and the
// typed and object bases that embed it, are MutableDies.
type MutableDie interface {
	Die
	// dieImmutableAny is [DieMutBase.DieImmutable], or with share
	// [DieMutBase.DieReadOnly], without the die's types: it marks the mutable
	// dies, and is [ImmutableOf] and the engine's read-only hook.
	dieImmutableAny(share bool) ImmutableDie
}

// IsMutable reports whether a die is a mutable die.
func IsMutable(d any) bool {
	_, ok := d.(MutableDie)
	return ok
}

// state is the state of a die, immutable or mutable, with the methods both
// have that don't need the die's value type. [DieBase] and [DieMutBase] embed
// it, rather than one the other, so that each has only its own methods:
// [DieBase.DieMutable] only on an immutable die, and [DieMutBase.DieImmutable]
// only on a mutable one.
//
// It isn't generic, and has only the one method [Located] needs: every method
// of a base, its embedded state's included, is a method of every die, which
// Go compiles a wrapper of for each die type whether or not it is called. The
// bases' internals are functions instead, over the state and the die's value
// type, which the one method of each base, dieState, returns.
type state struct {
	h  *core.Holder
	at Path
}

// The bases are of P, the pointer type of the die's value, *T, rather than
// of T: Go compiles a generic type's methods once for each shape of its type
// arguments, and every pointer type has the same shape, while every struct
// has its own. Of P, D and M, all pointers, the methods of the bases, and of
// the typed and object bases, are compiled once for every die, rather than
// once for each. dieP and dieMutP are what the bases need of D and M, by P;
// [DieOf] and [DieMutOf], by T, have it all.
type (
	dieP[P any, D dieP[P, D, M], M dieMutP[P, D, M]] interface {
		ImmutableDie
		DieFrom(DieBase[P, D, M]) D
	}
	dieMutP[P any, D dieP[P, D, M], M dieMutP[P, D, M]] interface {
		MutableDie
		json.Unmarshaler
		DieFrom(DieMutBase[P, D, M]) M
		DieImmutable() D
		DieStampAtomic(fns ...func(m M) error) (M, error)
	}
)

// elem returns the type P points to: the die's value type.
func elem[P any]() reflect.Type { return reflect.TypeFor[P]().Elem() }

// DieBase holds the state of an immutable die and provides its methods,
// which read. Immutable dies embed it by value. P is the pointer type of the
// die's value: an immutable DeploymentDie embeds
// DieBase[*Deployment, *DeploymentDie, *DeploymentDieMut].
type DieBase[P any, D dieP[P, D, M], M dieMutP[P, D, M]] struct {
	state
}

// DieMutBase holds the state of a mutable die and provides its methods. Its
// writes change the die in place, and return nothing. Mutable dies
// embed it by value, of the pointer type of their value, as [DieBase] is.
//
// The zero value is a mutable, empty die, so a die allocated by a decoder can
// be unmarshaled into.
type DieMutBase[P any, D dieP[P, D, M], M dieMutP[P, D, M]] struct {
	state
}

func wrap[P any, D dieP[P, D, M], M dieMutP[P, D, M]](h *core.Holder, at Path) D {
	if len(at) == 0 {
		h.SetRoot(func(h *core.Holder) any { return wrap[P, D, M](h, nil) })
	}
	var d D
	return d.DieFrom(DieBase[P, D, M]{state{h: h, at: at}})
}

func wrapMut[P any, D dieP[P, D, M], M dieMutP[P, D, M]](h *core.Holder, at Path) M {
	if len(at) == 0 {
		h.SetRoot(func(h *core.Holder) any { return wrapMut[P, D, M](h, nil) })
	}
	var m M
	return m.DieFrom(DieMutBase[P, D, M]{state{h: h, at: at}})
}

// BlankOf returns an immutable die of a value, such as an object with only
// its type metadata, for a blank.
func BlankOf[T any, D DieOf[T, D, M], M DieMutOf[T, D, M]](v T) D {
	return wrap[*T, D, M](&core.Holder{Base: reflect.ValueOf(v)}, nil)
}

// Blank returns an immutable, empty die.
func Blank[T any, D DieOf[T, D, M], M DieMutOf[T, D, M]]() D {
	return wrap[*T, D, M](&core.Holder{Base: reflect.Zero(reflect.TypeFor[T]())}, nil)
}

// DieValue marks a die as a location of a T, for [LocatedAs]. It does nothing.
func (*DieBase[P, D, M]) DieValue(P) {}

// DieValue is [DieBase.DieValue], of a mutable die.
func (*DieMutBase[P, D, M]) DieValue(P) {}

// stateful is how the packages of handles, jigs and unstructured dies reach
// a die's state, through the functions installed below, and how this
// package's functions of any die do: its state, and the type of its value.
// It is the one unexported method of every die, as each other would be
// compiled for each die type.
type stateful interface {
	dieState() (*state, reflect.Type)
}

func (b *DieBase[P, D, M]) dieState() (*state, reflect.Type) { return &b.state, elem[P]() }

func (b *DieMutBase[P, D, M]) dieState() (*state, reflect.Type) { return &b.state, elem[P]() }

func (b *DieBase[P, D, M]) dieMutableAny() MutableDie { return b.DieMutable() }

func (b *DieMutBase[P, D, M]) dieImmutableAny(share bool) ImmutableDie {
	if share {
		return b.DieReadOnly()
	}
	return b.DieImmutable()
}

// ImmutableOf returns an immutable copy of a mutable die, as its DieImmutable
// does, for code that doesn't name the die's types, such as a client that
// decodes into a mutable die and returns the immutable die it was given.
func ImmutableOf(m MutableDie) ImmutableDie { return m.dieImmutableAny(false) }

// MutableOf returns a mutable copy of an immutable die, as its DieMutable
// does, for code that doesn't name the die's types.
func MutableOf(d ImmutableDie) MutableDie { return d.dieMutableAny() }

// UnmarshalImmutable returns a new immutable die of d's type, decoded from
// JSON as its mutable die decodes it, for code that doesn't name the die's
// types, such as a list of immutable dies. d is only its type: it may be a
// zero die.
func UnmarshalImmutable(d ImmutableDie, data []byte) (ImmutableDie, error) {
	blank := reflect.New(reflect.TypeOf(d).Elem()).Interface().(ImmutableDie)
	m := MutableOf(blank)
	if err := m.(json.Unmarshaler).UnmarshalJSON(data); err != nil {
		return nil, err
	}
	return ImmutableOf(m), nil
}

func init() {
	core.StateOf = func(d any) (*core.Holder, Path, bool) {
		x, ok := d.(stateful)
		if !ok {
			return nil, nil, false
		}
		s, t := x.dieState()
		return holdOf(s, t), s.at, true
	}
	core.SetState = func(d any, h *core.Holder, at Path) {
		if len(at) == 0 {
			// the die of the root, of whatever type it is
			t := reflect.TypeOf(d).Elem()
			h.SetRoot(func(h *core.Holder) any {
				root := reflect.New(t).Interface()
				s, _ := root.(stateful).dieState()
				s.h, s.at = h, nil
				return root
			})
		}
		s, _ := d.(stateful).dieState()
		s.h, s.at = h, at
	}
	core.ValueTypeOf = func(d any) reflect.Type {
		_, t := d.(stateful).dieState()
		return t
	}
	core.IsMutable = IsMutable
}

// holdOf returns a die's holder, of a die of a value of type t. A zero
// die's is made on first use, mutable, for a decoder; an immutable die never
// writes to it.
func holdOf(s *state, t reflect.Type) *core.Holder {
	if s.h == nil {
		s.h = refs.NewHolder(t)
	}
	return s.h
}

// hold returns the holder of a die of a value P points to: see [holdOf].
func hold[P any](s *state) *core.Holder { return holdOf(s, elem[P]()) }

// ref returns the state of a die of a value P points to, for the functions
// behind its methods.
func ref[P any](s *state) refs.Ref {
	t := elem[P]()
	return refs.Ref{H: holdOf(s, t), At: s.at, T: t}
}

// DiePath returns the location of this die within its root.
func (b *state) DiePath() Path { return b.at }

// DieRoot returns the root die this die is within, sharing its state. A root
// returns itself. Its type is the root's die type, such as *DeploymentDie
// for a die within an immutable Deployment, or *DeploymentDieMut within a
// mutable one, whose writes are writes to this die's tree. Assert it as a
// type, or as metav1.Object for an object's identity whatever its type:
// d.DieRoot().(metav1.Object).GetNamespace().
func (b *DieBase[P, D, M]) DieRoot() Die {
	if len(b.at) == 0 {
		return wrap[P, D, M](hold[P](&b.state), nil)
	}
	return RootOf(hold[P](&b.state))
}

// DieRoot returns the root die this die is within: see [DieBase.DieRoot].
func (b *DieMutBase[P, D, M]) DieRoot() Die {
	if len(b.at) == 0 {
		return wrapMut[P, D, M](hold[P](&b.state), nil)
	}
	return RootOf(hold[P](&b.state))
}

// RootOf returns the root die over a holder, or nil if none was made.
func RootOf(h *core.Holder) Die {
	root, _ := h.Root().(Die)
	return root
}

// DieRootType returns the type of the root value this die is within.
func (b *DieBase[P, D, M]) DieRootType() reflect.Type { return hold[P](&b.state).Base.Type() }

// DieRootType is [DieBase.DieRootType], of a mutable die.
func (b *DieMutBase[P, D, M]) DieRootType() reflect.Type { return hold[P](&b.state).Base.Type() }

// DieRelease returns a pointer to a copy of the current value.
func (b *DieBase[P, D, M]) DieRelease() P { return release[P](ref[P](&b.state)) }

// DieRelease is [DieBase.DieRelease], of a mutable die.
func (b *DieMutBase[P, D, M]) DieRelease() P { return release[P](ref[P](&b.state)) }

// release returns a pointer to a copy of a die's current value.
func release[P any](r refs.Ref) P {
	v := core.Must(r.Value())
	p := reflect.New(elem[P]())
	p.Elem().Set(v)
	return p.Interface().(P)
}

// DieStamp passes a mutable copy of the die to fn, and returns an immutable
// die of the copy, as fn left it.
//
//	d := DeploymentBlank.DieStamp(func(m *DeploymentDieMut) {
//		m.Metadata().Name().Set("web")
//		m.Spec().Replicas().Set(3)
//	})
//
// Writes don't fail, so neither does a stamp: one whose fn can, such as a
// client reading into the die, is a [DieBase.DieStampE].
//
// The copy of a root has its intent; the copy of a die within another, or
// presented by a jig, is a new root holding its current value, as
// [DieBase.DeepCopy] makes it.
func (b *DieBase[P, D, M]) DieStamp(fn func(m M)) D {
	h := core.Must(ref[P](&b.state).CopyOf(true))
	m := wrapMut[P, D, M](h, nil)
	fn(m)
	return wrap[P, D, M](core.Must(with(h, m)), nil)
}

// DieStampE is [DieBase.DieStamp] for a fn that can fail, such as a client
// reading into the die: it returns an immutable die of the copy, as fn left
// it, with fn's error.
//
//	current, err := DeploymentBlank.DieStampE(func(m *DeploymentDieMut) error {
//		return c.Get(ctx, key, m)
//	})
func (b *DieBase[P, D, M]) DieStampE(fn func(m M) error) (D, error) {
	h, err := ref[P](&b.state).CopyOf(true)
	if err != nil {
		var zero D
		return zero, err
	}
	m := wrapMut[P, D, M](h, nil)
	err = fn(m)
	out, kerr := with(h, m)
	if err == nil {
		err = kerr
	}
	return wrap[P, D, M](out, nil), err
}

// DieStampAtomic is [DieBase.DieStamp] of several fns, with each fn as one
// mutation, and the stamp as one transaction, as [DieMutBase.DieStampAtomic]
// stamps a mutable die: the observers of the copy are notified after each fn
// returns. If a fn returns an error, it returns this die, unchanged, with
// the error; if a fn, or an observer, panics, the panic is passed on.
func (b *DieBase[P, D, M]) DieStampAtomic(fns ...func(m M) error) (D, error) {
	out, err := b.DieMutable().DieStampAtomic(fns...)
	if err != nil {
		return wrap[P, D, M](hold[P](&b.state), b.at), err
	}
	return out.DieImmutable(), nil
}

// held returns the holder of a die passed to functions, restoring the schema
// of the holder it was given if its state was replaced, as a client zeroes
// the object it decodes into.
func held(d any, was *core.Holder) *core.Holder {
	m, _, _ := core.StateOf(d)
	if m != was && m.Schema == nil {
		m.Schema = was.Schema
	}
	return m
}

// DieMutable returns a mutable copy of the die: of a root, its value and
// intent; of a die within another, or presented by a jig, a new root holding
// its current value, as [DieBase.DeepCopy] makes it. Writes to the copy never
// reach the die.
func (b *DieBase[P, D, M]) DieMutable() M {
	return wrapMut[P, D, M](core.Must(ref[P](&b.state).CopyOf(true)), nil)
}

// DeepCopy returns an independent copy. The base and overlay are shared, as
// neither is ever mutated, so this is cheap. A child die, or a die presented
// by another, such as a jig or a list item, is copied as a new root holding
// its current value, without intent: the copy is unlinked from its source.
func (b *DieBase[P, D, M]) DeepCopy() D {
	return wrap[P, D, M](core.Must(ref[P](&b.state).CopyOf(false)), nil)
}

func describeIntent(n *core.Onode, p Path, lines *[]string) {
	if n == nil {
		return
	}
	switch n.Op {
	case core.OpSet:
		// an unstructured value set to nil has no value: null
		v := []byte("null")
		if n.Val.IsValid() {
			v, _ = json.Marshal(n.Val.Interface())
		}
		*lines = append(*lines, fmt.Sprintf("set %s = %s", p, v))
	case core.OpClear:
		*lines = append(*lines, fmt.Sprintf("clear %s", p))
	case core.OpEmpty:
		*lines = append(*lines, fmt.Sprintf("empty %s", p))
	}
	for _, id := range n.Order {
		describeIntent(n.Kids[id], core.ChildPath(p, n.Steps[id]), lines)
	}
}

// Equal reports whether two dies have the same [Content]: the same current
// value, as encoded, fields its type doesn't have included, and the same
// intent. Values that encode alike, such as times that differ only within a
// second, are equal.
func (b *DieBase[P, D, M]) Equal(o D) bool { return core.Must(equal(ref[P](&b.state), o)) }

// MarshalJSON encodes the current value as its presence says: values that
// were decoded as they were on the wire, fields its type doesn't have
// included, and written values as Go has them, nil and omitempty zero values
// omitted.
func (b *DieBase[P, D, M]) MarshalJSON() ([]byte, error) { return ref[P](&b.state).MarshalJSON() }

// MarshalJSON is [DieBase.MarshalJSON], of a mutable die.
func (b *DieMutBase[P, D, M]) MarshalJSON() ([]byte, error) { return ref[P](&b.state).MarshalJSON() }

// UnmarshalJSON fails with ErrImmutable: an immutable die can't be decoded
// into. Decode into its mutable die, such as within [DieBase.DieStamp].
func (b *DieBase[P, D, M]) UnmarshalJSON([]byte) error {
	return core.Errorf("die: decoding into an immutable %s die: %w", elem[P](), core.ErrImmutable)
}

// The methods of mutable dies: those that write, which change the die in
// place and return nothing, and those of DieBase that return a die,
// returning a mutable one.

// self returns the die whose base this is: the die itself, as every
// mutable die embeds its base first, so that the die's whole-die methods
// return it, as its field writes do; or, of a die laid out otherwise, a new
// die of the same state.
func self[P any, D dieP[P, D, M], M dieMutP[P, D, M]](b *DieMutBase[P, D, M]) M {
	if baseFirst[P, D, M]() {
		var m M
		*(*unsafe.Pointer)(unsafe.Pointer(&m)) = unsafe.Pointer(b)
		return m
	}
	return wrapMut[P, D, M](hold[P](&b.state), b.at)
}

// baseFirsts caches, by mutable die type, whether the die embeds its base
// at its start, through bases embedding bases, as generated dies and those
// of this module do, so that a pointer to its base is a pointer to it.
var baseFirsts sync.Map

func baseFirst[P any, D dieP[P, D, M], M dieMutP[P, D, M]]() bool {
	t := reflect.TypeFor[M]()
	if v, ok := baseFirsts.Load(t); ok {
		return v.(bool)
	}
	want := reflect.TypeFor[DieMutBase[P, D, M]]()
	ok := false
	if t.Kind() == reflect.Pointer {
		for s := t.Elem(); s.Kind() == reflect.Struct && s.NumField() > 0; {
			f := s.Field(0)
			if !f.Anonymous || f.Offset != 0 {
				break
			}
			if f.Type == want {
				ok = true
				break
			}
			s = f.Type
		}
	}
	baseFirsts.Store(t, ok)
	return ok
}

// DieFeed replaces the value, with a copy of what r points to, or the zero
// value for nil. On a root die the value becomes the new base and the intent
// is discarded. On a child die the value is set as intent.
func (b *DieMutBase[P, D, M]) DieFeed(r P) error {
	v := reflect.ValueOf(r)
	if v.IsNil() {
		return ref[P](&b.state).Feed(reflect.Zero(elem[P]()))
	}
	return ref[P](&b.state).Feed(v.Elem())
}

// DieStamp passes the die itself to fn, so its writes change it, and returns
// it, as fn left it.
func (b *DieMutBase[P, D, M]) DieStamp(fn func(m M)) M {
	r := ref[P](&b.state)
	m := self(b)
	fn(m)
	core.Check(withIn(r, m))
	return m
}

// DieStampE is [DieMutBase.DieStamp] for a fn that can fail, such as a client
// reading into the die: it returns the die, as fn left it, with fn's error.
func (b *DieMutBase[P, D, M]) DieStampE(fn func(m M) error) (M, error) {
	r := ref[P](&b.state)
	m := self(b)
	err := fn(m)
	if kerr := withIn(r, m); err == nil {
		err = kerr
	}
	return m, err
}

// DieStampAtomic is [DieMutBase.DieStamp] of several fns, with each fn as one
// mutation, and the stamp as one transaction. The die's observers are
// notified after each fn returns, of what it wrote, rather than as it
// writes, so they see a fn's changes together; within a fn, what observers
// would write isn't there yet. What the observers write notifies as it is
// written; an observer that would rather hold its own writes stamps
// atomically too.
//
// If a fn returns an error, or a fn or an observer panics, the die is
// rolled back to what it was before the stamp, whatever the fns and
// observers wrote and the observers themselves included, and the error
// returned, or the panic passed on; what they did outside the die isn't
// undone. A fn whose work can fail, such as a client reading into the die,
// returns its error to roll the stamp back. An atomic stamp within a fn of
// another is held until that fn returns, and if it fails rolls back only its
// own changes. A jig, whose writes go to its source, can't be rolled back:
// stamp its source atomically instead.
func (b *DieMutBase[P, D, M]) DieStampAtomic(fns ...func(m M) error) (_ M, err error) {
	r := ref[P](&b.state)
	if r.H.View != nil {
		panic(core.Errorf("die: DieStampAtomic is not supported on a jig; use it on the jig's source"))
	}
	snap := r.H.Hold()
	m := self(b)
	released := false
	defer func() {
		if released {
			return
		}
		// a fn, or an observer, panicked, or exited the goroutine, as a
		// test's t.FailNow does: roll back, and pass the panic on
		p := recover()
		_ = r.H.Release(snap, core.Errorf("die: DieStampAtomic didn't return"))
		core.SetState(m, r.H, r.At)
		if p != nil {
			panic(p)
		}
	}()
	for _, fn := range fns {
		if err = fn(m); err != nil {
			break
		}
		core.Check(withIn(r, m))
		core.Check(r.H.Flush())
	}
	core.SetState(m, r.H, r.At)
	// releasing flushes what's left; observers that fail it have rolled the
	// stamp back
	ferr := r.H.Release(snap, err)
	released = true
	if err == nil {
		core.Check(ferr)
	}
	return m, err
}

// DieImmutable returns an immutable copy of the die: of a root, its value and
// intent; of a die within another, or presented by a jig, a new root holding
// its current value, as [DieMutBase.DeepCopy] makes it. Later writes to the
// die never reach the copy.
func (b *DieMutBase[P, D, M]) DieImmutable() D {
	return wrap[P, D, M](core.Must(ref[P](&b.state).CopyOf(false)), nil)
}

// DieReadOnly returns an immutable die of the same location, sharing this
// die's state rather than copying it, as [DieMutBase.DieImmutable] does: it
// reads what is written through this die, later writes too, and is within the
// same root, so [DieBase.DieRoot] is this die's root. It lets a method written
// for the immutable die serve the mutable die too:
//
//	func (d *ConditionDieMut) IsTrue() bool { return d.DieReadOnly().IsTrue() }
func (b *DieMutBase[P, D, M]) DieReadOnly() D {
	return wrap[P, D, M](hold[P](&b.state), b.at)
}

// DeepCopy returns an independent, mutable copy: see [DieBase.DeepCopy].
func (b *DieMutBase[P, D, M]) DeepCopy() M {
	return wrapMut[P, D, M](core.Must(ref[P](&b.state).CopyOf(true)), nil)
}

// Equal reports whether two dies have the same [Content], as
// [DieBase.Equal] does.
func (b *DieMutBase[P, D, M]) Equal(o M) bool { return core.Must(equal(ref[P](&b.state), o)) }

// UnmarshalJSON replaces the value, discarding the intent, so the die is
// what was decoded, as a die read from a server is what the server has.
// Feed the die, or stamp it, after decoding to write intent over it.
func (b *DieMutBase[P, D, M]) UnmarshalJSON(data []byte) error {
	return ref[P](&b.state).Unmarshal(data)
}

// Error is a die's error. Functions that take content from elsewhere, such
// as feeds and decodes, return one for content a die can't hold, such as a
// list map with two elements of the same key, as do functions that encode,
// or take an expression; their Must forms panic with it instead.
// A die's reads can't fail: content is checked where it enters. Its writes
// can't fail either: a write the die can't hold, such as an element past the
// end of a list, or a key another element has, is a mistake in the code, and
// panics with one, as do a root's operation on a die within another, a
// scope's location within another type, a write a jig doesn't bind, and a
// write the types don't allow. Use
// [errors.As] to tell a die's error from another, and [errors.Is] with
// [ErrImmutable], [ErrImmutableChild] or [ErrReadOnlyJig] for those.
//
// Methods that implement Kubernetes' and Go's interfaces, such as
// metav1.Object's setters, can't return an error: they panic with one, such
// as on an immutable die.
type Error = core.Error

var (
	// ErrImmutable is the error of a write to an immutable die through an
	// interface it implements, such as metav1.Object's setters: write
	// within [DieBase.DieStamp], or to a [DieBase.DieMutable] copy.
	ErrImmutable error = core.ErrImmutable
	// ErrImmutableChild is the error of a write through a child of an
	// immutable die, which would have nowhere to go: write within DieStamp.
	ErrImmutableChild error = core.ErrImmutableChild
	// ErrReadOnlyJig is the error of a write through a jig of an immutable
	// die.
	ErrReadOnlyJig error = core.ErrReadOnlyJig
)
