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

// Package descriptor describes the types dies are of, and dies' values, as
// the dies themselves read them: each struct's fields by their wire names,
// with what shapes their dies and patches (list-map keys, atomicity), and
// what validates them (checks of markers, CEL rules). It is for packages
// beyond the dies' core that need the dies' own view of a type, such as a
// fake server's merge schema, or a CEL validator's structural schema.
package descriptor

import (
	"reflect"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
)

// Field describes a field of a struct: its wire name, Go type, kind, list-map
// keys, and the checks and rules of its markers.
type Field = core.FieldDesc

// Checks are the checks of a value's validation markers.
type Checks = core.Checks

// Gate gates checks by a stability level or a validation option.
type Gate = core.Gate

// Rule is a CEL rule of a value, of +kubebuilder:validation:XValidation.
type Rule = core.Rule

// The kinds of fields, as their dies have them.
const (
	// KindLeaf is a value set whole: a scalar, or an atomic list or map.
	KindLeaf = core.KindLeaf
	// KindStruct is a struct, granular or, Atomic, set whole.
	KindStruct = core.KindStruct
	// KindListMap is a list map, of its keys.
	KindListMap = core.KindListMap
	// KindMap is a granular map of string keys.
	KindMap = core.KindMap
)

// Fields returns the fields of a struct type, through pointers, by their
// wire names, an embedded struct's flattened as encoding/json flattens it.
func Fields(t reflect.Type) []*Field { return core.Describe(t).Fields }

// Rules returns the CEL rules of a struct type's values.
func Rules(t reflect.Type) []Rule { return core.Describe(t).Rules }

// Deref returns a type through pointers.
func Deref(t reflect.Type) reflect.Type { return core.Deref(t) }

// CustomJSON reports whether a type encodes itself, as metav1.Time does.
func CustomJSON(t reflect.Type) bool { return core.CustomJSON(t) }

// ValueType returns the Go type of a die's value, through pointers.
func ValueType(d base.Die) reflect.Type { return core.Deref(core.ValueTypeOf(d)) }

// IsRoot reports whether a die is a root, rather than within another.
func IsRoot(d base.Die) bool {
	_, at, ok := core.StateOf(d)
	return ok && len(core.Flat(at)) == 0
}

// Encode returns a die's value as it's sent, unstructured: with the fields
// present on the wire, of its own fields and those it doesn't know.
func Encode(d base.Die) (any, error) {
	h, at, ok := core.StateOf(d)
	if !ok {
		return nil, core.Errorf("descriptor: %T is not a die", d)
	}
	return h.EncodeAt(at)
}
