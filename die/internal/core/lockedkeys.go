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

// An element of a list map is found by its key, so the key is part of the path
// to it, and a write through the path can't change it: another key is another
// element. To change one, the element is removed, changed, and set: see
// [Holder.Take] and [Holder.Put]. An element found by its index has no key in
// its path, so a write through it may change any field.

// keyed returns the write that fn makes at a path, or an error if it would
// change a key in the path. An element written whole, of a value that leaves
// out a key, has the one it's found by.
func (h *Holder) keyed(full Path, fn func(*Onode) *Onode) (func(*Onode) *Onode, error) {
	if !full.keyed() {
		return fn, nil
	}
	if err := h.unkeyedStep(full); err != nil {
		return nil, err
	}
	if h.View == nil && TypeAt(h.Base.Type(), full).Kind() == reflect.Interface {
		// a path that what's there doesn't have is the first thing wrong
		h.checkShape(full)
	}
	if !h.mayWriteKey(full) {
		return fn, nil
	}
	n := fn(&Onode{})
	val, w, err := h.withKeys(full, n)
	if err != nil {
		return nil, err
	}
	if !val.IsValid() {
		return fn, nil
	}
	return SetOpWire(OpSet, val, w), nil
}

// mayWriteKey reports whether a write at a path could be of a key in the path,
// as most aren't: it's of a whole element, or a field that finds one.
func (h *Holder) mayWriteKey(full Path) bool {
	for j, s := range full {
		if s.kind != stepKey {
			continue
		}
		if j == len(full)-1 || slices.Contains(s.keys, full[j+1].name) {
			return true
		}
		if s.elem == nil && h.Schema != nil {
			if sc := h.Schema.At(full[:j]); sc != nil && sc.Defaults[full[j+1].name] != nil {
				return true
			}
		}
	}
	return false
}

// withKeys checks a write at a path, as [Holder.keyed] does. If the write is of
// a whole element that leaves out a key, it returns the element with it, and
// its presence, or otherwise an invalid value.
func (h *Holder) withKeys(full Path, n *Onode) (reflect.Value, *pnode, error) {
	none := reflect.Value{}
	for j, s := range full {
		if s.kind != stepKey {
			continue
		}
		keys := h.keysOf(full[:j], s)
		rest := full[j+1:]
		if len(rest) > 0 {
			k, ok := keys[rest[0].name]
			if rest[0].kind != stepField || !ok || n.Op == opNone && len(n.Order) == 0 {
				continue
			}
			if len(rest) > 1 || !k.is(TypeAt(h.Base.Type(), full[:j+1]), n.Val) {
				return none, nil, lockedErr(full[:j+1], rest[0].name)
			}
			continue
		}
		t := TypeAt(h.Base.Type(), full)
		if n.removes() {
			return none, nil, nil
		}
		if n.Op == opNone {
			// intent within it, as of an apply configuration
			for _, id := range n.Order {
				st := n.Steps[id]
				if k, ok := keys[st.name]; ok && st.kind == stepField && !k.is(t, n.Kids[id].Val) {
					return none, nil, lockedErr(full, st.name)
				}
			}
			return none, nil, nil
		}
		return fillKeys(full, t, n, keys)
	}
	return none, nil, nil
}

