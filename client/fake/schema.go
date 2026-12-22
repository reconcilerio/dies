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

package fake

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	smdschema "sigs.k8s.io/structured-merge-diff/v7/schema"
	"sigs.k8s.io/structured-merge-diff/v7/typed"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/descriptor"
	"reconciler.io/dies/v2/die/schemes"
)

// dieTypes converts objects of the kinds with Go types to and from their
// structured types for the field manager, as their dies describe them, so
// that a kind without a schema of Kubernetes', such as a custom resource
// with dies, merges by its structure, as its server would by its CRD's
// schema: a struct field by field, a list map by its keys, and a map entry
// by entry; an atomic struct, list or map, and a value of custom JSON, as a
// whole. A struct's fields its Go type doesn't have, which its dies keep,
// merge as values deduced from the object do.
type dieTypes struct {
	scheme *schemes.Composite

	mu    sync.Mutex
	types map[schema.GroupVersionKind]*typed.ParseableType
}

func (c *dieTypes) ObjectToTyped(obj runtime.Object, opts ...typed.ValidationOptions) (*typed.TypedValue, error) {
	gvk := obj.GetObjectKind().GroupVersionKind()
	pt, err := c.typeOf(gvk)
	if err != nil {
		return nil, err
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return nil, fmt.Errorf("fake: converting a %T: only unstructured objects are held", obj)
	}
	return pt.FromUnstructured(u.Object, opts...)
}

func (c *dieTypes) TypedToObject(tv *typed.TypedValue) (runtime.Object, error) {
	content, ok := tv.AsValue().Unstructured().(map[string]any)
	if !ok {
		return nil, fmt.Errorf("fake: converting a %T to an object", tv.AsValue().Unstructured())
	}
	return &unstructured.Unstructured{Object: content}, nil
}

// typeOf returns the structured type of a kind, as its Go type's dies
// describe it, or an error for a kind without a Go type.
func (c *dieTypes) typeOf(gvk schema.GroupVersionKind) (*typed.ParseableType, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if pt, ok := c.types[gvk]; ok {
		if pt == nil {
			return nil, fmt.Errorf("fake: %s has no Go type", gvk)
		}
		return pt, nil
	}
	t, ok := c.goType(gvk)
	if !ok {
		c.types[gvk] = nil
		return nil, fmt.Errorf("fake: %s has no Go type", gvk)
	}
	b := &schemaBuilder{named: map[reflect.Type]string{}}
	root := b.name(t)
	parser := &typed.Parser{Schema: smdschema.Schema{Types: append(untypedTypes(), b.types...)}}
	pt := parser.Type(root)
	c.types[gvk] = &pt
	return &pt, nil
}

// goType returns a kind's Go type: its registered type, or the type of its
// dies' values.
func (c *dieTypes) goType(gvk schema.GroupVersionKind) (reflect.Type, bool) {
	if t, ok := c.scheme.TypeOf(gvk, schemes.Types); ok && t.Kind() == reflect.Struct {
		return t, true
	}
	if t, ok := c.scheme.TypeOf(gvk, schemes.Dies); ok {
		if d, ok := reflect.New(t).Interface().(base.Die); ok {
			if vt := base.RootType(d); vt.Kind() == reflect.Struct {
				return vt, true
			}
		}
	}
	return nil, false
}

const (
	untypedAtomic  = "__untyped_atomic_"
	untypedDeduced = "__untyped_deduced_"
)

// untypedTypes are the types of values of any shape: atomic, replaced whole,
// or deduced from the value, as structured-merge-diff deduces them.
func untypedTypes() []smdschema.TypeDef {
	atomic, deduced := untypedAtomic, untypedDeduced
	untyped := smdschema.Untyped
	return []smdschema.TypeDef{
		{Name: untypedAtomic, Atom: smdschema.Atom{
			Scalar: &untyped,
			List:   &smdschema.List{ElementType: smdschema.TypeRef{NamedType: &atomic}, ElementRelationship: smdschema.Atomic},
			Map:    &smdschema.Map{ElementType: smdschema.TypeRef{NamedType: &atomic}, ElementRelationship: smdschema.Atomic},
		}},
		{Name: untypedDeduced, Atom: smdschema.Atom{
			Scalar: &untyped,
			List:   &smdschema.List{ElementType: smdschema.TypeRef{NamedType: &atomic}, ElementRelationship: smdschema.Atomic},
			Map:    &smdschema.Map{ElementType: smdschema.TypeRef{NamedType: &deduced}, ElementRelationship: smdschema.Separable},
		}},
	}
}

// schemaBuilder builds the structured types of Go types, as their dies
// describe them.
type schemaBuilder struct {
	types []smdschema.TypeDef
	named map[reflect.Type]string
}

