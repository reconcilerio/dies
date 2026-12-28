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

// The handles of lists and list maps are types that generated dies declare,
// such as ContainerDieListMap, rather than generic types of this package: Go
// compiles the methods of a generic type again in every package that can
// reach it, which, through a die's accessors, is every package that uses the
// die, and those of a declared type once, in its own.
//
// A declared handle is a type of a base, [ListBase] or [ListMapBase], or the
// [ListMutBase] or [ListMapMutBase] of a mutable die's, which holds its state
// and has the methods that don't name its types, and declares those that do
// over the functions here. [List], [ListMut], [ListMap] and [ListMapMut] are
// interfaces of them, for generic code.

// listState is the location of a list and the field it is of.
type listState struct {
	h  *core.Holder
	at base.Path
	f  *field
}

func listOf(d any, t *Table, i int) listState {
	f, h, at := located(d, t, i)
	return listState{h: h, at: at, f: f}
}

// DiePath returns the location of the list within its root.
func (l *listState) DiePath() base.Path { return l.at }

func (l *listState) handleState() any { return l }

// DieRoot returns the root die this is within: see [base.Root].
func (l *listState) DieRoot() base.Die { return base.RootOf(l.h) }

// DieRootType returns the type of the root value this is within.
func (l *listState) DieRootType() reflect.Type { return l.h.Base.Type() }

// Len returns the number of elements.
func (l *listState) Len() int {
	v := core.Must(l.h.ValueAt(l.at))
	if !v.IsValid() {
		return 0
	}
	return v.Len()
}

// elem is the type of the list's elements.
func (l *listState) elem() reflect.Type { return l.f.fd.Typ.Elem() }

// value returns a copy of the list, as a slice of its elements' type, which
// is nil when it is absent.
func (l *listState) value() any {
	v := core.Must(l.h.ValueAt(l.at))
	t := reflect.SliceOf(l.elem())
	if !v.IsValid() || v.IsNil() {
		return reflect.Zero(t).Interface()
	}
	return v.Convert(t).Interface()
}

func (l *listState) write(rel base.Path, o core.Op, union bool) {
	_, err := l.h.Write(l.at, rel, core.SetOp(o, reflect.Value{}), union)
	core.Check(err)
}

// An atomic list, such as a role's rules or a container's args, is written
// whole, as the API server replaces it whole, but it needn't be built whole:
// a [List] reaches its elements by index, as dies of their own where they
// have them and as [Value] handles where they don't, and a [ListMut] sets,
// appends and removes them. Each write is of the whole list, so patches are
// as they were.

// List is the handle of a list of E elements of an immutable die, other
// than a list map, whose elements' handles are ED, for generic code.
//
// A declared handle also has Map, Reduce, Filter, Find, Any and Every, which
// generic code calls as [MapSeq] and the like, with what All returns, and a
// mutable one DieObserve, which it calls as [base.ObserveAt].
type List[E, ED any] interface {
	base.LocatedAs[[]E]
	// Has reports whether the list is present.
	Has() bool
	// Get returns a copy of the list, or nil when it is absent.
	Get() []E
	// Lookup returns what Get and Has do together: a copy of the list, and
	// whether it is present, as a map lookup's comma-ok does. A present list
	// can be empty.
	Lookup() ([]E, bool)
	// Len returns the number of elements.
	Len() int
	// At returns the handle of the element at index i: its die, if it has
	// one, at its index in the list, such as rules[0] in a validation error.
	// Reading an index the list doesn't have returns zero values, so the
	// location can be named before the list has it, such as to observe it;
	// writing through it panics, as Remove does: Append adds elements, and Len
	// says how many there are. A negative index panics.
	At(i int) ED
	// All returns the index and handle of each element, in order. Removing an
	// element moves those after it down one, so don't while ranging: collect
	// the indexes, then remove them from the last to the first.
	All() iter.Seq2[int, ED]
}

// ListMut is the handle of a list of a mutable die, whose elements'
// handles, EDM, are mutable, for generic code.
type ListMut[E, EDM any] interface {
	List[E, EDM]
	// Set sets the list to copies of the items, dies or handles of E of any
	// root, in order. An absent item is the zero E. Setting no items sets the
	// list present and empty, as Empty does.
	//
	//	d.Rules().Set(readRule, writeRule.DieMutable())
	Set(items ...base.LocatedAs[E])
	// SetValue sets the list to copies of the values, in order, as Set sets
	// it to dies'.
	//
	//	d.Args().SetValue("--verbose", "--port=8080")
	SetValue(items ...E)
	// Append appends copies of the items, dies or handles of E of any root,
	// to the list, creating it if it's absent. An absent item is the zero E.
	Append(items ...base.LocatedAs[E])
	// AppendValue appends copies of the values to the list, creating it if
	// it's absent, as Append appends dies'.
	AppendValue(items ...E)
	// Remove removes the element at index i, moving those after it down one.
	// It panics if the list has no such element, as a slice's index does.
	Remove(i int)
	// Clear removes the list: null in patches.
	Clear()
	// Empty sets the list to present and empty: [] in patches.
	Empty()
	// Replace replaces the list with a copy of src's, of a die or handle of
	// any root, or removes it, as Clear does, when src is absent, as intent:
	// it writes nothing when the lists are the same. The list is a copy, so
	// later writes to src aren't seen here.
	Replace(src base.LocatedAs[[]E])
}

