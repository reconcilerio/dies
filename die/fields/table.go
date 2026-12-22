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
	"reflect"
	"sync"

	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"
)

// Table is a die's field table, which generated dies declare as a package
// variable of constant data, of names, nil pointers for types, and functions
// that capture nothing: the linker lays it out statically, so that a die
// package compiles no code for its tables, and does no work at init. The
// table is checked against the schema as it is built, on first use, so a
// mismatch fails then.
type Table struct {
	// Of is a nil pointer to the die's value.
	Of any
	// Annotated is the package's annotations, for the table to be initialized
	// after them, if it has any.
	Annotated *bool
	Fields    []Decl

	once  sync.Once
	built []field
}

// Kind is the kind of a field: what its accessor returns.
type Kind uint8

const (
	Leaf    Kind = iota // a [Value] or [Optional]
	Struct              // a die
	Inline              // a die, of a struct the die's value inlines
	Items               // a [List]
	KeyedBy             // a [ListMap]
	Entries             // a [Map]
)

// Decl declares a field of a die, by its name on the wire.
type Decl struct {
	Wire string
	Kind Kind
	// Type is a nil pointer to the type of a leaf, of a list's elements, or of
	// a map, as map[K]V.
	Type any
	// Die and DieMut are the nil dies of a struct, or of a list's elements, if
	// they have them.
	Die, DieMut any
	// Key is a list map's func(K) []any, which returns the key values in the
	// order of the field's keys, and KeyOf its func(C) K, which returns an
	// element's key.
	Key, KeyOf any
}

// field is a field of a built table.
type field struct {
	*Decl
	fd   *core.FieldDesc
	step core.Step
}

// Build builds the table, the first time.
func (t *Table) Build() { t.once.Do(t.build) }

func (t *Table) at(i int) *field {
	t.once.Do(t.build)
	return &t.built[i]
}

func (t *Table) build() {
	of := reflect.TypeOf(t.Of).Elem()
	built := make([]field, len(t.Fields))
	for i := range t.Fields {
		d := &t.Fields[i]
		f := &built[i]
		f.Decl = d
		if d.Kind == Inline {
			f.step = core.InlineStep(of, dieValueType(d.Die))
			continue
		}
		fd := core.Describe(of).Field(d.Wire)
		core.Manage(of, fd)
		f.fd, f.step = fd, core.FieldStep(fd.Wire)
		mismatch := func(want any) {
			panic(core.Errorf("die: field %q of %s is %s, not %s", d.Wire, of, fd.Typ, want))
		}
		switch d.Kind {
		case Leaf:
			if want := reflect.TypeOf(d.Type).Elem(); fd.Typ != want {
				mismatch(want)
			}
		case Struct:
			if want := dieValueType(d.Die); core.Deref(fd.Typ) != want {
				mismatch(want)
			}
		case Items, KeyedBy:
			// the list may be a named type, such as ValidationRules []ValidationRule
			if want := reflect.TypeOf(d.Type).Elem(); fd.Typ.Kind() != reflect.Slice || fd.Typ.Elem() != want {
				mismatch("a list of " + want.String())
			}
			if d.Kind == KeyedBy && fd.Kind != core.KindListMap {
				mismatch("a list map")
			}
		case Entries:
			if want := reflect.TypeOf(d.Type).Elem(); fd.Kind != core.KindMap || fd.Typ.Key() != want.Key() || fd.Typ.Elem() != want.Elem() {
				mismatch("a map of " + want.Elem().String())
			}
		}
		if d.Die != nil {
			fd.Dies = childDies(reflect.TypeOf(d.Die).Elem(), reflect.TypeOf(d.DieMut).Elem())
		}
	}
	t.built = built
}

// dieValueType returns the value type of a die.
func dieValueType(d any) reflect.Type {
	return core.ValueTypeOf(reflect.New(reflect.TypeOf(d).Elem()).Interface())
}

// childDies makes the die of a field's struct, or of its list's element, as
// its accessor would, for code that walks dies by their fields, such as
// validation.
func childDies(d, m reflect.Type) func(h *core.Holder, at core.Path, mutable bool) any {
	return func(h *core.Holder, at core.Path, mutable bool) any {
		if mutable {
			return dies.New(m, h, at)
		}
		return dies.New(d, h, at)
	}
}
