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
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// source is what a view reads and writes: a typed die, or an unstructured
// object whose types are only known where a view describes them.
type source interface {
	// valueAt reads the value at a path as type t; a typed source may read
	// its own type when t is nil
	valueAt(p Path, t reflect.Type) (reflect.Value, error)
	has(p Path) (bool, error)
	// presence returns the presence of the value at a path, or nil; t and fd
	// are the view's type and field there, if any, for an untyped source to
	// know which of its fields they have
	presence(p Path, t reflect.Type, fd *FieldDesc) *pnode
	// write writes a node's value at a path, or the fields its type doesn't
	// have; t and fd are the view's type and field there, if any, for an
	// untyped source to know what an empty value is
	write(p Path, n *Onode, t reflect.Type, fd *FieldDesc) error
	Mutable() bool
	// typeAt is the source's own type at a path, or nil for an untyped source
	typeAt(p Path) reflect.Type
	// listKeys are the keys of the list at a path, nil for an atomic list. An
	// untyped source has no keys of its own and uses the view's.
	listKeys(p Path, view []string) []string
	// intent is the source's recorded intent, at paths within it
	intent() *Onode
	// find returns the paths a JSONPath expression matches, relative to a
	// path of the source
	find(at Path, expr string) ([]Path, error)
	// locations returns the locations a path of the source matches
	locations(p Path) ([]Path, error)
	String() string
}

// holderSource is a typed die.
type HolderSource struct{ H *Holder }

func (s HolderSource) find(at Path, expr string) ([]Path, error) {
	return ResolveJSONPath(s.H, at, expr)
}

func (s HolderSource) locations(p Path) ([]Path, error) { return s.H.Locations(p) }

func (s HolderSource) valueAt(p Path, t reflect.Type) (reflect.Value, error) {
	v, err := s.H.ValueAt(p)
	if err != nil || t == nil {
		return v, err
	}
	return adapt(v, t), nil
}

func (s HolderSource) has(p Path) (bool, error) { return s.H.Has(p) }

func (s HolderSource) presence(p Path, _ reflect.Type, _ *FieldDesc) *pnode { return s.H.presence(p) }

func (s HolderSource) write(p Path, n *Onode, _ reflect.Type, _ *FieldDesc) error {
	if n.Op == opNone {
		_, err := s.H.Write(nil, p, addExtra(n.Extra), true)
		return err
	}
	val := n.Val
	if n.Op == OpSet {
		val = adapt(val, s.typeAt(p))
	}
	_, err := s.H.Write(nil, p, SetOpWire(n.Op, val, n.Wire), n.Op != OpClear)
	return err
}

func (s HolderSource) Mutable() bool { return s.H.Mutable }

func (s HolderSource) typeAt(p Path) reflect.Type { return TypeAt(s.H.Base.Type(), p) }

func (s HolderSource) listKeys(p Path, _ []string) []string { return fieldAt(s.H.Base.Type(), p).Keys }

func (s HolderSource) intent() *Onode { return IntentOf(s.H) }

func (s HolderSource) String() string { return s.H.Base.Type().String() }

// unstructuredSource is an unstructured object. Reads convert the part a view
// describes to the view's types; writes change only the leaf written, so
// what the view's types don't describe, such as fields newer than they are,
// is kept. A view changes the object in place: it has no intent to record.
type UnstructuredSource struct{ Obj *unstructured.Unstructured }

func (u UnstructuredSource) String() string { return u.Obj.GroupVersionKind().String() }

func (u UnstructuredSource) Mutable() bool { return true }

func (u UnstructuredSource) intent() *Onode { return nil }

func (u UnstructuredSource) find(at Path, expr string) ([]Path, error) {
	return ResolveJSONPath(&Holder{Base: reflect.ValueOf(u.Obj.Object)}, at, expr)
}

func (u UnstructuredSource) typeAt(Path) reflect.Type { return nil }

func (u UnstructuredSource) listKeys(_ Path, view []string) []string { return view }

// locations returns p: a binding into an object with no types is by a parsed
// path, which has no steps of every element.
func (u UnstructuredSource) locations(p Path) ([]Path, error) { return []Path{p}, nil }

