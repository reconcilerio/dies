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

// Package base has the bases dies are types of, the functions behind their
// methods, and blanks.
//
// A die is an immutable base value plus a persistent overlay of intent. Writes
// record intent (set, clear, empty) by wire path and copy only the overlay
// nodes along that path; the base is never copied. Reads apply the overlay
// along the path being read. Patches are encoded from the overlay, so they
// contain exactly what was stamped.
//
// Every die type comes in two: an immutable die, such as DeploymentDie, which
// only reads, and a mutable die, such as DeploymentDieMut, which also writes,
// in place. Blanks are immutable; [DieOf.DieStamp] passes a mutable copy to
// functions and returns an immutable die of the result. [DieOf.DieMutable]
// and [Immutable] convert, always by copying, so an immutable die never sees
// a write.
//
// A child die returned by an accessor is attached to its root: it addresses
// into the root by path, reads never create anything, and the first write
// creates whatever the path needs. The children of an immutable die are
// immutable, and those of a mutable die mutable.
package base

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"
	"reconciler.io/dies/v2/die/internal/refs"
)

// dieOf is what immutable and mutable dies of a T share: reading.
type dieOf[T any] interface {
	Die
	LocatedAs[T]
}

// DieOf carries an immutable die's types for generic code: T is the die's
// value type, D its own pointer type, so its methods return the concrete
// die, and M the pointer type of its mutable counterpart. It has every method
// of an immutable die. Generic code constrains a die by it,
// D DieOf[T, D, M]; code that takes a die of any type takes a [Die].
type DieOf[T any, D DieOf[T, D, M], M DieMutOf[T, D, M]] interface {
	dieOf[T]
	ImmutableDie

	// DieStamp passes a mutable copy of the die to fn, and returns an
	// immutable die of the copy, as fn left it.
	//
	//	d := DeploymentDieBlank.DieStamp(func(m *DeploymentDieMut) {
	//		m.Metadata().Name().Set("web")
	//		m.Spec().Replicas().Set(3)
	//	})
	//
	// Writes don't fail, so neither does a stamp: one whose fn can, such as a
	// client reading into the die, is a [StampE],
	// which each die also has as a method, DieStampE, and [StampAtomic] as
	// DieStampAtomic. An interface can't have them, as they are generic.
	//
	// The copy of a root has its intent; the copy of a die within another, or
	// presented by a jig, is a new root holding its current value, as
	// [DeepCopy] makes it.
	DieStamp(fn func(m M)) D
	// DieMutable returns a mutable copy of the die: of a root, its value and
	// intent; of a die within another, or presented by a jig, a new root
	// holding its current value, as [DeepCopy] makes it. Writes to the copy
	// never reach the die.
	DieMutable() M
	// Equal reports whether two dies have the same [Content]: the same current
	// value, as encoded, fields its type doesn't have included, and the same
	// intent. Values that encode alike, such as times that differ only within
	// a second, are equal.
	Equal(o D) bool
}

// DieMutOf carries a mutable die's types for generic code, as [DieOf] does an
// immutable die's. It has every method of a mutable die.
type DieMutOf[T any, D DieOf[T, D, M], M DieMutOf[T, D, M]] interface {
	dieOf[T]
	MutableDie
	// UnmarshalJSON replaces the value, discarding the intent, so the die is
	// what was decoded, as a die read from a server is what the server has.
	// Feed the die, or stamp it, after decoding to write intent over it.
	json.Unmarshaler

	// DieStamp passes the die itself to fn, so its writes change it, and
	// returns it, as fn left it.
	DieStamp(fn func(m M)) M
	// DieImmutable returns an immutable copy of the die: of a root, its value
	// and intent; of a die within another, or presented by a jig, a new root
	// holding its current value, as [DeepCopy] makes it. Later writes to the die
	// never reach the copy.
	//
	//	m := web.DieMutable()
	//	m.Spec().Replicas().Set(5)
	//	frozen := m.DieImmutable() // 5 replicas, whatever m does next
	DieImmutable() D
	// DieReadOnly returns an immutable die of the same location, sharing this
	// die's state rather than copying it, as DieImmutable does: it reads what is
	// written through this die, later writes too, and is within the same root,
	// so its [Root] is this die's root. It lets a method written for the
	// immutable die serve the mutable die too:
	//
	//	func (d *ConditionDieMut) IsTrue() bool { return d.DieReadOnly().IsTrue() }
	DieReadOnly() D
	// Equal reports whether two dies have the same [Content], as an immutable
	// die's does.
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
}

