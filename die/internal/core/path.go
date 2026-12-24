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

package core

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

type stepKind uint8

const (
	stepField stepKind = iota
	stepKey
	stepMapKey
	// stepIndex is a list element by its index. It is resolved against the
	// list as it is, and never recorded in the overlay: a write through it
	// sets the whole list, as befits a list without keys.
	stepIndex
	// stepInline is a struct inlined in another, as an embedded struct
	// without a json name is: its fields are the other's, on the wire, so
	// the step is resolved where a path is used, and never recorded: a path
	// within it is the other's, and its whole value is the fields it has.
	stepInline
	// stepEach is every element of a list map, or every entry of a map. A
	// path through it isn't of one value, so nothing reads or writes there:
	// it is resolved to those it matches.
	stepEach
)

// Step is one element of a wire path: a field, a list-map element selected by
// its keys, or a map entry.
type Step struct {
	kind stepKind
	// exact is a list-map step of the element that has the key now, rather
	// than one that had it, and fresh one of an element that isn't the base's
	// with the key: see renames.go
	exact, fresh bool
	name         string
	keys         []string
	vals         []any
	// elem is the element type of a list-map step, whose keys may have
	// defaults
	elem reflect.Type
	// index is the index of a stepIndex
	index int
	// inline is the type of a stepInline's struct, and fieldIndex where it
	// is in the struct inlining it
	inline     reflect.Type
	fieldIndex []int
}

// InlineStep is the struct of a type that another inlines, as an embedded
// struct without a json name.
func InlineStep(enclosing, inlined reflect.Type) Step {
	e := Deref(enclosing)
	for i := range e.NumField() {
		f := e.Field(i)
		if f.Anonymous && Deref(f.Type) == inlined {
			return Step{kind: stepInline, name: f.Name, inline: inlined, fieldIndex: f.Index}
		}
	}
	panic(Errorf("die: %s doesn't inline %s", enclosing, inlined))
}

// flat returns a path without its inline steps, which are resolved where
// it's used, and the last step if it is one.
func (p Path) flat() (Path, *Step) {
	var last *Step
	if len(p) > 0 && p[len(p)-1].kind == stepInline {
		last = &p[len(p)-1]
	}
	inline := false
	for _, s := range p {
		inline = inline || s.kind == stepInline
	}
	if !inline {
		return p, nil
	}
	out := make(Path, 0, len(p))
	for _, s := range p {
		if s.kind != stepInline {
			out = append(out, s)
		}
	}
	return out, last
}

// Flat returns a path without its inline steps, as a write or the overlay
// knows it.
func Flat(p Path) Path {
	out, _ := p.flat()
	return out
}

func FieldStep(name string) Step { return Step{kind: stepField, name: name} }

func MapKeyStep(key string) Step { return Step{kind: stepMapKey, name: key} }

func IndexStep(i int) Step {
	if i < 0 {
		panic(Errorf("die: index %d is negative", i))
	}
	return Step{kind: stepIndex, index: i}
}

// keyStep selects a list-map element. Key values are converted to the
// element's field types and unset keys are defaulted, so that the same
// element always has the same id.
func KeyStep(elem reflect.Type, keys []string, vals []any) Step {
	if len(keys) != len(vals) {
		panic(Errorf("die: %s is keyed by %v, got %d values", elem, keys, len(vals)))
	}
	sd := Describe(elem)
	conv := make([]any, len(vals))
	for i, k := range keys {
		fd := sd.Field(k)
		conv[i] = fd.keyValue(reflect.ValueOf(vals[i]).Convert(fd.Typ)).Interface()
	}
	return Step{kind: stepKey, keys: keys, vals: conv, elem: elem}
}

// elemType returns the type of the list-map element a key step selects, which
// is any within an unstructured value.
func (s Step) elemType() reflect.Type {
	if s.elem == nil {
		return anyType
	}
	return s.elem
}

// EachStep is every element of a list map, or every entry of a map, which has
// no element type or keys.
func EachStep(elem reflect.Type, keys []string) Step {
	return Step{kind: stepEach, keys: keys, elem: elem}
}

// each returns the position of the first step of every element in a path, or
// -1.
func (p Path) each() int {
	for i := range p {
		if p[i].kind == stepEach {
			return i
		}
	}
	return -1
}