func (u UnstructuredSource) get(p Path) (any, bool, error) {
	var cur any = u.Obj.Object
	for _, s := range p {
		switch s.kind {
		case stepIndex:
			l, _ := cur.([]any)
			if s.index >= len(l) {
				return nil, false, nil
			}
			cur = l[s.index]
		case stepKey:
			l, _ := cur.([]any)
			i, err := FindElem(reflect.ValueOf(l), s)
			if err != nil || i < 0 {
				return nil, false, err
			}
			cur = l[i]
		default:
			m, _ := cur.(map[string]any)
			v, ok := m[s.name]
			if !ok {
				return nil, false, nil
			}
			cur = v
		}
	}
	return cur, true, nil
}

func (u UnstructuredSource) valueAt(p Path, t reflect.Type) (reflect.Value, error) {
	raw, ok, err := u.get(p)
	if err != nil {
		return reflect.Value{}, err
	}
	if !ok || raw == nil {
		if n := len(p); n > 0 && p[n-1].kind == stepKey && p[n-1].elem == t {
			return newElem(t, p[n-1]), nil
		}
		return reflect.Zero(t), nil
	}
	return fromUnstructured(raw, t)
}

func (u UnstructuredSource) has(p Path) (bool, error) {
	raw, ok, err := u.get(p)
	return ok && raw != nil, err
}

func (u UnstructuredSource) presence(p Path, t reflect.Type, fd *FieldDesc) *pnode {
	raw, ok, err := u.get(p)
	if err != nil || !ok {
		return nil
	}
	return presenceOf(raw, t, fd)
}

func (u UnstructuredSource) write(p Path, n *Onode, t reflect.Type, fd *FieldDesc) error {
	o, val := n.Op, n.Val
	if o == opNone {
		return eachExtra(n, func(s Step, v any) error {
			obj, err := update(u.Obj.Object, p.child(s), func(any) (any, bool) { return v, false })
			if err != nil {
				return err
			}
			u.Obj.Object = obj.(map[string]any)
			return nil
		})
	}
	if o == OpClear {
		has, err := u.has(p)
		if err != nil || !has {
			return err
		}
		obj, err := update(u.Obj.Object, p, func(any) (any, bool) { return nil, true })
		if err != nil {
			return err
		}
		u.Obj.Object = obj.(map[string]any)
		return nil
	}
	var leaf any
	switch o {
	case OpSet:
		var err error
		if leaf, err = unstructuredOf(val, n.Wire, t, fd); err != nil {
			return err
		}
	case OpEmpty:
		if t != nil && Deref(t).Kind() == reflect.Slice {
			leaf = []any{}
		} else {
			leaf = map[string]any{}
		}
	}
	obj, err := update(u.Obj.Object, p, func(any) (any, bool) { return leaf, false })
	if err != nil {
		return err
	}
	u.Obj.Object = obj.(map[string]any)
	return nil
}

// update returns cur with the value at p replaced by what fn returns for it,
// or removed. Objects, lists and list elements along the path are created as
// needed, with their key fields set.
func update(cur any, p Path, fn func(old any) (v any, remove bool)) (any, error) {
	s := p[0]
	if s.kind == stepIndex {
		l, _ := cur.([]any)
		if s.index >= len(l) {
			return nil, Errorf("die: %s is out of range", s)
		}
		if len(p) == 1 {
			v, remove := fn(l[s.index])
			if remove {
				return append(l[:s.index:s.index], l[s.index+1:]...), nil
			}
			l[s.index] = v
			return l, nil
		}
		var err error
		if l[s.index], err = update(l[s.index], p[1:], fn); err != nil {
			return nil, err
		}
		return l, nil
	}
	if s.kind == stepKey {
		l, _ := cur.([]any)
		i, last, count, err := findElems(reflect.ValueOf(l), s)
		if err != nil {
			return nil, err
		}
		if count > 1 {
			// what's written leaves one, as it does of a typed list
			l[i] = l[last]
			lv := reflect.ValueOf(&l).Elem()
			if err := keepElem(lv, s, i); err != nil {
				return nil, err
			}
		}
		if len(p) == 1 {
			var old any
			if i >= 0 {
				old = l[i]
			}
			v, remove := fn(old)
			switch {
			case remove && i >= 0:
				return append(l[:i:i], l[i+1:]...), nil
			case remove:
				return l, nil
			case i < 0:
				return append(l, v), nil
			}
			l[i] = v
			return l, nil
		}
		if i < 0 {
			l = append(l, keyedElement(s))
			i = len(l) - 1
		}
		if l[i], err = update(l[i], p[1:], fn); err != nil {
			return nil, err
		}
		return l, nil
	}
	m, _ := cur.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	if len(p) == 1 {
		v, remove := fn(m[s.name])
		if remove {
			delete(m, s.name)
		} else {
			m[s.name] = v
		}
		return m, nil
	}
	v, err := update(m[s.name], p[1:], fn)
	if err != nil {
		return nil, err
	}
	m[s.name] = v
	return m, nil
}

