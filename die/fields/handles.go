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

package fields

import (
	"reflect"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"
)

// Every field accessor returns a handle that is acted on: a child die for a
// struct, a collection die for a list map or map, and a Value or Optional for
// a leaf. Handles have no fields of their own, so their methods need no Die
// prefix.
//
// An immutable die's handles read. A mutable die's handles, ValueMut,
// OptionalMut, ListMapMut and MapMut, also write, in place, returning nothing:
// a write the die can't hold panics.
//
// The handles of leaves are types declared for each type of leaf, as those of
// lists are, and for the same reason: see [ListBase]. Package die declares
// those of common types, such as die.StringValue, and generated dies declare
// others, such as PullPolicyDieValue, over [ValueBase] and the functions here.
// [Value], [ValueMut], [Optional] and [OptionalMut] are interfaces of them, for
// generic code.

// leaf is the state shared by leaf handles: the die's location, and the
// leaf's within it, usually a field of the die.
type leaf struct {
	h   *core.Holder
	at  base.Path
	rel base.Path
}

func (l leaf) path() base.Path { return core.JoinPath(l.at, l.rel) }

// write writes through a leaf.
func write(l leaf, o core.Op, v reflect.Value, union bool) error {
	_, err := l.h.Write(l.at, l.rel, core.SetOp(o, v), union)
	return err
}

func init() {
	core.HandleStateOf = func(l any) (*core.Holder, base.Path, bool) {
		s, ok := l.(stated)
		if !ok {
			return nil, nil, false
		}
		h, p := stateOf(s)
		return h, p, true
	}
	core.MoveHandle = moveHandle
}

// moveHandle returns a copy of a handle, of its type, at a location of another
// holder.
func moveHandle(l any, h *core.Holder, at base.Path) (any, bool) {
	if _, ok := l.(stated); !ok || reflect.TypeOf(l).Kind() != reflect.Pointer {
		return nil, false
	}
	to := reflect.New(reflect.TypeOf(l).Elem())
	to.Elem().Set(reflect.ValueOf(l).Elem())
	switch s := to.Interface().(stated).handleState().(type) {
	case *valueState:
		n := len(at) - len(s.l.rel)
		s.l = leaf{h: h, at: at[:n:n], rel: at[n:]}
	case *listState:
		s.h, s.at = h, at
	case *mapState:
		s.h, s.at = h, at
	default:
		return nil, false
	}
	return to.Interface(), true
}

// stated is a handle, with its state, of the location it is of: a *valueState,
// *listState or *mapState.
type stated interface {
	handleState() any
}

// stateOf returns the holder of a handle, and its location within it.
func stateOf(l stated) (*core.Holder, base.Path) {
	switch s := l.handleState().(type) {
	case *valueState:
		return s.l.h, s.l.path()
	case *listState:
		return s.h, s.at
	case *mapState:
		return s.h, s.at
	}
	panic(core.Errorf("die: %T is not a declared handle", l))
}

// Value is a handle to a leaf field of type V, of an immutable die, which
// reads it, for generic code.
type Value[V any] interface {
	base.LocatedAs[V]
	// Get returns a copy of the current value.
	Get() V
	// Has reports whether the field is present.
	Has() bool
	// Lookup returns what Get and Has do together: the current value, and
	// whether the field is present, as a map lookup's comma-ok does.
	//
	//	if replicas, ok := d.Spec().Replicas().Lookup(); ok { … }
	Lookup() (V, bool)
}

// ValueMut is a handle to a leaf field of type V of a mutable die, which
// writes it, for generic code.
type ValueMut[V any] interface {
	Value[V]
	// Set records the value as intent, even when it is the zero value.
	Set(x V)
	// Clear records that the field is absent: null in patches.
	Clear()
	// Empty records that a list or map field is present and empty.
	Empty()
	// Replace records src's value, of a die or handle of any root, as Set
	// does, or that the field is absent, as Clear does, when src is absent. It
	// writes nothing when the values are the same. The value is a copy, so
	// later writes to src aren't seen here.
	//
	//	current.Spec().Replicas().Replace(desired.Spec().Replicas())
	Replace(src base.LocatedAs[V])
}

// Optional is a handle to a pointer leaf field of type *V of an immutable
// die, which reads V, with presence reported separately, for generic code.
type Optional[V any] interface {
	base.LocatedAs[*V]
	// Get returns the current value, or the zero value when absent.
	Get() V
	// Ptr returns a copy of the current value, or nil when absent.
	Ptr() *V
	// Has reports whether the field is present.
	Has() bool
	// Lookup returns what Get and Has do together: the current value, or the
	// zero value when absent, and whether the field is present, as a map
	// lookup's comma-ok does.
	Lookup() (V, bool)
}

// OptionalMut is a handle to a pointer leaf field of type *V of a mutable
// die, which writes V, for generic code.
type OptionalMut[V any] interface {
	Optional[V]
	// Set records the value as intent.
	Set(x V)
	// Clear records that the field is absent: null in patches.
	Clear()
	// Replace records src's value, of a die or handle of any root, as Set
	// does, or that the field is absent, as Clear does, when src is absent. It
	// writes nothing when the values are the same. The value is a copy, so
	// later writes to src aren't seen here.
	Replace(src base.LocatedAs[*V])
}