// ListBase is the base of a [List].
type ListBase struct{ listReads }

type listReads struct{ listState }

// ListMutBase is the base of a [ListMut].
type ListMutBase struct{ listWrites }

type listWrites struct{ listBase }

// ListOfMut returns the base a mutable list reads with.
func ListOfMut(l *ListMutBase) *ListBase { return &l.listBase }

// LocateList makes l, of a new handle, the location of a list field of a die.
func LocateList(l *ListBase, d any, t *Table, i int) { l.listState = listOf(d, t, i) }

// LocateListMut is [LocateList] for a mutable die.
func LocateListMut(l *ListMutBase, d any, t *Table, i int) { l.listState = listOf(d, t, i) }

// LocateListOf makes l, of a new handle, the location of a list map, whose
// elements it finds by index.
func LocateListOf(l *ListBase, m base.Located) {
	l.listState = *m.(interface{ handleState() any }).handleState().(*listState)
}

// LocateListOfMut is [LocateListOf] for a mutable die's list map.
func LocateListOfMut(l *ListMutBase, m base.Located) { LocateListOf(&l.listBase, m) }

// Has reports whether the list is present.
func (l *listReads) Has() bool { return core.Must(l.h.Has(l.at)) }

// Remove removes the element at index i, moving those after it down one. It
// panics if the list has no such element, as a slice's index does.
func (l *listWrites) Remove(i int) {
	if n := l.Len(); i < 0 || i >= n {
		panic(core.Errorf("die: removing %s: the list has %d elements", core.ChildPath(l.at, core.IndexStep(i)), n))
	}
	l.write(base.Path{core.IndexStep(i)}, core.OpClear, false)
}

// Clear removes the list: null in patches.
func (l *listWrites) Clear() { l.write(nil, core.OpClear, false) }

// Empty sets the list to present and empty: [] in patches.
func (l *listWrites) Empty() { l.write(nil, core.OpEmpty, true) }

// ListValue returns a copy of a list, as a slice of its elements' type, which
// is nil when it is absent.
func ListValue(l *ListBase) any { return l.value() }

// ElemAt makes to, a new die, the die of the element at index i.
func ElemAt(l *ListBase, to any, i int) {
	core.SetState(to, l.h, core.ChildPath(l.at, core.IndexStep(i)))
}

// LocateElem makes v, of a new handle, the location of a list's element at an
// index, which has no die of its own.
func LocateElem(v *ValueBase, l *ListBase, i int) {
	v.l = leaf{h: l.h, at: l.at, rel: base.Path{core.IndexStep(i)}}
}

// SetElems sets a list to copies of the items, a slice of dies or handles.
func SetElems(l *ListMutBase, items any) { l.appendLocated(l.none(), items) }

// SetElemValues sets a list to copies of the values, a slice of its elements'
// type.
func SetElemValues(l *ListMutBase, items any) { l.appendValues(l.none(), items) }

// AppendElems appends copies of the items, a slice of dies or handles.
func AppendElems(l *ListMutBase, items any) { l.appendLocated(l.elems(), items) }

// AppendElemValues appends copies of the values, a slice of the list's
// elements' type.
func AppendElemValues(l *ListMutBase, items any) { l.appendValues(l.elems(), items) }

// ReplaceList replaces a list with a copy of src's.
func ReplaceList(l *ListMutBase, src base.Located) {
	e := l.none()
	switch {
	case core.Must(e.CopyList(src)):
		core.Check(core.WriteElems(l.h, l.at, e, true))
	case l.Has():
		l.Clear()
	}
}

// none returns no elements, of the list's type.
func (l *listState) none() core.Elems {
	return core.Elems{List: reflect.MakeSlice(l.f.fd.Typ, 0, 0)}
}

// elems returns the elements of the list, or none when it is absent.
func (l *listState) elems() core.Elems {
	return core.Must(l.h.ElemsAt(l.at, l.f.fd.Typ))
}

// appendLocated sets the list to e with copies of the items, dies or handles,
// after them.
func (l *listState) appendLocated(e core.Elems, items any) {
	from := reflect.ValueOf(items)
	for i := range from.Len() {
		item, _ := from.Index(i).Interface().(base.Located)
		core.Check(e.AppendLocated(item))
	}
	core.Check(core.WriteElems(l.h, l.at, e, true))
}

// appendValues sets the list to e with copies of the items, a slice of its
// elements' type, after them.
func (l *listState) appendValues(e core.Elems, items any) {
	from := reflect.ValueOf(items)
	for i := range from.Len() {
		e.Append(core.DeepCopy(from.Index(i)))
	}
	core.Check(core.WriteElems(l.h, l.at, e, false))
}