// fillKeys returns the element that n writes whole at a path, a t, with the keys
// it leaves out, and its presence, or an invalid value if it has them all.
func fillKeys(full Path, t reflect.Type, n *Onode, keys map[string]lockedKey) (reflect.Value, *pnode, error) {
	none := reflect.Value{}
	v, w, filled := n.Val, n.Wire, false
	for v.IsValid() && (v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer) {
		v = v.Elem()
	}
	dynamic := Deref(t).Kind() == reflect.Interface
	switch {
	case v.IsValid() && dynamic:
		u, err := ToUnstructured(v)
		if err != nil {
			return none, nil, err
		}
		m, ok := u.(map[string]any)
		if !ok {
			return none, nil, Errorf("die: %s is found by its key, so it must be an object, not %s", full, aKind(reflect.ValueOf(u)))
		}
		v = reflect.ValueOf(m)
	case !v.IsValid() && dynamic:
		v = reflect.ValueOf(map[string]any{})
	case !v.IsValid():
		v = reflect.Zero(Deref(t))
	}
	for _, name := range slices.Sorted(maps.Keys(keys)) {
		k, fv := keys[name], fieldOf(v, name)
		if k.is(t, fv) {
			continue
		}
		for fv.IsValid() && fv.Kind() == reflect.Interface {
			fv = fv.Elem()
		}
		if fv.IsValid() && !fv.IsZero() || k.byDefault {
			return none, nil, lockedErr(full, name)
		}
		if !filled {
			filled = true
			if dynamic {
				v = reflect.ValueOf(maps.Clone(v.Interface().(map[string]any)))
			} else {
				c := reflect.New(v.Type()).Elem()
				c.Set(v)
				v = c
			}
			if w != nil {
				w = w.clone()
			}
		}
		if dynamic {
			u, err := ToUnstructured(reflect.ValueOf(k.val))
			if err != nil {
				return none, nil, err
			}
			v.SetMapIndex(reflect.ValueOf(name), reflect.ValueOf(u))
		} else {
			v.FieldByIndex(Describe(v.Type()).Field(name).index).Set(reflect.ValueOf(k.val))
		}
		if w != nil {
			w.setKid(FieldStep(name), &pnode{})
		}
	}
	if !filled {
		return none, nil, nil
	}
	if t.Kind() == reflect.Pointer {
		p := reflect.New(v.Type())
		p.Elem().Set(v)
		v = p
	}
	return v, w, nil
}

// lockedKey is the value of a key that an element is found by.
type lockedKey struct {
	val  any
	elem reflect.Type
	name string
	// byDefault is a key that the path leaves to its default, of a mold's list
	byDefault bool
}

// keysOf returns the keys that a step finds an element of the list at a path
// by, by name: of a mold's list map, all of the list's.
func (h *Holder) keysOf(list Path, s Step) map[string]lockedKey {
	keys := make(map[string]lockedKey, len(s.keys))
	for i, k := range s.keys {
		keys[k] = lockedKey{val: s.vals[i], elem: s.elem, name: k}
	}
	if sc := h.Schema.At(list); s.elem == nil && sc != nil && sc.Kind == SchemaListMap {
		for k, v := range sc.Defaults {
			if _, ok := keys[k]; !ok {
				keys[k] = lockedKey{val: v, name: k, byDefault: true}
			}
		}
	}
	return keys
}

// is reports whether a value of the key's field, of an element of type t, is
// the key's: an absent one is the field's zero value, or default.
func (k lockedKey) is(t reflect.Type, v reflect.Value) bool {
	for v.IsValid() && v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	if t = Deref(t); t.Kind() == reflect.Struct {
		fd := Describe(t).Field(k.name)
		if !v.IsValid() {
			v = reflect.Zero(fd.Typ)
		}
		if v.Type() != fd.Typ {
			var err error
			if v, err = fromUnstructured(v.Interface(), fd.Typ); err != nil {
				return false
			}
		}
		return fd.keyValue(v).Interface() == k.val
	}
	m := map[string]any{}
	if v.IsValid() {
		u, err := ToUnstructured(v)
		if err != nil {
			return false
		}
		m[k.name] = u
	} else if k.byDefault {
		return true
	}
	ok, err := matchesDynamic(m, Step{kind: stepKey, keys: []string{k.name}, vals: []any{k.val}, elem: k.elem})
	return ok && err == nil
}

// unkeyedStep returns an error if a path finds an element of a mold's list map
// without giving all its keys, but for those with a default: a write there
// would make an element the server can't identify.
func (h *Holder) unkeyedStep(full Path) error {
	if h.Schema == nil {
		return nil
	}
	for j, s := range full {
		if s.kind != stepKey || s.elem != nil {
			continue
		}
		sc := h.Schema.At(full[:j])
		if sc == nil || sc.Kind != SchemaListMap {
			continue
		}
		for _, k := range sc.Keys {
			if _, ok := sc.Defaults[k]; !ok && !slices.Contains(s.keys, k) {
				return Errorf("die: %s has no element %s, and the list is keyed by %v: to add one, give its %s", full[:j], s, sc.Keys, k)
			}
		}
	}
	return nil
}