// ValueBase is the base of a [Value] or [Optional]. A handle is declared as a
// type of its base, as a die is: see [base.DieBase].
type ValueBase struct{ valueState }

// ValueMutBase is the base of a [ValueMut].
type ValueMutBase struct{ valueWrites }

// OptionalMutBase is the base of an [OptionalMut].
type OptionalMutBase struct{ optionalWrites }

// The bases of immutable handles, and an optional's, by the names that those
// of mutable ones embed them by, which editors don't suggest.
type (
	valueBase       = ValueBase
	optionalMutBase = OptionalMutBase
	listBase        = ListBase
	listMapBase     = ListMapBase
	mapBase         = MapBase
)

// valueState is the state of a leaf's handle, with the methods all have.
type valueState struct{ l leaf }

// optionalWrites are the writes of a mutable leaf that don't need its type.
type optionalWrites struct{ valueBase }

// valueWrites are those that an optional leaf doesn't have too.
type valueWrites struct{ optionalMutBase }

// ValueOfMut returns the base a mutable value reads with.
func ValueOfMut(v *ValueMutBase) *ValueBase { return &v.valueBase }

// OptionalOfMut returns the base a mutable value writes as an optional with.
func OptionalOfMut(v *ValueMutBase) *OptionalMutBase { return &v.optionalMutBase }

// ValueOfOptional returns the base a mutable optional reads with.
func ValueOfOptional(v *OptionalMutBase) *ValueBase { return &v.valueBase }

// LocateField makes v, of a new handle, the location of a leaf field of a die.
func LocateField(v *ValueBase, d any, t *Table, i int) {
	f := t.at(i)
	h, at := dies.MustStateOf(d)
	v.l = leaf{h: h, at: at, rel: base.Path{f.step}}
}

// LocateFieldMut is [LocateField] for a mutable die. It isn't inlined, so that
// the accessors that call it are small enough to be, and the handle, if it
// doesn't leave the caller, isn't allocated.
//
//go:noinline
func LocateFieldMut(v *ValueMutBase, d any, t *Table, i int) { LocateField(&v.valueBase, d, t, i) }

// LocateOptionalMut is [LocateField] for a pointer field of a mutable die. It
// isn't inlined: see [LocateFieldMut].
//
//go:noinline
func LocateOptionalMut(v *OptionalMutBase, d any, t *Table, i int) {
	LocateField(&v.valueBase, d, t, i)
}

// Has reports whether the field is present.
func (v *valueState) Has() bool { return core.Must(v.l.h.Has(v.l.path())) }

// DiePath returns the location of the field within its root.
func (v *valueState) DiePath() base.Path { return v.l.path() }

func (v *valueState) handleState() any { return v }

// DieRoot returns the root die this is within: see [base.Root].
func (v *valueState) DieRoot() base.Die { return base.RootOf(v.l.h) }

// DieRootType returns the type of the root value this is within.
func (v *valueState) DieRootType() reflect.Type { return v.l.h.Base.Type() }

// Clear records that the field is absent: null in patches.
func (v *optionalWrites) Clear() { core.Check(write(v.l, core.OpClear, reflect.Value{}, false)) }

// Empty records that a list or map field is present and empty.
func (v *valueWrites) Empty() { core.Check(write(v.l, core.OpEmpty, reflect.Value{}, true)) }

// ReadValue returns a copy of a leaf's value, of its field's type.
func ReadValue(v *ValueBase) any { return core.Must(v.l.h.ValueAt(v.l.path())).Interface() }

// SetValue sets a leaf to a copy of what x points to.
func SetValue(v *ValueMutBase, x any) {
	core.Check(write(v.l, core.OpSet, core.DeepCopy(reflect.ValueOf(x).Elem()), true))
}

// SetOptional sets a pointer leaf to x, a pointer to a value nothing else
// holds.
func SetOptional(v *OptionalMutBase, x any) {
	core.Check(write(v.l, core.OpSet, reflect.ValueOf(x), true))
}

// ReplaceValue replaces a leaf's value with a copy of src's.
func ReplaceValue(v *OptionalMutBase, src base.Located) {
	core.Check(core.ReplaceAt(v.l.h, v.l.at, v.l.rel, src))
}

// LocateAt makes v, of a new handle, the location of a value of a type at a
// path within d's root, such as one a JSONPath expression found. It returns an
// error if the value at the path isn't of the type.
func LocateAt(v *ValueBase, d base.Die, p base.Path, want reflect.Type) (err error) {
	v.l, err = leafAt(d, p, want)
	return err
}

// LocateAtMut is [LocateAt] for a mutable die.
func LocateAtMut(v *ValueMutBase, d base.MutableDie, p base.Path, want reflect.Type) error {
	return LocateAt(&v.valueBase, d, p, want)
}

func leafAt(d base.Die, p base.Path, want reflect.Type) (leaf, error) {
	h, at := dies.MustStateOf(d)
	if t := core.TypeAt(h.Base.Type(), p); t != want {
		return leaf{}, core.Errorf("die: the value at %s is a %s, not a %s", p, t, want)
	}
	if len(p) >= len(at) && p[:len(at)].String() == at.String() {
		return leaf{h: h, at: at, rel: append(base.Path{}, p[len(at):]...)}, nil
	}
	// outside d: written from the root
	return leaf{h: h, rel: append(base.Path{}, p...)}, nil
}
