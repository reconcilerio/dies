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
	"reconciler.io/dies/v2/die/internal/dies"
)

// The handles of maps are types declared for each type of map, as those of
// lists are, and for the same reason: see [ListBase]. This package declares
// [StringMap], such as an object's labels, and generated dies declare others,
// such as QuantityMapByResourceName, over [MapBase] and the functions here.
// [Map] and [MapMut] are interfaces of them, for generic code.

// Map is the handle of a map of string-kinded keys K to V values of an
// immutable die, for generic code.
//
// A declared handle also has Entry, which returns the declared handle of the
// value for a key, as [EntryOf] does for generic code, AtEach, which returns
// that of every entry, as a [ListMap]'s does of every element, and Map, Reduce,
// Filter, Find, Any and Every, which generic code calls as [MapSeq] and the
// like, with what All returns. A mutable one has DieObserve too, which it calls
// as [base.ObserveAt].
type Map[K ~string, V any] interface {
	base.LocatedAs[map[K]V]
	// Get returns a copy of the map, or nil when it is absent, as a whole
	// value: of a named map type, convert it, for its methods:
	//
	//	limits := corev1.ResourceList(resources.Limits().Get())
	//	cpu := limits.Cpu()
	Get() map[K]V
	// Len returns the number of entries.
	Len() int
	// At returns the value for key k, or the zero value.
	At(k K) V
	// Has reports whether the map has key k.
	Has(k K) bool
	// Lookup returns what At and Has do together: the value for key k, or the
	// zero value, and whether the map has the key, as a Go map's
	// v, ok := m[k] does.
	Lookup(k K) (V, bool)
	// Keys returns the keys in sorted order.
	Keys() []K
	// All yields each entry in sorted key order. Entries can be removed while
	// ranging.
	All() iter.Seq2[K, V]
}

// MapMut is the handle of a map of a mutable die, for generic code.
type MapMut[K ~string, V any] interface {
	Map[K, V]
	// Set sets the value for key k.
	Set(k K, v V)
	// Remove removes key k.
	Remove(k K)
	// Clear removes the map: null in patches.
	Clear()
	// Empty sets the map to present and empty: {} in patches.
	Empty()
	// Replace replaces the map with a copy of src's, of a die or handle of any
	// root, or removes it, as Clear does, when src is absent. It records the
	// diff as intent, as writes of each change would: keys src doesn't have are
	// removed, and those whose values differ are set. The map is a copy, so
	// later writes to src aren't seen here.
	//
	//	current.Metadata().Labels().Replace(desired.Metadata().Labels())
	Replace(src base.LocatedAs[map[K]V])
}

// EntryOf returns the handle of a map's value for key k, whether or not the
// map has it: a location of a V, as a field's handle is, for what takes one,
// such as a validation error about the value rather than the map, a scope, a
// jig's binding or [ValueMut]'s Replace. Its path is the map's with the key.
// A declared map's Entry returns the value's declared handle.
func EntryOf[K ~string, V any](m Map[K, V], k K) *AnyValue[V] {
	return &AnyValue[V]{ValueBase{entryOf(m, string(k))}}
}

// EntryMutOf is [EntryOf], of a mutable die's map: its handle's Set sets the
// key, and its Clear removes it.
func EntryMutOf[K ~string, V any](m MapMut[K, V], k K) *AnyValueMut[V] {
	return anyValueMut[V](entryOf(m, string(k)))
}

func entryOf(m any, k string) leaf {
	h, at := m.(stated).handleState()
	return leaf{h: h, at: at, rel: base.Path{core.MapKeyStep(k)}}
}

// MapBase is the base of a [Map].
type MapBase struct {
	h  *core.Holder
	at base.Path
}

// MapMutBase is the base of a [MapMut].
type MapMutBase struct{ MapBase }

// LocateMap makes m, of a new handle, the location of a map field of a die.
func LocateMap(m *MapBase, d any, t *Table, i int) {
	f := t.at(i)
	h, at := dies.MustStateOf(d)
	*m = MapBase{h: h, at: core.ChildPath(at, f.step)}
}

// DiePath returns the location of the map within its root.
func (m *MapBase) DiePath() base.Path { return m.at }

func (m *MapBase) handleState() (*core.Holder, base.Path) { return m.h, m.at }

// DieRoot returns the root die this is within: see [base.Root].
func (m *MapBase) DieRoot() base.Die { return base.RootOf(m.h) }

// DieRootType returns the type of the root value this is within.
func (m *MapBase) DieRootType() reflect.Type { return m.h.Base.Type() }

// Len returns the number of entries.
func (m *MapBase) Len() int { return core.Must(m.h.ValueAt(m.at)).Len() }

// Clear removes the map: null in patches.
func (m *MapMutBase) Clear() { m.write(nil, core.OpClear, reflect.Value{}, false) }

// Empty sets the map to present and empty: {} in patches.
func (m *MapMutBase) Empty() { m.write(nil, core.OpEmpty, reflect.Value{}, true) }

func (m *MapMutBase) write(rel base.Path, o core.Op, v reflect.Value, union bool) {
	_, err := m.h.Write(m.at, rel, core.SetOp(o, v), union)
	core.Check(err)
}

// ReadMap sets what to points to, a nil map, to a copy of a map, unless it is
// absent.
func ReadMap(m *MapBase, to any) {
	if v := core.Must(m.h.ValueAt(m.at)); v.IsValid() && !v.IsNil() {
		reflect.ValueOf(to).Elem().Set(v)
	}
}

// MapKeys returns a map's keys, in sorted order.
func MapKeys(m *MapBase) []string {
	v := core.Must(m.h.ValueAt(m.at))
	keys := make([]string, 0, v.Len())
	for _, k := range v.MapKeys() {
		keys = append(keys, k.String())
	}
	slices.Sort(keys)
	return keys
}

// ReadEntry returns a copy of a map's value for a key, or the zero value.
func ReadEntry(m *MapBase, k string) any {
	return core.Must(m.h.ValueAt(core.ChildPath(m.at, core.MapKeyStep(k)))).Interface()
}

// HasEntry reports whether a map has a key.
func HasEntry(m *MapBase, k string) bool {
	return core.Must(m.h.Has(core.ChildPath(m.at, core.MapKeyStep(k))))
}

// LocateEntry makes v, of a new handle, the location of a map's value for a
// key.
func LocateEntry(v *ValueBase, m *MapBase, k string) { v.l = entryOf(m, k) }

// EachEntry makes v, of a new handle, the location of every entry's value of a
// map.
func EachEntry(v *ValueBase, m *MapBase) {
	v.l = leaf{h: m.h, at: m.at, rel: base.Path{core.EachStep(nil, nil)}}
}

// SetEntry sets a map's value for a key to a copy of what v points to.
func SetEntry(m *MapMutBase, k string, v any) {
	m.write(base.Path{core.MapKeyStep(k)}, core.OpSet, core.DeepCopy(reflect.ValueOf(v).Elem()), true)
}

// RemoveEntry removes a key of a map.
func RemoveEntry(m *MapMutBase, k string) {
	m.write(base.Path{core.MapKeyStep(k)}, core.OpClear, reflect.Value{}, false)
}

// ReplaceMap replaces a map with a copy of src's.
func ReplaceMap(m *MapMutBase, src base.Located) { core.Check(core.ReplaceAt(m.h, m.at, nil, src)) }
