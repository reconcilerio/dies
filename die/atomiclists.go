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
	"iter"

	"reconciler.io/dies/v2/die/fields"
)

type (
	listBase    = fields.ListBase
	listMutBase = fields.ListMutBase
)

// AtomicList is a list map of an immutable die as an atomic list, whose
// elements are found by index: see [AtomicListOf]. It is a [List].
type AtomicList[E, ED any] struct {
	listBase
	die func() ED
}

// AtomicListMut is [AtomicList], of a mutable die. It is a [ListMut].
type AtomicListMut[E, EDM any] struct {
	listMutBase
	die func() EDM
}

// AtomicListOf returns a list map as an atomic list: every element it has, by
// its index, in order, including those that a key it repeats doesn't read.
//
//	for i, env := range die.AtomicListOf(app.Env()).All() {
//		fmt.Println(i, env.Name().Get())
//	}
func AtomicListOf[E, ED, K any](l ListMap[E, ED, K]) *AtomicList[E, ED] {
	a := &AtomicList[E, ED]{die: newElem(l)}
	fields.LocateListOf(&a.listBase, l)
	return a
}

// AtomicListMutOf is [AtomicListOf], of a mutable die's list map: for what its
// keys can't do, such as to put its elements in another order, or to remove one
// of two with the same key.
//
//	env := die.AtomicListMutOf(app.Env())
//	env.Remove(0)
//	env.Set(env.At(1), env.At(0))
//
// Each write is of the whole list, as an atomic list's is, so an apply of it
// takes ownership of every element. A write may not repeat a key the list
// didn't, which panics, as a write by key does.
//
// An element found by its index has no key in its path, so its die is an EDM,
// whose keys can be written.
func AtomicListMutOf[E, EDM any, EEM interface{ DieMut() EDM }, K any](l ListMapMut[E, EDM, EEM, K]) *AtomicListMut[E, EDM] {
	elem := newElem[E, EEM, K](l)
	a := &AtomicListMut[E, EDM]{die: func() EDM { return elem().DieMut() }}
	fields.LocateListOfMut(&a.listMutBase, l)
	return a
}

// newElem returns a function that makes a new die of a list map's elements,
// which is located where it's used.
func newElem[E, ED, K any](l ListMap[E, ED, K]) func() ED {
	return func() ED {
		var k K
		return l.At(k)
	}
}

// DieValue marks the list as a location of its value. It does nothing.
func (*AtomicList[E, ED]) DieValue(*[]E) {}

// Get returns a copy of the list, or nil when it is absent.
func (l *AtomicList[E, ED]) Get() []E { return fields.ListValue(&l.listBase).([]E) }

// Lookup returns a copy of the list, and whether it is present.
func (l *AtomicList[E, ED]) Lookup() ([]E, bool) { return l.Get(), l.Has() }

// At returns the die of the element at index i.
func (l *AtomicList[E, ED]) At(i int) ED {
	d := l.die()
	fields.ElemAt(&l.listBase, d, i)
	return d
}

// All yields each element's index and die, in order.
func (l *AtomicList[E, ED]) All() iter.Seq2[int, ED] { return allOf(l.Len(), l.At) }

// DieValue marks the list as a location of its value. It does nothing.
func (*AtomicListMut[E, EDM]) DieValue(*[]E) {}

// Get returns a copy of the list, or nil when it is absent.
func (l *AtomicListMut[E, EDM]) Get() []E {
	return fields.ListValue(fields.ListOfMut(&l.listMutBase)).([]E)
}

// Lookup returns a copy of the list, and whether it is present.
func (l *AtomicListMut[E, EDM]) Lookup() ([]E, bool) { return l.Get(), l.Has() }

// At returns the die of the element at index i, whose writes set the list.
func (l *AtomicListMut[E, EDM]) At(i int) EDM {
	d := l.die()
	fields.ElemAt(fields.ListOfMut(&l.listMutBase), d, i)
	return d
}

// All yields each element's index and die, in order.
func (l *AtomicListMut[E, EDM]) All() iter.Seq2[int, EDM] { return allOf(l.Len(), l.At) }

func allOf[ED any](n int, at func(int) ED) iter.Seq2[int, ED] {
	return func(yield func(int, ED) bool) {
		for i := range n {
			if !yield(i, at(i)) {
				return
			}
		}
	}
}

// Set sets the list to copies of the items, dies of any root, in order.
func (l *AtomicListMut[E, EDM]) Set(items ...LocatedAs[E]) { fields.SetElems(&l.listMutBase, items) }

// SetValue sets the list to copies of the values, in order.
func (l *AtomicListMut[E, EDM]) SetValue(items ...E) { fields.SetElemValues(&l.listMutBase, items) }

// Append appends copies of the items, dies of any root.
func (l *AtomicListMut[E, EDM]) Append(items ...LocatedAs[E]) {
	fields.AppendElems(&l.listMutBase, items)
}

// AppendValue appends copies of the values.
func (l *AtomicListMut[E, EDM]) AppendValue(items ...E) {
	fields.AppendElemValues(&l.listMutBase, items)
}

// Replace replaces the list with a copy of src's, in its order, or removes it
// when src is absent.
func (l *AtomicListMut[E, EDM]) Replace(src LocatedAs[[]E]) {
	fields.ReplaceList(&l.listMutBase, src)
}
