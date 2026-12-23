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

	"reconciler.io/dies/v2/die/base"
)

// The handles of lists of strings, which many packages' dies have, declared as
// diegen declares those of other lists.

// StringItems is the handle of a list of string elements of an immutable die: see
// [List].
type StringItems struct{ ListBase }

// DieValue marks the list as a location of its value. It does nothing.
func (*StringItems) DieValue(*[]string) {}

// Get returns a copy of the list, or nil when it is absent.
func (l *StringItems) Get() []string { return ListValue(&l.ListBase).([]string) }

// Lookup returns a copy of the list, and whether it is present.
func (l *StringItems) Lookup() ([]string, bool) { return l.Get(), l.Has() }

// At returns the handle of the element at index i.
func (l *StringItems) At(i int) Value[string] {
	return ElemValueAt[string](&l.ListBase, i)
}

// All returns the index and handle of each element, in order.
func (l *StringItems) All() iter.Seq2[int, Value[string]] {
	return func(yield func(int, Value[string]) bool) {
		for i := range l.Len() {
			if !yield(i, l.At(i)) {
				return
			}
		}
	}
}

// StringItemsMut is the handle of a list of string elements of a mutable die: see
// [ListMut].
type StringItemsMut struct{ ListMutBase }

// DieValue marks the list as a location of its value. It does nothing.
func (*StringItemsMut) DieValue(*[]string) {}

// Get returns a copy of the list, or nil when it is absent.
func (l *StringItemsMut) Get() []string { return ListValue(&l.ListBase).([]string) }

// Lookup returns a copy of the list, and whether it is present.
func (l *StringItemsMut) Lookup() ([]string, bool) { return l.Get(), l.Has() }

// At returns the handle of the element at index i.
func (l *StringItemsMut) At(i int) ValueMut[string] {
	return ElemValueMutAt[string](&l.ListBase, i)
}

// All returns the index and handle of each element, in order.
func (l *StringItemsMut) All() iter.Seq2[int, ValueMut[string]] {
	return func(yield func(int, ValueMut[string]) bool) {
		for i := range l.Len() {
			if !yield(i, l.At(i)) {
				return
			}
		}
	}
}

// DieReadOnly returns the immutable list that shares this one's state.
func (l *StringItemsMut) DieReadOnly() *StringItems { return &StringItems{ListBase: l.ListBase} }

// Set sets the list to copies of the items, dies or handles of any root.
func (l *StringItemsMut) Set(items ...base.LocatedAs[string]) {
	SetElems(&l.ListMutBase, items)
}

// SetValue sets the list to copies of the values.
func (l *StringItemsMut) SetValue(items ...string) { SetElemValues(&l.ListMutBase, items) }

// Append appends copies of the items, dies or handles of any root.
func (l *StringItemsMut) Append(items ...base.LocatedAs[string]) {
	AppendElems(&l.ListMutBase, items)
}

// AppendValue appends copies of the values.
func (l *StringItemsMut) AppendValue(items ...string) {
	AppendElemValues(&l.ListMutBase, items)
}

// Replace replaces the list with a copy of src's, or removes it when src is
// absent, as intent.
func (l *StringItemsMut) Replace(src base.LocatedAs[[]string]) {
	ReplaceList(&l.ListMutBase, src)
}
