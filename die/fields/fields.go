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

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"
)

// Typed field references, which generated dies declare in their field
// tables, one for each field; each is checked against the schema as the
// table is built, so a mismatch fails at the table's first use.
//
// They, and the functions generated accessors call with them, are of P, the
// pointer type of the die's value, *T, rather than of T, and of the dies of
// a field's struct rather than of the struct: Go compiles a generic type's
// methods, and a generic function, once for each shape of its type
// arguments, and every pointer type has the same shape, while every struct
// has its own. Of pointers, they are compiled once for every die, rather
// than once for each.

// Field is a leaf field of the value P points to, with value type V.
type Field[P, V any] struct{ fd *core.FieldDesc }

// NewField declares a leaf field of the value P points to.
func NewField[P, V any](wire string) Field[P, V] {
	return Field[P, V]{fd: lookup(elem[P](), wire, reflect.TypeFor[V]())}
}

// Struct is a struct field of the value P points to, held by value or
// pointer, whose dies are CD and CDM.
type Struct[P, CD, CDM any] struct {
	fd *core.FieldDesc
	// inline is the step of a struct P's value inlines, rather than a field
	inline *core.Step
}

// NewInlineStruct is the struct the value P points to inlines, as an
// embedded struct without a json name, whose fields are the value's on the
// wire: its die is at the value's location, of its fields, and its whole
// value is them, so that a write of it whole writes only them, not the
// value's own.
func NewInlineStruct[P, CD, CDM any]() Struct[P, CD, CDM] {
	s := core.InlineStep(elem[P](), dieValueType[CD]())
	return Struct[P, CD, CDM]{inline: &s}
}

// step returns the step of a struct field.
func (f Struct[P, CD, CDM]) step() core.Step {
	if f.inline != nil {
		return *f.inline
	}
	return core.FieldStep(f.fd.Wire)
}

// NewStruct declares a struct field of the value P points to, whose dies are
// CD and CDM.
func NewStruct[P, CD, CDM any](wire string) Struct[P, CD, CDM] {
	t, c := elem[P](), dieValueType[CD]()
	fd := lookup(t, wire, nil)
	if core.Deref(fd.Typ) != c {
		panic(core.Errorf("die: field %q of %s is %s, not %s", wire, t, fd.Typ, c))
	}
	fd.Dies = childDies[CD, CDM]
	return Struct[P, CD, CDM]{fd: fd}
}

// ListMapField is a list-map field of the value P points to, with elements
// C keyed by K.
type ListMapField[P, C, CD, CDM, K any] struct {
	fd    *core.FieldDesc
	key   func(K) []any
	keyOf func(C) K
}

// NewListMap declares a list-map field. key returns the key values in the
// order of the field's listMap keys; keyOf returns an element's key.
func NewListMap[P, C any, CD base.DieOf[C, CD, CDM], CDM base.DieMutOf[C, CD, CDM], K any](wire string, key func(K) []any, keyOf func(C) K) ListMapField[P, C, CD, CDM, K] {
	// the list may be a named type, such as ValidationRules []ValidationRule
	t := elem[P]()
	fd := lookup(t, wire, nil)
	if fd.Typ.Kind() != reflect.Slice || fd.Typ.Elem() != reflect.TypeFor[C]() {
		panic(core.Errorf("die: field %q of %s is %s, not a list of %s", wire, t, fd.Typ, reflect.TypeFor[C]()))
	}
	if fd.Kind != core.KindListMap {
		panic(core.Errorf("die: field %q of %s is not a list map", wire, t))
	}
	fd.Dies = childDies[CD, CDM]
	return ListMapField[P, C, CD, CDM, K]{fd: fd, key: key, keyOf: keyOf}
}

// MapField is a granular map field of the value P points to, with
// string-kinded keys K and values V.
type MapField[P any, K ~string, V any] struct{ fd *core.FieldDesc }

