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
	"maps"
	"reflect"
	"slices"
)

// Patches are fed as intent, the reverse of encoding them: what a patch says
// becomes intent over the base, so that releasing the same kind of patch
// again sends it back.
//
// An apply patch is a manager's opinion: each field present is set, null
// clears a field, [] and {} are an empty list or map, list-map elements are
// found by their keys, and an atomic struct is set whole.
//
// A merge patch, RFC 7386, is a change to the base: null clears a field,
// objects and maps are merged field by field, and anything else, lists
// included, is set whole.
//
// {} says that an object is there, and nothing of what is in it: what the base
// has is kept. A merge patch merges into a value whose type the overlay sets
// whole, such as an atomic map, by its JSON.
//
// Fields a typed die's type doesn't have aren't fed, but for those within a
// value set whole, which would be lost from it. An unstructured die follows
// its mold, if it has one; without, objects merge field by field and lists are
// set whole.

// PatchKind is the kind of patch to feed.
type PatchKind int

const (
	ApplyPatch PatchKind = iota
	MergePatch
)

// FeedPatch replaces the intent of a root die with what a patch, decoded as
// unstructured JSON, says over its base. It returns the holder written, as
// Replace does.
func FeedPatch(h *Holder, kind PatchKind, patch map[string]any) (*Holder, error) {
	f := &patchFeeder{kind: kind, base: &Holder{Base: h.Base, Wire: h.Wire}}
	n := f.intent(h.Base.Type(), patch, nil, h.Schema)
	if f.err != nil {
		return nil, f.err
	}
	// {} says nothing of the root, which is there
	n.Present = false
	return h.Replace(nil, n)
}

// patchFeeder builds the intent a patch says over a base, and records the
// first value it can't convert, such as a string where the type has a number.
type patchFeeder struct {
	kind PatchKind
	base *Holder
	err  error
}

func (f *patchFeeder) fail(err error) {
	if err != nil && f.err == nil {
		f.err = err
	}
}

// leaf is the intent that sets a value as it is.
func (f *patchFeeder) leaf(t reflect.Type, raw any) *Onode {
	n, err := setLeaf(t, raw)
	f.fail(err)
	return n
}

// whole is the intent that sets the field at p whole.
func (f *patchFeeder) whole(fd *FieldDesc, raw any, p Path) *Onode {
	merged, present := f.merged(fd.Typ, raw, p)
	if present {
		return presentNode()
	}
	n, err := setField(fd, merged)
	f.fail(err)
	return n
}

// merged returns what to set the value at p to, a t that is set whole, for a
// patch's value: that, but of a merge patch's object, merged into what the base
// has there. It reports whether the value is only to be present.
func (f *patchFeeder) merged(t reflect.Type, raw any, p Path) (any, bool) {
	m, ok := raw.(map[string]any)
	if !ok || f.kind != MergePatch {
		return raw, false
	}
	if len(m) == 0 && Deref(t).Kind() == reflect.Map {
		return nil, true
	}
	var cur any
	has, err := f.base.Has(p)
	if err == nil && has {
		cur, err = f.base.EncodeAt(p)
	}
	f.fail(err)
	return mergeInto(cur, m), false
}

// mergeInto returns a value with an object of a merge patch merged into it, as
// RFC 7386 says: into an empty object where the value isn't one.
func mergeInto(cur any, patch map[string]any) any {
	out := map[string]any{}
	if m, ok := cur.(map[string]any); ok {
		maps.Copy(out, m)
	}
	for k, v := range patch {
		switch v := v.(type) {
		case nil:
			delete(out, k)
		case map[string]any:
			out[k] = mergeInto(out[k], v)
		default:
			out[k] = v
		}
	}
	return out
}

// there says that an object is there, where nothing it sets does: for {}, or for
// one with only nulls.
func there(n *Onode) *Onode {
	n.Present = !creates(n)
	return n
}

func clearNode() *Onode { return SetOp(OpClear, reflect.Value{})(&Onode{}) }
func emptyNode() *Onode { return SetOp(OpEmpty, reflect.Value{})(&Onode{}) }

// intent is the intent a patch's value says for the value at p, of type t,
// with the unstructured schema sc, if any.
func (f *patchFeeder) intent(t reflect.Type, raw any, p Path, sc *Schema) *Onode {
	if raw == nil {
		return clearNode()
	}
	// an unstructured die's object, or a value within it
	if t := Deref(t); t.Kind() == reflect.Interface || t == reflect.TypeFor[map[string]any]() {
		cur, err := f.base.below(p)
		f.fail(err)
		return f.unstructured(raw, cur, sc)
	}
	m, ok := raw.(map[string]any)
	if !ok || !structured(t) {
		v, present := f.merged(t, raw, p)
		if present {
			return presentNode()
		}
		return f.leaf(t, v)
	}
	n := &Onode{}
	sd := Describe(Deref(t))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		fd, ok := sd.byWire[k]
		if !ok {
			continue
		}
		s := FieldStep(k)
		n.setKid(s, f.field(fd, m[k], p.child(s)))
	}
	return there(n)
}

