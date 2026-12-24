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
	"reflect"
	"slices"
)

// Split splits the holder's intent into that at and below the paths, and the
// rest, and returns the one to keep, which is the rest unless only, and the
// other, to fold into the base.
//
// A value that is written whole is intent for all that is in it, so the rest
// can't just be without what is at a path within one: it would say what was
// there before, or that nothing is. It has the value that is there now, marked
// as left out, which an apply doesn't send. The base is given it too, so that
// the other patches don't see it as a change.
func (h *Holder) Split(paths []Path, only bool) (kept, fold *Onode, err error) {
	paths = eachFlat(paths)
	ov, err := h.Ov.known(h.Base)
	if err != nil {
		return nil, nil, err
	}
	if only {
		kept, fold = Only(ov, paths), Except(ov, paths)
		return Folded(kept, fold), fold, nil
	}
	if slices.ContainsFunc(paths, func(p Path) bool { return len(p) == 0 }) {
		return nil, ov, nil
	}
	kept = ov
	base := &Holder{Base: h.Base, Wire: h.Wire}
	for _, p := range paths {
		at, err := h.Locations(p)
		if err != nil {
			return nil, nil, err
		}
		for _, q := range at {
			// a list without keys is sent whole
			if !ov.withinWhole(q) || q.indexed() >= 0 {
				continue
			}
			set, err := h.leftOut(q)
			if err != nil {
				return nil, nil, err
			}
			if set == nil {
				continue
			}
			kept = with(kept, q, func(n *Onode) *Onode {
				n = set(n)
				n.Left = true
				return n
			})
			takes, err := base.takes(q, set(&Onode{}).Op)
			if err != nil {
				return nil, nil, err
			}
			if takes && !ov.renamedOn(q) {
				fold = with(fold, q, set)
			}
		}
	}
	// after what's left out is written, by the keys that the elements have with
	// all of the intent
	for _, p := range paths {
		kept, fold = drop(kept, p, true), keep(fold, ov, p, true)
	}
	return Folded(kept, fold), fold, nil
}

// leftOut returns what sets the value at p to what it is, or nil if there's
// nothing for it to be in.
func (h *Holder) leftOut(p Path) (func(*Onode) *Onode, error) {
	has, err := h.Has(p)
	if err != nil {
		return nil, err
	}
	if !has {
		if has, err = h.hasParent(p); err != nil || !has {
			return nil, err
		}
		return SetOp(OpClear, reflect.Value{}), nil
	}
	v, err := h.ValueAt(p)
	if err != nil {
		return nil, err
	}
	return SetOpWire(OpSet, v, h.presence(p)), nil
}

// takes reports whether what's written at p is within the elements there are: a
// new one is new with all it has, in its place among the others. Clearing it
// needs what it's in.
func (h *Holder) takes(p Path, o Op) (bool, error) {
	for i, s := range p {
		if s.kind == stepKey {
			if has, err := h.Has(p[:i+1]); err != nil || !has {
				return false, err
			}
		}
	}
	if o != OpClear {
		return true, nil
	}
	return h.hasParent(p)
}

func (h *Holder) hasParent(p Path) (bool, error) { return h.Has(p[:len(p)-1]) }

// eachFlat returns the paths without inline steps: the whole of an inlined
// struct is each of its fields.
func eachFlat(paths []Path) []Path {
	var out []Path
	for _, p := range paths {
		q, last := p.flat()
		if last == nil {
			out = append(out, q)
			continue
		}
		for _, fd := range Describe(last.inline).Fields {
			out = append(out, q.child(FieldStep(fd.Wire)))
		}
	}
	return out
}

// withinWhole reports whether p is within a value that is written whole.
func (n *Onode) withinWhole(p Path) bool {
	for _, s := range p {
		if n == nil {
			return false
		}
		if n.Op != opNone {
			return true
		}
		n = n.kid(s)
	}
	return false
}

// renamedOn reports whether p is of, or within, an element that was renamed, or
// that is new with the key of one that was.
func (n *Onode) renamedOn(p Path) bool {
	for _, s := range p {
		if n == nil {
			return false
		}
		if n.Moved != nil {
			if id := n.slot(s); n.Kids[id] != nil && (n.Kids[id].Key != nil || n.Steps[id].fresh) {
				return true
			}
		}
		n = n.kid(s)
	}
	return false
}

// leaveOut returns the encoding of a value written whole, a t, without what its
// intent marks as left out. What the server replaces whole is sent whole.
func (n *Onode) leaveOut(v any, t reflect.Type, sc *Schema) any {
	if n == nil || len(n.Order) == 0 || sc.atomic() {
		return v
	}
	t = Deref(t)
	switch v := v.(type) {
	case map[string]any:
		for _, id := range n.Order {
			k, name := n.Kids[id], n.Steps[id].name
			if k.Left {
				delete(v, name)
				continue
			}
			e, ok := v[name]
			if !ok {
				continue
			}
			kt, ksc := t, sc.elem()
			switch t.Kind() {
			case reflect.Struct:
				fd := Describe(t).Field(name)
				if fd.Atomic {
					continue
				}
				kt = fd.Typ
			case reflect.Map:
				kt = t.Elem()
			}
			if sc != nil && sc.Kind == SchemaObject {
				ksc = sc.field(name)
			}
			v[name] = k.leaveOut(e, kt, ksc)
		}
		return v
	case []any:
		et := t
		if t.Kind() == reflect.Slice {
			et = t.Elem()
		}
		for _, id := range n.Order {
			k, s := n.Kids[id], n.keyStep(id)
			i := slices.IndexFunc(v, func(e any) bool { return s.matchesJSON(e) })
			switch {
			case i < 0:
			case k.Left:
				v = slices.Delete(v, i, i+1)
			default:
				v[i] = k.leaveOut(v[i], et, sc.elem())
				s.setKeys(v[i])
			}
		}
		return v
	}
	return v
}

// matchesJSON reports whether an element of an encoded list has a step's key.
func (s Step) matchesJSON(e any) bool {
	if s.kind != stepKey {
		return false
	}
	if s.elem != nil {
		ok, err := matchesUnstructured(e, s)
		return ok && err == nil
	}
	m, ok := e.(map[string]any)
	for i, k := range s.keys {
		a, aerr := json.Marshal(m[k])
		b, berr := json.Marshal(s.vals[i])
		ok = ok && aerr == nil && berr == nil && bytes.Equal(a, b)
	}
	return ok
}

// setKeys sets the keys of an encoded element, which identify it.
func (s Step) setKeys(e any) {
	if m, ok := e.(map[string]any); ok {
		for i, k := range s.keys {
			m[k] = s.vals[i]
		}
	}
}
