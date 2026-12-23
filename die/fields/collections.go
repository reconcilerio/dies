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
	"iter"
	"reflect"
	"slices"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
)

// Collections are always attached to a die. An immutable die's read, and
// return immutable dies of their elements; a mutable die's also write, in
// place.

// Map is a map of string-kinded keys K to V values.
type Map[K ~string, V any] struct {
	h  *core.Holder
	at base.Path
}

// MapMut is the map of a mutable die.
type MapMut[K ~string, V any] struct {
	Map[K, V]
}

// DieReadOnly returns the immutable map of the same location, sharing this
// one's state: it reads what is written through this one.
func (m *MapMut[K, V]) DieReadOnly() *Map[K, V] {
	ro := m.Map
	return &ro
}

func (m *Map[K, V]) DiePath() base.Path { return m.at }

func (m *Map[K, V]) handleState() (*core.Holder, base.Path) { return m.h, m.at }

// DieValue marks a map as a location of a map[K]V, for [base.LocatedAs]. It
// does nothing.
func (*Map[K, V]) DieValue(*map[K]V) {}

// DieRoot returns the root die this is within: see [base.Root].
func (m *Map[K, V]) DieRoot() base.Die { return base.RootOf(m.h) }

// DieRootType returns the type of the root value this is within.
func (m *Map[K, V]) DieRootType() reflect.Type { return m.h.Base.Type() }

func (m *Map[K, V]) entry(k K) base.Path { return core.ChildPath(m.at, core.MapKeyStep(string(k))) }

// At returns the value for key k, or the zero value.
func (m *Map[K, V]) At(k K) V {
	v := core.Must(m.h.ValueAt(m.entry(k)))
	return v.Interface().(V)
}

// Entry returns the handle of the value for key k, whether or not the map
// has it: a location of a V, as a field's handle is, for what takes one, such
// as a validation error about the value rather than the map, a scope, a jig's
// binding or [ValueMut.Replace]. Its path is the map's with the key.
//
//	for k, v := range d.Metadata().Labels().All() {
//		if !valid(v) {
//			errs = append(errs, validation.Invalid(d.Metadata().Labels().Entry(k), "must be a valid label value"))
//		}
//	}
func (m *Map[K, V]) Entry(k K) *AnyValue[V] {
	return &AnyValue[V]{ValueBase{m.entryLeaf(k)}}
}

// Entry returns the mutable handle of the value for key k, whether or not
// the map has it, as [Map.Entry] does: its Set sets the key, and its Clear
// removes it.
func (m *MapMut[K, V]) Entry(k K) *AnyValueMut[V] {
	return anyValueMut[V](m.entryLeaf(k))
}

func (m *Map[K, V]) entryLeaf(k K) leaf {
	return leaf{h: m.h, at: m.at, rel: base.Path{core.MapKeyStep(string(k))}}
}

// Has reports whether the map has key k.
func (m *Map[K, V]) Has(k K) bool {
	return core.Must(m.h.Has(m.entry(k)))
}

// Lookup returns what At and Has do together: the value for key k, or the
// zero value, and whether the map has the key, as a Go map's
// v, ok := m[k] does.
func (m *Map[K, V]) Lookup(k K) (V, bool) {
	return m.At(k), m.Has(k)
}

// write writes through the map, returning it.
func (m *MapMut[K, V]) write(rel base.Path, o core.Op, v reflect.Value, union bool) error {
	_, err := m.h.Write(m.at, rel, core.SetOp(o, v), union)
	return err
}

// Set sets the value for key k.
func (m *MapMut[K, V]) Set(k K, v V) {
	core.Check(m.write(base.Path{core.MapKeyStep(string(k))}, core.OpSet, core.DeepCopy(reflect.ValueOf(&v).Elem()), true))
}

// Remove removes key k.
func (m *MapMut[K, V]) Remove(k K) {
	core.Check(m.write(base.Path{core.MapKeyStep(string(k))}, core.OpClear, reflect.Value{}, false))
}

// Clear removes the map: null in patches.
func (m *MapMut[K, V]) Clear() {
	core.Check(m.write(nil, core.OpClear, reflect.Value{}, false))
}

// Empty sets the map to present and empty: {} in patches.
func (m *MapMut[K, V]) Empty() {
	core.Check(m.write(nil, core.OpEmpty, reflect.Value{}, true))
}

// Replace replaces the map with a copy of src's, of a die or handle of any
// root, or removes it, as Clear does, when src is absent. It records the
// diff as intent, as writes of each change would: keys src doesn't have are
// removed, and those whose values differ are set. The map is a copy, so
// later writes to src aren't seen here.
//
//	current.Metadata().Labels().Replace(desired.Metadata().Labels())
func (m *MapMut[K, V]) Replace(src base.LocatedAs[map[K]V]) {
	core.Check(core.ReplaceAt(m.h, m.at, nil, src))
}

// Len returns the number of entries.
// Get returns a copy of the map, or nil when it is absent, as a whole
// value: of a named map type, convert it, for its methods:
//
//	limits := corev1.ResourceList(resources.Limits().Get())
//	cpu := limits.Cpu()
func (m *Map[K, V]) Get() map[K]V {
	v := core.Must(m.h.ValueAt(m.at))
	if !v.IsValid() || v.IsNil() {
		return nil
	}
	return v.Convert(reflect.TypeFor[map[K]V]()).Interface().(map[K]V)
}

func (m *Map[K, V]) Len() int {
	v := core.Must(m.h.ValueAt(m.at))
	return v.Len()
}

// Keys returns the keys in sorted order.
func (m *Map[K, V]) Keys() []K {
	v := core.Must(m.h.ValueAt(m.at))
	keys := make([]K, 0, v.Len())
	for _, k := range v.MapKeys() {
		keys = append(keys, K(k.String()))
	}
	slices.Sort(keys)
	return keys
}

// All yields each entry in sorted key order.
func (m *Map[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		v := core.Must(m.h.ValueAt(m.at))
		for _, k := range m.Keys() {
			if !yield(k, v.MapIndex(reflect.ValueOf(k).Convert(v.Type().Key())).Interface().(V)) {
				return
			}
		}
	}
}
