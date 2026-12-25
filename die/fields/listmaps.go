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

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
)

// ListMap is the handle of a list of C elements, each identified by a key
// K, whose dies are CD, for generic code.
//
// A list may have several elements with the same key, as an API server may
// have stored it. A die keeps them all, and Get returns them, but a key is one
// element, the last with it: At, Has, Len, Keys and All have each key once.
//
// A declared handle also has Map, Reduce, Filter, Find, Any and Every, which
// generic code calls as [MapSeq] and the like, with what All returns, and a
// mutable one DieObserve, which it calls as [base.ObserveAt].
type ListMap[C, CD, K any] interface {
	base.LocatedAs[[]C]
	// Get returns a copy of the list, or nil when it is absent, as a whole
	// value, of the elements in list order.
	Get() []C
	// Len returns the number of elements, one for each key.
	Len() int
	// At returns the element with key k. Reading a missing element returns
	// zero values; the first write creates it with its key fields set. A write
	// through it can't change its key: a key's accessor only reads, and a write
	// of the whole element with another key panics. A mutable list's Remove and
	// Set change it.
	At(k K) CD
	// Has reports whether an element with key k exists.
	Has(k K) bool
	// Lookup returns what At and Has do together: the die of the element with
	// key k, and whether it exists, as a map lookup's comma-ok does. An
	// element that doesn't exist reads as absent, and its die's first write
	// creates it.
	Lookup(k K) (CD, bool)
	// Keys returns the element keys, each once, in list order, with defaulted key fields
	// filled in.
	Keys() []K
	// All yields each element's key and attached die, in list order. Elements
	// can be removed while ranging.
	All() iter.Seq2[K, CD]
	// AtEach returns the die of every element of the list, those it will
	// have too, as a location: it, or a location within it, such as
	// AtEach().Image(). It is one to pass on, not to read or write, which
	// panics, as it isn't one element: a mutable one's DieObserve observes
	// it, and is called once for each element whose value there a mutation
	// changes, adds or removes, with that element's location; to die.Values
	// and die.Locations, for what is there now; to die.Only and die.Except,
	// for the intent of each; to a comparison's IgnoreFields; and to a jig's
	// binding, of jigs.One and jigs.Each.
	//
	//	d.Spec().Containers().AtEach().DieObserve(fn)
	//
	// The change of an element added, or removed, has it absent before, or
	// after, as base.Has tells; writing to a removed element adds it again.
	AtEach() CD
}

// ListMapMut is the handle of the list map of a mutable die, whose element
// dies, CDM, are mutable, for generic code.
//
// A write through a key that several elements have leaves one, where the
// first was, of the last's value with the write; the elements of other keys
// stay as they are. A write can't give a list more elements with a key than
// it had, which panics.
//
// Its elements, CEM, are the elements' dies, CDM, with keys that only read, as
// an element is found by its key: see its DieMut, which returns the CDM. An
// element that was removed is a CDM.
type ListMapMut[C, CDM, CEM, K any] interface {
	ListMap[C, CEM, K]
	// Remove removes the element with key k, or every one with it, and returns
	// it, or the last, as a die of its own, or nil if there was none. It has
	// the intent and the unknown fields it had in the list, and what's written
	// to it isn't written to the list until it's set. To change an element's
	// key:
	//
	//	c := d.Spec().Containers().Remove("web")
	//	c.Name().Set("app")
	//	d.Spec().Containers().Set(c)
	Remove(k K) CDM
	// Set sets the element with src's key to a copy of src, a die of any root:
	// it is appended if the list doesn't have one, and replaced if it does. An
	// element that was removed is set with the intent it has, so setting it as
	// it was leaves the die as it was. In a list without keys, or a plain
	// object, that a jig shows as a list map, it goes last. Any other is set as
	// SetValue sets a value, with its unknown fields.
	Set(src base.LocatedAs[C])
	// SetValue sets the element with c's key to c: it is appended if the list
	// doesn't have one, and replaced if it does, as intent, as Replace
	// replaces a list: what differs is written, field by field, so fields c
	// doesn't have are cleared, and nothing is written if they're the same.
	// The element is a copy of c, so later changes to c aren't seen here.
	//
	//	d.Spec().Containers().SetValue(corev1.Container{Name: "app", Image: "app:2"})
	SetValue(c C)
	// Clear removes the list: null in patches.
	Clear()
	// Empty sets the list to present and empty: [] in patches.
	Empty()
	// Replace replaces the list with a copy of src's, of a die or handle of
	// any root, or removes it, as Clear does, when src is absent. It records
	// the diff as intent, as writes of each change would: elements src doesn't
	// have are removed, its new elements are set, and those of both are diffed
	// by field. The list is in src's order: where those writes would leave it in
	// another, it is set whole. The list is a copy, so later writes to src
	// aren't seen here.
	//
	//	current.Status().Conditions().Replace(desired.Status().Conditions())
	Replace(src base.LocatedAs[[]C])
}