func lockedErr(elem Path, key string) error {
	if elem[len(elem)-1].elem == nil {
		return Errorf("die: %s is found by its %s, so writing through it can't change it: find the element by its index, or clear it and set another", elem, key)
	}
	return Errorf("die: %s is found by its %s, so writing through it can't change it: remove the element from the list, change it, and set it", elem, key)
}

// WithKeys returns a value to be written at a path, as [Holder.keyed] writes it.
func (h *Holder) WithKeys(at Path, v reflect.Value) (reflect.Value, error) {
	fn, err := h.keyed(Flat(at), SetOp(OpSet, v))
	if err != nil {
		return v, err
	}
	return fn(&Onode{}).Val, nil
}

// canonicalKey returns the step that finds an element of an unstructured list
// at a path by the keys its schema says the list has, given the element, or
// false if the list isn't a list map, as one without a schema isn't, or the
// element isn't the only one with them.
func (h *Holder) canonicalKey(list Path, l, e reflect.Value) (Step, bool) {
	sc := h.Schema.At(list)
	if sc == nil || sc.Kind != SchemaListMap {
		return Step{}, false
	}
	for e.IsValid() && e.Kind() == reflect.Interface {
		e = e.Elem()
	}
	m, ok := e.Interface().(map[string]any)
	if !ok {
		return Step{}, false
	}
	var keys []string
	var vals []any
	for _, k := range sc.Keys {
		v, ok := m[k]
		if _, def := sc.Defaults[k]; (!ok || v == nil) && !def {
			return Step{}, false
		} else if ok && v != nil {
			keys, vals = append(keys, k), append(vals, v)
		}
	}
	if len(keys) == 0 {
		return Step{}, false
	}
	s := UnstructuredKeyStep(keys, vals)
	_, _, count, err := findElems(l, s)
	return s, err == nil && count == 1
}

// ItemStep returns the step that finds the element of the unstructured list at
// a path with the fields given: by the keys its schema says the list has, if it
// does and has the element, or otherwise by the fields.
func (h *Holder) ItemStep(at Path, fields []string, vals []any) Step {
	s := UnstructuredKeyStep(fields, vals)
	sc := h.Schema.At(Flat(at))
	if sc == nil || sc.Kind != SchemaListMap {
		return s
	}
	if len(fields) == len(sc.Keys) && !slices.ContainsFunc(sc.Keys, func(k string) bool { return !slices.Contains(fields, k) }) {
		// in the list's order, whichever they're given in
		in := make([]any, len(vals))
		for i, k := range sc.Keys {
			in[i] = vals[slices.Index(fields, k)]
		}
		return UnstructuredKeyStep(sc.Keys, in)
	}
	l, err := h.list(Flat(at))
	if err != nil || !l.IsValid() {
		return s
	}
	i, err := FindElem(l, s)
	if err != nil || i < 0 {
		return s
	}
	if k, ok := h.canonicalKey(Flat(at), l, l.Index(i)); ok {
		return k
	}
	return s
}

// fieldOf returns a field of a struct or an object, or an invalid value if it
// has none.
func fieldOf(v reflect.Value, name string) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer) {
		v = v.Elem()
	}
	switch {
	case !v.IsValid():
	case v.Kind() == reflect.Struct:
		return v.FieldByIndex(Describe(v.Type()).Field(name).index)
	case v.Kind() == reflect.Map:
		return v.MapIndex(reflect.ValueOf(name).Convert(v.Type().Key()))
	}
	return reflect.Value{}
}

// hasElem returns a function of whether a list has an element.
func hasElem(l reflect.Value) func(Step) bool {
	for l.IsValid() && (l.Kind() == reflect.Pointer || l.Kind() == reflect.Interface) && !l.IsNil() {
		l = l.Elem()
	}
	return func(s Step) bool {
		if !l.IsValid() {
			return false
		}
		i, err := FindElem(l, s)
		return err == nil && i >= 0
	}
}