// name returns the name of a struct type's structured type, granular,
// building it the first time.
func (b *schemaBuilder) name(t reflect.Type) string {
	if n, ok := b.named[t]; ok {
		return n
	}
	n := t.PkgPath() + "." + t.Name()
	if t.Name() == "" {
		n = fmt.Sprintf("struct-%d", len(b.named))
	}
	b.named[t] = n
	i := len(b.types)
	b.types = append(b.types, smdschema.TypeDef{Name: n})
	b.types[i].Atom = b.structAtom(t, smdschema.Separable)
	return n
}

// atomicName returns the name of a struct type's structured type, atomic.
func (b *schemaBuilder) atomicName(t reflect.Type) string {
	key := reflect.PointerTo(t) // a key no struct type has
	if n, ok := b.named[key]; ok {
		return n
	}
	n := b.name(t) + "/atomic"
	b.named[key] = n
	i := len(b.types)
	b.types = append(b.types, smdschema.TypeDef{Name: n})
	b.types[i].Atom = b.structAtom(t, smdschema.Atomic)
	return n
}

func (b *schemaBuilder) structAtom(t reflect.Type, rel smdschema.ElementRelationship) smdschema.Atom {
	deduced := untypedDeduced
	m := &smdschema.Map{ElementType: smdschema.TypeRef{NamedType: &deduced}, ElementRelationship: rel}
	for _, fd := range descriptor.Fields(t) {
		m.Fields = append(m.Fields, smdschema.StructField{Name: fd.Wire, Type: b.field(fd)})
	}
	return smdschema.Atom{Map: m}
}

// field returns the structured type of a struct's field.
func (b *schemaBuilder) field(fd *descriptor.Field) smdschema.TypeRef {
	switch fd.Kind {
	case descriptor.KindStruct:
		st := descriptor.Deref(fd.Typ)
		if fd.Atomic {
			return named(b.atomicName(st))
		}
		return named(b.name(st))
	case descriptor.KindListMap:
		return smdschema.TypeRef{Inlined: smdschema.Atom{List: &smdschema.List{
			ElementType:         b.value(fd.Typ.Elem()),
			ElementRelationship: smdschema.Associative,
			Keys:                fd.Keys,
		}}}
	case descriptor.KindMap:
		return smdschema.TypeRef{Inlined: smdschema.Atom{Map: &smdschema.Map{
			ElementType:         b.value(fd.Typ.Elem()),
			ElementRelationship: smdschema.Separable,
		}}}
	}
	return b.leaf(fd.Typ)
}

// value returns the structured type of a value that isn't a field, such as a
// list's element or a map's value: a struct granular, as its dies are.
func (b *schemaBuilder) value(t reflect.Type) smdschema.TypeRef {
	if s := descriptor.Deref(t); s.Kind() == reflect.Struct && !customJSON(s) {
		return named(b.name(s))
	}
	return b.leaf(t)
}

// leaf returns the structured type of a value replaced whole: a scalar, or
// an atomic list or map.
func (b *schemaBuilder) leaf(t reflect.Type) smdschema.TypeRef {
	t = descriptor.Deref(t)
	if customJSON(t) {
		return named(untypedAtomic)
	}
	scalar := func(s smdschema.Scalar) smdschema.TypeRef {
		return smdschema.TypeRef{Inlined: smdschema.Atom{Scalar: &s}}
	}
	switch t.Kind() {
	case reflect.String:
		return scalar(smdschema.String)
	case reflect.Bool:
		return scalar(smdschema.Boolean)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return scalar(smdschema.Numeric)
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			// bytes are a base64 string
			return scalar(smdschema.String)
		}
		return smdschema.TypeRef{Inlined: smdschema.Atom{List: &smdschema.List{ElementType: b.value(t.Elem()), ElementRelationship: smdschema.Atomic}}}
	case reflect.Map:
		return smdschema.TypeRef{Inlined: smdschema.Atom{Map: &smdschema.Map{ElementType: b.value(t.Elem()), ElementRelationship: smdschema.Atomic}}}
	case reflect.Struct:
		return named(b.atomicName(t))
	}
	return named(untypedAtomic)
}

func named(n string) smdschema.TypeRef { return smdschema.TypeRef{NamedType: &n} }

var jsonMarshaler = reflect.TypeFor[json.Marshaler]()

// customJSON reports whether a type encodes itself, as a Quantity or a Time
// does, so its structure is its encoding's, not its fields'.
func customJSON(t reflect.Type) bool {
	return t.Implements(jsonMarshaler) || reflect.PointerTo(t).Implements(jsonMarshaler)
}