func matchesUnstructured(el any, s Step) (bool, error) {
	m, ok := el.(map[string]any)
	if !ok {
		return false, nil
	}
	sd := Describe(s.elem)
	for j, k := range s.keys {
		fd := sd.Field(k)
		v := reflect.Zero(fd.Typ)
		if raw, ok := m[k]; ok && raw != nil {
			var err error
			if v, err = fromUnstructured(raw, fd.Typ); err != nil {
				return false, err
			}
		}
		if fd.keyValue(v).Interface() != s.vals[j] {
			return false, nil
		}
	}
	return true, nil
}

func keyedElement(s Step) map[string]any {
	m := map[string]any{}
	for j, k := range s.keys {
		// keys are strings and numbers, which always convert
		v, err := ToUnstructured(reflect.ValueOf(s.vals[j]))
		if err != nil {
			panic(err)
		}
		m[k] = v
	}
	return m
}

func fromUnstructured(raw any, t reflect.Type) (reflect.Value, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return reflect.Value{}, Wrap(err)
	}
	v := reflect.New(t)
	if err := json.Unmarshal(b, v.Interface()); err != nil {
		return reflect.Value{}, Errorf("die: reading %s from an unstructured object: %w", t, err)
	}
	return v.Elem(), nil
}

// toUnstructured converts a value to the form unstructured objects hold:
// maps, lists, strings, booleans, int64 and float64.
func ToUnstructured(val reflect.Value) (any, error) {
	if !val.IsValid() {
		return nil, nil
	}
	b, err := json.Marshal(val.Interface())
	if err != nil {
		return nil, Wrap(err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, Wrap(err)
	}
	return normalize(out), nil
}

// presenceOf returns the presence of an unstructured value, read as a t, of the
// field fd if it is one's, or nil if it has none that t's values don't say.
func presenceOf(raw any, t reflect.Type, fd *FieldDesc) *pnode {
	if raw == nil || t == nil || !holdsStructs(t) {
		return nil
	}
	// numbers as a decode of the wire has them
	wire, err := toJSON(reflect.ValueOf(&raw).Elem())
	if err != nil {
		return nil
	}
	d := &wireDecoder{}
	if fd == nil {
		fd = &FieldDesc{Typ: t}
		if structured(t) {
			fd.Kind = KindStruct
		}
	}
	if w := d.wireOfField(fd, wire); d.err == nil {
		return w
	}
	return nil
}

// unstructuredOf is [ToUnstructured] of a t with a presence, of the field fd if
// it is one's.
func unstructuredOf(val reflect.Value, w *pnode, t reflect.Type, fd *FieldDesc) (any, error) {
	if w == nil || !val.IsValid() || t == nil || !holdsStructs(t) || nilable(val) && val.IsNil() {
		return ToUnstructured(val)
	}
	if fd == nil {
		fd = &FieldDesc{Typ: t}
		if structured(t) {
			fd.Kind = KindStruct
		}
	}
	v, err := encodeField(fd, val, nil, w)
	if err != nil {
		return nil, err
	}
	return normalize(v), nil
}

// eachExtra calls fn with each field of a node that its Go type doesn't have,
// in unstructured form.
func eachExtra(n *Onode, fn func(s Step, v any) error) error {
	for _, k := range slices.Sorted(maps.Keys(n.Extra)) {
		v, err := ToUnstructured(reflect.ValueOf(n.Extra[k]))
		if err != nil {
			return err
		}
		if err := fn(FieldStep(k), v); err != nil {
			return err
		}
	}
	return nil
}

func normalize(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			v[k] = normalize(e)
		}
	case []any:
		for i, e := range v {
			v[i] = normalize(e)
		}
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
		f, _ := v.Float64()
		return f
	}
	return v
}

