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

// Package fields has the handles a die's accessors return, [Value],
// [Optional], [List], [ListMap] and [Map], and the field tables generated dies
// declare to make them.
package fields

import (
	"reflect"

	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"
)

// The functions generated accessors call, of a die, its field table and the
// index of the field in it. They are of only the types the accessor returns:
// generated code pairs a die with its own table, so nothing is compiled for
// each die. d is a die, immutable, or mutable for those that say so.

// Child returns the immutable die for a struct field of an immutable die,
// attached to it.
func Child(d any, t *Table, i int) any {
	f := t.at(i)
	h, at := dies.MustStateOf(d)
	return dies.New(reflect.TypeOf(f.Die).Elem(), h, core.ChildPath(at, f.step))
}

// ChildMut returns the mutable die for a struct field of a mutable die,
// attached to it.
func ChildMut(d any, t *Table, i int) any {
	f := t.at(i)
	h, at := dies.MustStateOf(d)
	return dies.New(reflect.TypeOf(f.DieMut).Elem(), h, core.ChildPath(at, f.step))
}

// located returns a field, and the location of a die's.
func located(d any, t *Table, i int) (*field, *core.Holder, core.Path) {
	f := t.at(i)
	h, at := dies.MustStateOf(d)
	return f, h, core.ChildPath(at, f.step)
}

// ListMapOf returns the collection for a list-map field of an immutable die,
// attached to it.
func ListMapOf[C, CD, K any](d any, t *Table, i int) *ListMap[C, CD, K] {
	f, h, at := located(d, t, i)
	return &ListMap[C, CD, K]{h: h, at: at, keys: f.fd.Keys, key: f.Key.(func(K) []any), keyOf: f.KeyOf.(func(C) K), wrap: dies.Wrap[CD]}
}

// ListMapMutOf returns the collection for a list-map field of a mutable die,
// attached to it.
func ListMapMutOf[C, CD, CDM, K any](d any, t *Table, i int) *ListMapMut[C, CD, CDM, K] {
	f, h, at := located(d, t, i)
	return &ListMapMut[C, CD, CDM, K]{ListMap: ListMap[C, CDM, K]{h: h, at: at, keys: f.fd.Keys, key: f.Key.(func(K) []any), keyOf: f.KeyOf.(func(C) K), wrap: dies.Wrap[CDM]}, readOnly: dies.Wrap[CD]}
}

// MapOf returns the collection for a map field of an immutable die, attached
// to it.
func MapOf[K ~string, V any](d any, t *Table, i int) *Map[K, V] {
	_, h, at := located(d, t, i)
	return &Map[K, V]{h: h, at: at}
}

// MapMutOf returns the collection for a map field of a mutable die, attached
// to it.
func MapMutOf[K ~string, V any](d any, t *Table, i int) *MapMut[K, V] {
	_, h, at := located(d, t, i)
	return &MapMut[K, V]{Map[K, V]{h: h, at: at}}
}
