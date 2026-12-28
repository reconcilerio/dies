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

// Package die has the types most code that uses dies names: dies, the
// locations within them, and the handles their accessors return. The rest is
// in packages by theme:
//
//   - base: the bases dies embed, and blanks
//   - fields: field handles, and the field tables generated dies declare
//   - lists: lists of dies, or of any objects, as Kubernetes lists are
//   - objects: the interface of object dies for generic code
//   - jigs: dies and unstructured objects held in the shape of other types
//   - unstructured: dies for objects with no Go type
//   - jsonpath: locations within dies found by JSONPath expressions
//   - validation: field errors at locations within dies, for [Validator]s
//   - codegen: what generated dies register, and the checks their tests run
//   - dietest: helpers for tests and fixtures
package die

//go:generate go test -count=1 -run=TestLibraryHandles reconciler.io/dies/v2/diegen -update

import (
	"k8s.io/apimachinery/pkg/runtime"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/fields"
	"reconciler.io/dies/v2/die/lists"
)

// Path is a location in an object's wire schema, such as
// .spec.template.spec.containers[name=app].
type Path = base.Path

// Die is a die of any type, for functions that take any die.
type Die = base.Die

// ImmutableDie is an immutable die of any type, for functions that take only
// immutable dies, such as a jig's Hold.
type ImmutableDie = base.ImmutableDie

// MutableDie is a mutable die of any type, for functions that take only
// mutable dies, such as a jig's HoldMut.
type MutableDie = base.MutableDie

// DieTyped is a die of any type with type metadata: a [Die] that is a
// runtime.Object.
type DieTyped = base.DieTyped

// DieOf carries an immutable die's types for generic code: its value type
// T, its own pointer type D, and its mutable counterpart's, M.
type DieOf[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]] = base.DieOf[T, D, M]

// DieMutOf carries a mutable die's types for generic code, as [DieOf] does an
// immutable die's.
type DieMutOf[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]] = base.DieMutOf[T, D, M]

// DieTypedOf carries an immutable typed die's types for generic code, as
// [DieOf] does a die's, with its type metadata's accessors.
type DieTypedOf[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]] interface {
	base.DieOf[T, D, M]
	DieTyped
	APIVersion() *StringValue
	Kind() *StringValue
}

// DieTypedMutOf carries a mutable typed die's types for generic code, as
// [DieMutOf] does a die's, with its type metadata's accessors.
type DieTypedMutOf[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]] interface {
	base.DieMutOf[T, D, M]
	DieTyped
	APIVersion() *StringValueMut
	Kind() *StringValueMut
}

// DieObject is an object die of any type: a [DieTyped] that is a
// metav1.Object.
type DieObject = base.DieObject

// DieObjectOf carries an immutable object die's types for generic code, as
// [DieTypedOf] does a typed die's, as a [DieObject]. It doesn't name
// the die of the object's metadata, which is generated for a version of
// apimachinery's meta/v1 and so isn't the die API's to choose: a package of
// dies for meta/v1, such as reconciler.io/dies/apis/v2/meta/v1, has an
// interface that adds its Metadata(). An unstructured die is a
// [DieObject], but not a DieObjectOf: its fields are reached through its
// nodes, not accessors.
type DieObjectOf[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]] interface {
	DieTypedOf[T, D, M]
	DieObject
}

// DieObjectMutOf carries a mutable object die's types for generic code, as
// [DieObjectOf] does an immutable one's.
type DieObjectMutOf[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]] interface {
	DieTypedMutOf[T, D, M]
	DieObject
}

// DieList is a list of any type, as the Kubernetes list interfaces see a
// list.
type DieList = lists.DieList

// DieListOf is a list of D items, for generic code.
type DieListOf[D runtime.Object] = lists.DieListOf[D]

// Located is anything that identifies a location within a root die: a [Path],
// a die or a handle.
type Located = base.Located

// LocatedAs is a location of a value of type X: a die for X, or a handle to
// a leaf of type X.
type LocatedAs[X any] = base.LocatedAs[X]

// Change is a change an observer observes, as immutable forms of its target,
// a die or a handle, before and after. See [ObserveMut] and [ObserveAt].
type Change[D any] = base.Change[D]

// Value is a handle to a leaf field of type V of an immutable die, for generic
// code: an accessor returns the type declared for its field's, such as
// *StringValue.
type Value[V any] = fields.Value[V]

// ValueMut is a handle to a leaf field of type V of a mutable die, which
// writes it, for generic code.
type ValueMut[V any] = fields.ValueMut[V]

// Optional is a handle to a leaf field held by pointer, of type V, of an
// immutable die, for generic code.
type Optional[V any] = fields.Optional[V]

// OptionalMut is a handle to a leaf field held by pointer, of type V, of a
// mutable die, which writes it, for generic code.
type OptionalMut[V any] = fields.OptionalMut[V]

// List is the handle of a list field of an immutable die, other than a list
// map, of E elements whose handles are ED, for generic code: an accessor
// returns the type declared for its field's, such as *StringItems.
type List[E, ED any] = fields.List[E, ED]

// ListMut is the handle of a list field of a mutable die, for generic code.
type ListMut[E, EDM any] = fields.ListMut[E, EDM]

// ListMap is the handle of a list-map field of an immutable die, of C
// elements with CD dies, keyed by K, for generic code: a die package names
// its own, such as ContainerDieListMap.
type ListMap[C, CD, K any] = fields.ListMap[C, CD, K]

// ListMapMut is the handle of a list-map field of a mutable die, of C
// elements with mutable CDM dies, keyed by K, for generic code. At returns a
// CEM, a CDM whose keys only read, such as ContainerDieElemMut, of
// ContainerDieMut.
type ListMapMut[C, CDM, CEM, K any] = fields.ListMapMut[C, CDM, CEM, K]

// Map is the handle of a map field of an immutable die, with K keys and V
// values, for generic code: an accessor returns the type declared for its
// field's, such as *StringMap.
type Map[K ~string, V any] = fields.Map[K, V]

// MapMut is the handle of a map field of a mutable die, for generic code.
type MapMut[K ~string, V any] = fields.MapMut[K, V]

// Error is a die's error. Functions that take content from elsewhere return
// one, for content that isn't the die's type's, as do functions that encode, whose Must
// forms panic with it instead. A mistake in the code, such as a write the
// die can't hold, panics with one.
type Error = base.Error

var (
	// ErrImmutable is the error of a write to an immutable die through an
	// interface it implements, such as metav1.Object's setters.
	ErrImmutable = base.ErrImmutable
	// ErrImmutableChild is the error of a write through a child of an
	// immutable die.
	ErrImmutableChild = base.ErrImmutableChild
	// ErrReadOnlyJig is the error of a write through a jig of an immutable
	// die.
	ErrReadOnlyJig = base.ErrReadOnlyJig
)