// dieSource is an unstructured die. Unlike an unstructured object, it records
// what a view writes as intent, so patches carry it.
type DieSource struct{ H *Holder }

func (s DieSource) find(at Path, expr string) ([]Path, error) {
	return ResolveJSONPath(s.H, at, expr)
}

func (s DieSource) locations(p Path) ([]Path, error) { return s.H.Locations(p) }

func (s DieSource) valueAt(p Path, t reflect.Type) (reflect.Value, error) {
	v, err := s.H.ValueAt(p)
	if err != nil || t == nil {
		return v, err
	}
	if !v.IsValid() || (v.Kind() == reflect.Interface && v.IsNil()) {
		if n := len(p); n > 0 && p[n-1].kind == stepKey && p[n-1].elem == t {
			return newElem(t, p[n-1]), nil
		}
		return reflect.Zero(t), nil
	}
	return fromUnstructured(v.Interface(), t)
}

func (s DieSource) has(p Path) (bool, error) { return s.H.Has(p) }

func (s DieSource) presence(p Path, t reflect.Type, fd *FieldDesc) *pnode {
	v, err := s.H.ValueAt(p)
	if err != nil || !v.IsValid() || nilable(v) && v.IsNil() {
		return nil
	}
	return presenceOf(v.Interface(), t, fd)
}

func (s DieSource) write(p Path, n *Onode, t reflect.Type, fd *FieldDesc) error {
	o, val := n.Op, n.Val
	if o == opNone {
		return eachExtra(n, func(f Step, v any) error {
			_, err := s.H.Write(nil, p.child(f), SetOp(OpSet, reflect.ValueOf(v)), false)
			return err
		})
	}
	if o == OpSet && n.Wire != nil {
		v, err := unstructuredOf(val, n.Wire, t, fd)
		if err != nil {
			return err
		}
		val = reflect.ValueOf(v)
	}
	if o == OpEmpty {
		val = reflect.ValueOf(map[string]any{})
		if t != nil && Deref(t).Kind() == reflect.Slice {
			val = reflect.ValueOf([]any{})
		}
	}
	_, err := s.H.Write(nil, p, SetOp(o, val), false)
	return err
}

func (s DieSource) Mutable() bool { return s.H.Mutable }

func (s DieSource) intent() *Onode { return IntentOf(s.H) }

func (s DieSource) typeAt(Path) reflect.Type { return nil }

func (s DieSource) listKeys(_ Path, view []string) []string { return view }

func (s DieSource) String() string {
	gvk, _ := s.GVK()
	return gvk.String()
}

// GVK is the kind of the unstructured die.
func (s DieSource) GVK() (schema.GroupVersionKind, error) {
	apiVersion, err := GetAt[string](s.H, nil, Path{FieldStep("apiVersion")})
	if err != nil {
		return schema.GroupVersionKind{}, err
	}
	kind, err := GetAt[string](s.H, nil, Path{FieldStep("kind")})
	if err != nil {
		return schema.GroupVersionKind{}, err
	}
	return schema.FromAPIVersionAndKind(apiVersion, kind), nil
}

// unstructuredValue reports whether a type is an unstructured object.
func UnstructuredValue(t reflect.Type) bool {
	return t.Kind() == reflect.Map && t.Key().Kind() == reflect.String && t.Elem().Kind() == reflect.Interface
}