// ImmutableDie is an immutable die of any type, for functions that take only
// immutable dies, such as jigs.Jig.Of. Only types of [DieBase]
// are ImmutableDies.
type ImmutableDie interface {
	Die
	// dieMutableState marks the immutable dies. It returns the die's state: see
	// [stateOf].
	dieMutableState() *state
	// DieTypes returns nil pointers of the types of the die's value and of its
	// mutable die, for functions of any die.
	DieTypes() (value, other any)
}

// MutableDie is a mutable die of any type, for functions that take only
// mutable dies, such as jigs.Jig.HoldMut. Only types of [DieMutBase]
// are MutableDies.
type MutableDie interface {
	Die
	// dieImmutableState marks the mutable dies. It returns the die's state: see
	// [stateOf].
	dieImmutableState() *state
	// DieTypes returns nil pointers of the types of the die's value and of its
	// immutable die, for functions of any die.
	DieTypes() (value, other any)
}

// IsMutable reports whether a die is a mutable die.
func IsMutable(d any) bool {
	_, ok := d.(MutableDie)
	return ok
}

// state is the state of a die, immutable or mutable, with the methods both
// have that don't need the die's value type. What each of [DieBase]
// and [DieMutBase] embeds has it, so that each has only its own methods:
// [DieOf.DieMutable] only on an immutable die, and [DieMutOf.DieReadOnly]
// only on a mutable one.
//
// It has only the one method [Located] needs: every method of a base, its
// embedded state's included, is a method of every die, which Go compiles a
// wrapper of for each die type whether or not it is called. The bases'
// internals are functions instead, over the state, which the one unexported
// method of each base returns, and the die's types: see [stateOf] and
// [typesOf].
type state struct {
	h  *core.Holder
	at Path
}

// DieBase holds the state of an immutable die, which is declared as a type of
// it, and marks it immutable. It isn't generic, as Go compiles the methods of a
// generic base for each die type, again in every package that can reach
// the die. The methods that name the die's types, as [DieOf] has them, are
// declared by the die, over functions that take any die: see methods.go.
//
// Dies are declared as types of it, type DeploymentDie base.DieBase, rather
// than structs that embed it: they have the methods of what it embeds, and as
// that isn't exported, editors don't suggest a base among a die's methods.
type DieBase struct {
	immutableState
}

type immutableState struct {
	state
}

// DieMutBase holds the state of a mutable die, which is declared as a type of
// it, and marks it mutable, as [DieBase] does an immutable one.
//
// The zero value is a mutable, empty die, so a die allocated by a decoder can
// be unmarshaled into.
type DieMutBase struct {
	mutableState
}

type mutableState struct {
	state
}

// The bases mark dies as [ImmutableDie] and [MutableDie] do; the dies declare
// the rest of those interfaces.
var (
	_ interface {
		dieMutableState() *state
	} = (*DieBase)(nil)
	_ interface {
		dieImmutableState() *state
	} = (*DieMutBase)(nil)
)

// Blank returns an immutable, empty die.
func Blank[T any, D DieOf[T, D, M], M DieMutOf[T, D, M]]() D {
	return dies.Wrap[D](&core.Holder{Base: reflect.Zero(reflect.TypeFor[T]())}, nil)
}

// stateOf is how the packages of handles, jigs and unstructured dies reach
// a die's state, through the functions installed below, and how this
// package's functions of any die do.
func stateOf(d any) (*state, bool) {
	switch d := d.(type) {
	case MutableDie:
		return d.dieImmutableState(), true
	case ImmutableDie:
		return d.dieMutableState(), true
	}
	return nil, false
}

// dieTypes are the types a die's DieTypes returns nil pointers of: of its
// value, and of its mutable die, or a mutable die's immutable one.
type dieTypes struct{ value, other reflect.Type }

