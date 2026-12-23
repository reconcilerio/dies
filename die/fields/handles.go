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
// lists are, and for the same reason: see [ListBase]. This package declares
// those of common types, such as [StringValue], and generated dies declare
// others, such as PullPolicyValue, over [ValueBase] and the functions here.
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
		h, p := s.handleState()
		return h, p, true
	}
	core.MoveHandle = moveHandle
}

// moveHandle returns a copy of a handle, of its type, at a location of another
// holder. A handle's type is a struct whose first field is its base, or a
// struct of which that is so, which is found by reflection, rather than with a
// method, which every handle type would have.
func moveHandle(l any, h *core.Holder, at base.Path) (any, bool) {
	if _, ok := l.(stated); !ok || reflect.TypeOf(l).Kind() != reflect.Pointer {
		return nil, false
	}
	to := reflect.New(reflect.TypeOf(l).Elem())
	to.Elem().Set(reflect.ValueOf(l).Elem())
	for v := to.Elem(); v.Kind() == reflect.Struct && v.NumField() > 0 && v.CanInterface(); v = v.Field(0) {
		switch b := v.Addr().Interface().(type) {
		case *ValueBase:
			n := len(at) - len(b.l.rel)
			b.l = leaf{h: h, at: at[:n:n], rel: at[n:]}
			return to.Interface(), true
		case *ListBase:
			b.h, b.at = h, at
			return to.Interface(), true
		case *ListMapBase:
			b.h, b.at = h, at
			return to.Interface(), true
		case *MapBase:
			b.h, b.at = h, at
			return to.Interface(), true
		}
	}
	return nil, false
}

// stated is a handle, with the state of the location it is of.
type stated interface {
	handleState() (*core.Holder, base.Path)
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

// ValueBase is the base of a [Value] or [Optional].
type ValueBase struct{ l leaf }

// ValueMutBase is the base of a [ValueMut].
type ValueMutBase struct{ OptionalMutBase }

// OptionalMutBase is the base of an [OptionalMut].
type OptionalMutBase struct{ ValueBase }

// LocateField makes v, of a new handle, the location of a leaf field of a die.
func LocateField(v *ValueBase, d any, t *Table, i int) {
	f := t.at(i)
	h, at := dies.MustStateOf(d)
	v.l = leaf{h: h, at: at, rel: base.Path{f.step}}
}

// Has reports whether the field is present.
func (v *ValueBase) Has() bool { return core.Must(v.l.h.Has(v.l.path())) }

// DiePath returns the location of the field within its root.
func (v *ValueBase) DiePath() base.Path { return v.l.path() }

func (v *ValueBase) handleState() (*core.Holder, base.Path) { return v.l.h, v.l.path() }

// DieRoot returns the root die this is within: see [base.Root].
func (v *ValueBase) DieRoot() base.Die { return base.RootOf(v.l.h) }

// DieRootType returns the type of the root value this is within.
func (v *ValueBase) DieRootType() reflect.Type { return v.l.h.Base.Type() }

// Clear records that the field is absent: null in patches.
func (v *OptionalMutBase) Clear() { core.Check(write(v.l, core.OpClear, reflect.Value{}, false)) }

// Empty records that a list or map field is present and empty.
func (v *ValueMutBase) Empty() { core.Check(write(v.l, core.OpEmpty, reflect.Value{}, true)) }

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

// AnyValue is the handle of a value of type V that isn't a field with an
// accessor, of an immutable die, such as one found by its path, or a map's
// entry in generic code. It is a [Value].
type AnyValue[V any] struct{ ValueBase }

// AnyValueMut is [AnyValue], of a mutable die. It is a [ValueMut].
type AnyValueMut[V any] struct{ ValueMutBase }

// LocateValueAt returns the handle for the value of type V at a path within d's
// root, such as one a JSONPath expression found. It returns an error if the
// value at the path isn't a V.
func LocateValueAt[V any](d base.Die, p base.Path) (*AnyValue[V], error) {
	l, err := leafAt(d, p, reflect.TypeFor[V]())
	if err != nil {
		return nil, err
	}
	return &AnyValue[V]{ValueBase{l}}, nil
}

// MustLocateValueAt is [LocateValueAt], panicking rather than returning an error.
func MustLocateValueAt[V any](d base.Die, p base.Path) *AnyValue[V] {
	return core.Must(LocateValueAt[V](d, p))
}

// LocateValueMutAt returns the handle for the value of type V at a path within a
// mutable die's root. The path may be outside d itself, such as the namespace
// of the object a subject is part of. It returns an error if the value at the
// path isn't a V.
func LocateValueMutAt[V any](d base.MutableDie, p base.Path) (*AnyValueMut[V], error) {
	l, err := leafAt(d, p, reflect.TypeFor[V]())
	if err != nil {
		return nil, err
	}
	return anyValueMut[V](l), nil
}

// MustLocateValueMutAt is [LocateValueMutAt], panicking rather than returning an error.
func MustLocateValueMutAt[V any](d base.MutableDie, p base.Path) *AnyValueMut[V] {
	return core.Must(LocateValueMutAt[V](d, p))
}

func anyValueMut[V any](l leaf) *AnyValueMut[V] {
	return &AnyValueMut[V]{ValueMutBase{OptionalMutBase{ValueBase{l}}}}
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

// DieValue marks the handle as a location of its value. It does nothing.
func (*AnyValue[V]) DieValue(*V) {}

// Get returns a copy of the current value.
func (v *AnyValue[V]) Get() V { return ReadValue(&v.ValueBase).(V) }

// Lookup returns the current value, and whether the leaf is present.
func (v *AnyValue[V]) Lookup() (V, bool) { return v.Get(), v.Has() }

// DieValue marks the handle as a location of its value. It does nothing.
func (*AnyValueMut[V]) DieValue(*V) {}

// Get returns a copy of the current value.
func (v *AnyValueMut[V]) Get() V { return ReadValue(&v.ValueBase).(V) }

// Lookup returns the current value, and whether the leaf is present.
func (v *AnyValueMut[V]) Lookup() (V, bool) { return v.Get(), v.Has() }

// DieReadOnly returns the immutable handle of the leaf, sharing this one's
// state.
func (v *AnyValueMut[V]) DieReadOnly() *AnyValue[V] { return &AnyValue[V]{ValueBase: v.ValueBase} }

// DieObserve observes the leaf: after each mutation that changes it, fn is
// called with it and the change.
func (v *AnyValueMut[V]) DieObserve[F ~func(v *AnyValueMut[V], c base.Change[*AnyValue[V]])](fn F) {
	base.ObserveLocation(v, fn)
}

// Set records the value as intent, even when it is the zero value.
func (v *AnyValueMut[V]) Set(x V) { SetValue(&v.ValueMutBase, &x) }

// Replace records src's value, or that the leaf is absent, as intent.
func (v *AnyValueMut[V]) Replace(src base.LocatedAs[V]) { ReplaceValue(&v.OptionalMutBase, src) }