// ListMapBase is the base of a [ListMap].
type ListMapBase struct{ listMapReads }

type listMapReads struct{ listState }

// ListMapMutBase is the base of a [ListMapMut].
type ListMapMutBase struct{ listMapWrites }

type listMapWrites struct{ listMapBase }

// ListMapOfMut returns the base a mutable list map reads with.
func ListMapOfMut(l *ListMapMutBase) *ListMapBase { return &l.listMapBase }

// LocateListMap makes l, of a new handle, the location of a list-map field of
// a die.
func LocateListMap(l *ListMapBase, d any, t *Table, i int) { l.listState = listOf(d, t, i) }

// LocateListMapMut is [LocateListMap] for a mutable die.
func LocateListMapMut(l *ListMapMutBase, d any, t *Table, i int) { l.listState = listOf(d, t, i) }

// Len returns the number of elements, of which a key that the list repeats
// has one: see Keys.
func (l *listMapReads) Len() int {
	v := core.Must(l.h.ValueAt(l.at))
	if !v.IsValid() {
		return 0
	}
	if unique := core.UniqueElems(v, l.f.fd.Keys); unique != nil {
		return len(unique)
	}
	return v.Len()
}

// Clear removes the list: null in patches.
func (l *listMapWrites) Clear() { l.write(nil, core.OpClear, false) }

// Empty sets the list to present and empty: [] in patches.
func (l *listMapWrites) Empty() { l.write(nil, core.OpEmpty, true) }

func (l *ListMapBase) step(key []any) core.Step {
	return core.KeyStep(l.elem(), l.f.fd.Keys, key)
}

// ListMapValue returns a copy of a list map, as a slice of its elements'
// type, which is nil when it is absent.
func ListMapValue(l *ListMapBase) any { return l.value() }

// ListMapKeyed returns a copy of a list map, as [ListMapValue] does, with the
// elements' unset key fields defaulted, and one element of each key.
func ListMapKeyed(l *ListMapBase) any {
	v := core.Must(l.h.ValueAt(l.at))
	unique := core.UniqueElems(v, l.f.fd.Keys)
	n := v.Len()
	if unique != nil {
		n = len(unique)
	}
	out := reflect.MakeSlice(reflect.SliceOf(l.elem()), n, n)
	for i := range n {
		j := i
		if unique != nil {
			j = unique[i]
		}
		out.Index(i).Set(core.WithKeyDefaults(v.Index(j), l.f.fd.Keys))
	}
	return out.Interface()
}

// ElemByKey makes to, a new die, the die of the element with a key, given as
// the values of its key fields.
func ElemByKey(l *ListMapBase, to any, key ...any) {
	core.SetState(to, l.h, core.ChildPath(l.at, l.step(key)))
}

// HasKey reports whether a list map has an element with a key.
func HasKey(l *ListMapBase, key ...any) bool {
	list := core.Must(l.h.ValueAt(l.at))
	return core.Must(core.FindElem(list, l.step(key))) >= 0
}

// TakeByKey removes the element of a list map with a key, and makes to, a new
// die, a root of its own of the element removed. It reports whether there was
// one.
func TakeByKey(l *ListMapMutBase, to any, key ...any) bool {
	h := core.Must(l.h.Take(l.at, base.Path{l.step(key)}))
	if h == nil {
		return false
	}
	core.SetState(to, h, nil)
	return true
}

// PutElem sets the element of a list map with src's key to a copy of src.
func PutElem(l *ListMapMutBase, src base.Located) {
	core.Check(l.h.Put(l.at, l.f.fd.Keys, src))
}

// SetByKey sets the element of a list map with the key of what c points to.
func SetByKey(l *ListMapMutBase, c any) {
	v := core.DeepCopy(reflect.ValueOf(c).Elem())
	core.Check(core.ReplaceValueAt(l.h, l.at, base.Path{core.KeyStepOf(l.elem(), l.f.fd.Keys, v)}, true, v))
}

// ReplaceListMap replaces a list map with a copy of src's.
func ReplaceListMap(l *ListMapMutBase, src base.Located) {
	core.Check(core.ReplaceAt(l.h, l.at, nil, src))
}

// EachElem makes to, a new die, the die of every element of a list map.
func EachElem(l *ListMapBase, to any) {
	core.SetState(to, l.h, core.ChildPath(l.at, core.EachStep(l.elem(), l.f.fd.Keys)))
}