func (f *patchFeeder) field(fd *FieldDesc, raw any, p Path) *Onode {
	if raw == nil {
		return clearNode()
	}
	switch fd.Kind {
	case KindStruct:
		if f.kind == ApplyPatch && fd.Atomic {
			// an apply sends an atomic struct whole
			return f.whole(fd, raw, p)
		}
		return f.intent(fd.Typ, raw, p, nil)
	case KindListMap:
		list, ok := raw.([]any)
		if !ok || f.kind == MergePatch {
			// a merge patch replaces a list
			return f.whole(fd, raw, p)
		}
		if len(list) == 0 {
			return emptyNode()
		}
		elem := Deref(fd.Typ).Elem()
		sd := Describe(elem)
		n := &Onode{}
		for _, e := range list {
			m, _ := e.(map[string]any)
			vals := make([]any, len(fd.Keys))
			for i, k := range fd.Keys {
				kv := reflect.Zero(sd.Field(k).Typ)
				if v, ok := m[k]; ok && v != nil {
					var err error
					if kv, err = fromUnstructured(v, kv.Type()); err != nil {
						f.fail(err)
						return n
					}
				}
				vals[i] = kv.Interface()
			}
			s := KeyStep(elem, fd.Keys, vals)
			en := f.intent(elem, e, p.child(s), nil)
			keyed(en, fd.Keys, vals)
			n.setKid(s, en)
		}
		return n
	case KindMap:
		m, ok := raw.(map[string]any)
		if !ok {
			return f.leaf(fd.Typ, raw)
		}
		if len(m) == 0 && f.kind == ApplyPatch {
			return emptyNode()
		}
		elem := Deref(fd.Typ).Elem()
		n := &Onode{}
		for _, k := range slices.Sorted(maps.Keys(m)) {
			s := MapKeyStep(k)
			n.setKid(s, f.intent(elem, m[k], p.child(s), nil))
		}
		return there(n)
	}
	if list, ok := raw.([]any); ok && len(list) == 0 && f.kind == ApplyPatch {
		return emptyNode()
	}
	return f.whole(fd, raw, p)
}

// unstructured is the intent for an unstructured value over cur, what the base
// has there, which follows its schema where it has one.
func (f *patchFeeder) unstructured(raw any, cur reflect.Value, sc *Schema) *Onode {
	for cur.IsValid() && cur.Kind() == reflect.Interface {
		cur = cur.Elem()
	}
	set := func(o Op, v any) *Onode { return SetOp(o, reflect.ValueOf(v))(&Onode{}) }
	if sc.atomic() && f.kind == ApplyPatch {
		return f.leaf(reflect.TypeFor[any](), raw)
	}
	switch v := raw.(type) {
	case map[string]any:
		if cur.IsValid() && cur.Kind() != reflect.Map {
			// it replaces a value of another kind
			if f.kind == MergePatch {
				return set(OpSet, mergeInto(nil, v))
			}
			return set(OpSet, v)
		}
		if len(v) == 0 && f.kind == ApplyPatch && sc != nil && sc.Kind == SchemaMap {
			return set(OpEmpty, map[string]any{})
		}
		n := &Onode{}
		object := sc != nil && sc.Kind == SchemaObject
		for _, k := range slices.Sorted(maps.Keys(v)) {
			ksc := sc.elem()
			if object {
				ksc = sc.field(k)
			}
			var kcur reflect.Value
			if cur.IsValid() {
				kcur = cur.MapIndex(reflect.ValueOf(k))
			}
			n.setKid(FieldStep(k), f.unstructured(v[k], kcur, ksc))
		}
		return there(n)
	case []any:
		if f.kind == ApplyPatch && len(v) == 0 {
			return set(OpEmpty, []any{})
		}
		if f.kind == MergePatch || sc == nil || sc.Kind != SchemaListMap || cur.IsValid() && cur.Kind() != reflect.Slice {
			// without a list map's keys, a list is set whole
			return f.leaf(reflect.TypeFor[any](), raw)
		}
		n := &Onode{}
		for _, e := range v {
			m, _ := e.(map[string]any)
			vals := make([]any, len(sc.Keys))
			for i, k := range sc.Keys {
				vals[i] = m[k]
			}
			s := UnstructuredKeyStep(sc.Keys, vals)
			var ecur reflect.Value
			if cur.IsValid() {
				i, err := FindElem(cur, s)
				f.fail(err)
				if i >= 0 {
					ecur = cur.Index(i)
				}
			}
			en := f.unstructured(e, ecur, sc.elem())
			keyed(en, sc.Keys, vals)
			n.setKid(s, en)
		}
		return n
	case nil:
		return clearNode()
	}
	return f.leaf(reflect.TypeFor[any](), raw)
}

// keyed sets an element's keys, so that it exists however few of its other
// fields are set.
func keyed(n *Onode, keys []string, vals []any) {
	for i, k := range keys {
		if vals[i] != nil && n.kid(FieldStep(k)) == nil {
			n.setKid(FieldStep(k), SetOp(OpSet, reflect.ValueOf(vals[i]))(&Onode{}))
		}
	}
}
