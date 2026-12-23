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

package die

import (
	"reflect"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/fields"
	"reconciler.io/dies/v2/die/internal/core"
)

// The types a die's methods name are declared here, or are aliases here, so
// that code that uses a die needs only this package for them: the handles of
// common types, in zz_generated.handles.go, those below, and the types of the
// functions that methods take. Editors write a function's parameters as its
// type's declaration has them, so an alias of its type isn't enough.

// StampFunc is a function that a die's DieStampE and DieStampAtomic take: pass
// a function of a mutable die that returns an error, such as a literal.
//
// T isn't used. The methods are generic, as Go compiles a generic method only
// where it is called, and T is their type parameter, whose constraint only one
// type satisfies, so a call infers it. It is of the function's type because
// gopls writes the type arguments of a method that its arguments' types don't
// have, and that is a type of its own because gopls completes a function
// literal for one, and not for a type parameter that is a function.
type StampFunc[M, T any] func(m M) error

// ObserveFunc is a function that the DieObserve of a mutable die or handle
// takes: pass a function of it and its change, such as a literal. T isn't
// used: see [StampFunc].
type ObserveFunc[M, D, T any] func(m M, c Change[D])

// ElemPredicate is a function that a list map's Filter, Find, Any and Every
// take: pass a function of an element's die, such as a literal. T isn't used:
// see [StampFunc].
type ElemPredicate[E, T any] func(e E) bool

// ItemPredicate is [ElemPredicate] for a list, whose function also takes the
// element's index.
type ItemPredicate[E, T any] func(i int, e E) bool

// EntryPredicate is [ElemPredicate] for a map, whose function takes an entry's
// key and value.
type EntryPredicate[K, V, T any] func(key K, value V) bool

// AnyValue is the handle of a value of type V that isn't a field with an
// accessor, of an immutable die, such as one found by its path, or a map's
// entry in generic code. It is a [Value].
type AnyValue[V any] fields.ValueBase

// AnyValueMut is [AnyValue], of a mutable die. It is a [ValueMut].
type AnyValueMut[V any] fields.ValueMutBase

// LocateValueAt returns the handle for the value of type V at a path within d's
// root, such as one a JSONPath expression found. It returns an error if the
// value at the path isn't a V.
func LocateValueAt[V any](d Die, p Path) (*AnyValue[V], error) {
	v := new(AnyValue[V])
	if err := fields.LocateAt((*fields.ValueBase)(v), d, p, reflect.TypeFor[V]()); err != nil {
		return nil, err
	}
	return v, nil
}

// MustLocateValueAt is [LocateValueAt], panicking rather than returning an error.
func MustLocateValueAt[V any](d Die, p Path) *AnyValue[V] {
	return core.Must(LocateValueAt[V](d, p))
}

// LocateValueMutAt returns the handle for the value of type V at a path within a
// mutable die's root. The path may be outside d itself, such as the namespace
// of the object a subject is part of. It returns an error if the value at the
// path isn't a V.
func LocateValueMutAt[V any](d MutableDie, p Path) (*AnyValueMut[V], error) {
	v := new(AnyValueMut[V])
	if err := fields.LocateAtMut((*fields.ValueMutBase)(v), d, p, reflect.TypeFor[V]()); err != nil {
		return nil, err
	}
	return v, nil
}

// MustLocateValueMutAt is [LocateValueMutAt], panicking rather than returning an error.
func MustLocateValueMutAt[V any](d MutableDie, p Path) *AnyValueMut[V] {
	return core.Must(LocateValueMutAt[V](d, p))
}

// DieValue marks the handle as a location of its value. It does nothing.
func (*AnyValue[V]) DieValue(*V) {}

// Get returns a copy of the current value.
func (v *AnyValue[V]) Get() V { return fields.ReadValue((*fields.ValueBase)(v)).(V) }

// Lookup returns the current value, and whether the leaf is present.
func (v *AnyValue[V]) Lookup() (V, bool) { return v.Get(), v.Has() }

// DieValue marks the handle as a location of its value. It does nothing.
func (*AnyValueMut[V]) DieValue(*V) {}

// Get returns a copy of the current value.
func (v *AnyValueMut[V]) Get() V {
	return fields.ReadValue(fields.ValueOfMut((*fields.ValueMutBase)(v))).(V)
}

// Lookup returns the current value, and whether the leaf is present.
func (v *AnyValueMut[V]) Lookup() (V, bool) { return v.Get(), v.Has() }

// DieReadOnly returns the immutable handle of the leaf, sharing this one's
// state.
func (v *AnyValueMut[V]) DieReadOnly() *AnyValue[V] {
	return (*AnyValue[V])(fields.ValueOfMut((*fields.ValueMutBase)(v)))
}

// DieObserve observes the leaf: after each mutation that changes it, fn is
// called with it and the change.
func (v *AnyValueMut[V]) DieObserve[T struct{}](fn ObserveFunc[*AnyValueMut[V], *AnyValue[V], T]) {
	base.ObserveLocation(v, fn)
}

// Set records the value as intent, even when it is the zero value.
func (v *AnyValueMut[V]) Set(x V) { fields.SetValue((*fields.ValueMutBase)(v), &x) }

// Replace records src's value, or that the leaf is absent, as intent.
func (v *AnyValueMut[V]) Replace(src LocatedAs[V]) {
	fields.ReplaceValue(fields.OptionalOfMut((*fields.ValueMutBase)(v)), src)
}

// EntryOf returns the handle of a map's value for key k, whether or not the
// map has it: a location of a V, as a field's handle is, for what takes one,
// such as a validation error about the value rather than the map, a scope, a
// jig's binding or [ValueMut]'s Replace. Its path is the map's with the key.
// A declared map's Entry returns the value's declared handle.
func EntryOf[K ~string, V any](m Map[K, V], k K) *AnyValue[V] {
	v := new(AnyValue[V])
	fields.LocateEntryOf((*fields.ValueBase)(v), m, string(k))
	return v
}

// EntryMutOf is [EntryOf], of a mutable die's map: its handle's Set sets the
// key, and its Clear removes it.
func EntryMutOf[K ~string, V any](m MapMut[K, V], k K) *AnyValueMut[V] {
	v := new(AnyValueMut[V])
	fields.LocateEntryOfMut((*fields.ValueMutBase)(v), m, string(k))
	return v
}