// OfEach reports whether a path passes through every element of a list map.
func OfEach(p Path) bool { return p.each() >= 0 }

// fixed returns the part of a path before its first step of every element, if
// it has one: the location of what the path's matches are all within.
func (p Path) fixed() Path {
	if k := p.each(); k >= 0 {
		return p[:k]
	}
	return p
}

// Covers reports whether p is at or below a location that q matches.
func Covers(q, p Path) bool {
	if len(q) > len(p) {
		return false
	}
	for i := range q {
		if q[i].kind != stepEach && q[i].id() != p[i].id() {
			return false
		}
	}
	return true
}

// One returns an error for a path through every element of a list map, which
// isn't of one location.
func One(p Path) error {
	if p.each() < 0 {
		return nil
	}
	return Errorf("die: %s is a location of every element, not of one: observe it with DieObserve, or range over the list's All", p)
}

// StepID identifies a step among those of the same location.
func StepID(s Step) string { return s.id() }

func (s Step) id() string {
	switch s.kind {
	case stepKey:
		b, _ := json.Marshal(s.vals)
		return "k" + string(b)
	case stepMapKey:
		return "m" + s.name
	case stepIndex:
		return "i" + strconv.Itoa(s.index)
	case stepInline:
		return "n" + s.name
	case stepEach:
		return "*"
	}
	return "f" + s.name
}

func (s Step) String() string {
	switch s.kind {
	case stepKey:
		parts := make([]string, len(s.keys))
		for i, k := range s.keys {
			parts[i] = fmt.Sprintf("%s=%v", k, s.vals[i])
		}
		return "[" + strings.Join(parts, ",") + "]"
	case stepMapKey:
		return "[" + strconv.Quote(s.name) + "]"
	case stepIndex:
		return "[" + strconv.Itoa(s.index) + "]"
	case stepInline:
		// an inlined struct is where it's inlined, on the wire
		return ""
	case stepEach:
		return "[*]"
	}
	return "." + s.name
}

// childPath, joinPath and firstIndex are what other packages do with paths;
// as methods, they'd be part of Path's API.
func ChildPath(p Path, s Step) Path { return p.child(s) }

func JoinPath(p, q Path) Path { return p.join(q) }

func FirstIndex(p Path) int { return p.indexed() }

// unstructuredKeyStep selects an element of an unstructured list by key.
func UnstructuredKeyStep(keys []string, vals []any) Step {
	return Step{kind: stepKey, keys: keys, vals: vals}
}

// DiePath returns the path, so that a [Path] is a [Located].
func (p Path) DiePath() Path { return p }

// Path is a location in an object's wire schema. Embedded structs are
// flattened, so paths match JSON, field sets and patches.
type Path []Step

// ParsePath parses a path of field steps, such as ".status".
func ParsePath(s string) Path {
	var p Path
	for name := range strings.SplitSeq(strings.TrimPrefix(s, "."), ".") {
		if name != "" {
			p = append(p, FieldStep(name))
		}
	}
	return p
}

func (p Path) String() string {
	// an inlined struct is where it's inlined, on the wire
	p, _ = p.flat()
	if len(p) == 0 {
		return "."
	}
	var sb strings.Builder
	for _, s := range p {
		sb.WriteString(s.String())
	}
	return sb.String()
}

func (p Path) child(s Step) Path {
	out := make(Path, len(p)+1)
	copy(out, p)
	out[len(p)] = s
	return out
}

func (p Path) join(q Path) Path {
	out := make(Path, 0, len(p)+len(q))
	return append(append(out, p...), q...)
}

// keyed reports whether a path passes through a list-map element by key.
func (p Path) keyed() bool {
	for _, s := range p {
		if s.kind == stepKey {
			return true
		}
	}
	return false
}

// unkeyed returns the location of the first list that a path has an element of
// by its key, or the path: another key may lead to the element.
func (p Path) unkeyed() Path {
	for i, s := range p {
		if s.kind == stepKey {
			return p[:i:i]
		}
	}
	return p
}

// indexed returns the position of the first index step in a path, or -1.
func (p Path) indexed() int {
	for i, s := range p {
		if s.kind == stepIndex {
			return i
		}
	}
	return -1
}