// typesOf returns the types of a die, immutable or mutable.
func typesOf(d any) dieTypes {
	value, other := d.(interface{ DieTypes() (value, other any) }).DieTypes()
	return dieTypes{value: reflect.TypeOf(value).Elem(), other: reflect.TypeOf(other).Elem()}
}

func (b *immutableState) dieMutableState() *state { return &b.state }

func (b *mutableState) dieImmutableState() *state { return &b.state }

// ImmutableOf returns an immutable copy of a mutable die, as [Immutable]
// does, for code that doesn't name the die's types, such as a client that
// decodes into a mutable die and returns the immutable die it was given.
func ImmutableOf(m MutableDie) ImmutableDie {
	t := typesOf(m).other
	return dies.New(t, core.Must(mustRef(m).CopyOf(false)), nil).(ImmutableDie)
}

// MutableOf returns a mutable copy of an immutable die, as its DieMutable
// does, for code that doesn't name the die's types.
func MutableOf(d ImmutableDie) MutableDie {
	t := typesOf(d).other
	return dies.New(t, core.Must(mustRef(d).CopyOf(true)), nil).(MutableDie)
}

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
		s, ok := stateOf(d)
		if !ok {
			return nil, nil, false
		}
		return holdOf(s, d), s.at, true
	}
	core.SetState = func(d any, h *core.Holder, at Path) {
		if len(at) == 0 {
			// the die of the root, of whatever type it is
			t := reflect.TypeOf(d).Elem()
			h.SetRoot(func(h *core.Holder) any {
				root := reflect.New(t).Interface()
				s, _ := stateOf(root)
				s.h, s.at = h, nil
				return root
			})
		}
		s, _ := stateOf(d)
		s.h, s.at = h, at
	}
	core.ValueTypeOf = func(d any) reflect.Type {
		if _, ok := stateOf(d); !ok {
			return nil
		}
		return typesOf(d).value
	}
	core.IsMutable = IsMutable
}

// holdOf returns the holder of a die, whose state is s. A zero die's is made
// on first use, mutable, for a decoder; an immutable die never writes to it.
func holdOf(s *state, d any) *core.Holder {
	if s.h == nil {
		s.h = refs.NewHolder(typesOf(d).value)
	}
	return s.h
}

// DiePath returns the location of this die within its root.
func (s *state) DiePath() Path { return s.at }

// RootOf returns the root die over a holder, or nil if none was made.
func RootOf(h *core.Holder) Die {
	root, _ := h.Root().(Die)
	return root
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
	if n.Present && len(n.Order) == 0 {
		*lines = append(*lines, fmt.Sprintf("present %s", p))
	}
	for _, k := range slices.Sorted(maps.Keys(n.Extra)) {
		v, _ := json.Marshal(n.Extra[k])
		*lines = append(*lines, fmt.Sprintf("set %s = %s", core.ChildPath(p, core.FieldStep(k)), v))
	}
	for _, id := range n.Order {
		describeIntent(n.Kids[id], core.ChildPath(p, n.Steps[id]), lines)
	}
}

// Error is a die's error. Functions that take content from elsewhere, such
// as feeds and decodes, return one for content that isn't the die's type's,
// such as a string for a number, as do functions that encode, or take an
// expression; their Must forms panic with it instead.
// A die's reads can't fail: it holds what it's given, and a list map that
// has elements with the same key reads the last of them. Its writes can't
// fail either: a write the die can't hold, such as an element past the end of
// a list, or a key another element has, is a mistake in the code, and panics
// with one, as do a root's operation on a die within another, a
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
	// within [DieOf.DieStamp], or to a [DieOf.DieMutable] copy.
	ErrImmutable error = core.ErrImmutable
	// ErrImmutableChild is the error of a write through a child of an
	// immutable die, which would have nowhere to go: write within DieStamp.
	ErrImmutableChild error = core.ErrImmutableChild
	// ErrReadOnlyJig is the error of a write through a jig of an immutable
	// die.
	ErrReadOnlyJig error = core.ErrReadOnlyJig
)