// NewMap declares a granular map field of the value P points to.
func NewMap[P any, K ~string, V any](wire string) MapField[P, K, V] {
	t := elem[P]()
	fd := lookup(t, wire, nil)
	if fd.Kind != core.KindMap || fd.Typ.Key() != reflect.TypeFor[K]() || fd.Typ.Elem() != reflect.TypeFor[V]() {
		panic(core.Errorf("die: field %q of %s is %s, not a map of %s", wire, t, fd.Typ, reflect.TypeFor[V]()))
	}
	return MapField[P, K, V]{fd: fd}
}

// elem returns the type P points to.
func elem[P any]() reflect.Type { return reflect.TypeFor[P]().Elem() }

// dieValueType returns the value type of a die type.
func dieValueType[D any]() reflect.Type {
	return core.ValueTypeOf(reflect.New(reflect.TypeFor[D]().Elem()).Interface())
}

// childDies makes the die of a field's struct, or of its list's element, as
// its accessor would, for code that walks dies by their fields, such as
// validation.
func childDies[CD, CDM any](h *core.Holder, at core.Path, mutable bool) any {
	if mutable {
		return dies.Wrap[CDM](h, at)
	}
	return dies.Wrap[CD](h, at)
}

// lookup finds a field for a field table, recording that t's die manages it.
func lookup(t reflect.Type, wire string, want reflect.Type) *core.FieldDesc {
	fd := core.Describe(t).Field(wire)
	if want != nil && fd.Typ != want {
		panic(core.Errorf("die: field %q of %s is %s, not %s", wire, t, fd.Typ, want))
	}
	core.Manage(t, fd)
	return fd
}

// Child returns the immutable die for a struct field of an immutable die,
// attached to it.
func Child[P, CD, CDM any](d base.LocatedAsPtr[P], f Struct[P, CD, CDM]) CD {
	h, at := dies.MustStateOf(d)
	return dies.Wrap[CD](h, core.ChildPath(at, f.step()))
}

// ChildMut returns the mutable die for a struct field of a mutable die,
// attached to it.
func ChildMut[P, CD, CDM any](d base.LocatedAsPtr[P], f Struct[P, CD, CDM]) CDM {
	h, at := dies.MustStateOf(d)
	return dies.Wrap[CDM](h, core.ChildPath(at, f.step()))
}

// ListMapOf returns the collection for a list-map field of an immutable die,
// attached to it.
func ListMapOf[P, C, CD, CDM, K any](d base.LocatedAsPtr[P], f ListMapField[P, C, CD, CDM, K]) *ListMap[C, CD, K] {
	h, at := dies.MustStateOf(d)
	return &ListMap[C, CD, K]{h: h, at: core.ChildPath(at, core.FieldStep(f.fd.Wire)), keys: f.fd.Keys, key: f.key, keyOf: f.keyOf, wrap: dies.Wrap[CD]}
}

// ListMapMutOf returns the collection for a list-map field of a mutable die,
// attached to it.
func ListMapMutOf[P, C, CD, CDM, K any](d base.LocatedAsPtr[P], f ListMapField[P, C, CD, CDM, K]) *ListMapMut[C, CD, CDM, K] {
	h, at := dies.MustStateOf(d)
	return &ListMapMut[C, CD, CDM, K]{ListMap: ListMap[C, CDM, K]{h: h, at: core.ChildPath(at, core.FieldStep(f.fd.Wire)), keys: f.fd.Keys, key: f.key, keyOf: f.keyOf, wrap: dies.Wrap[CDM]}, readOnly: dies.Wrap[CD]}
}

// MapOf returns the collection for a map field of an immutable die, attached
// to it.
func MapOf[P any, K ~string, V any](d base.LocatedAsPtr[P], f MapField[P, K, V]) *Map[K, V] {
	h, at := dies.MustStateOf(d)
	return &Map[K, V]{h: h, at: core.ChildPath(at, core.FieldStep(f.fd.Wire))}
}

// MapMutOf returns the collection for a map field of a mutable die, attached
// to it.
func MapMutOf[P any, K ~string, V any](d base.LocatedAsPtr[P], f MapField[P, K, V]) *MapMut[K, V] {
	h, at := dies.MustStateOf(d)
	return &MapMut[K, V]{Map[K, V]{h: h, at: core.ChildPath(at, core.FieldStep(f.fd.Wire))}}
}
