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
	"strings"
)

// Patches are encoded from the overlay, never from the Go value: an untouched
// field is omitted even when its Go type would encode it (non-omitempty
// fields encode nil as null), and a touched zero value is sent even when the
// field is omitempty.

// applyPatch encodes the intent as a server-side apply configuration:
//
//   - untouched fields are omitted (no opinion)
//   - Clear on a field sends null (owned and absent), where the server
//     accepts null: for every field of a built-in type, whose server converts
//     it through its Go type, and for a nullable field of any other, such as
//     a custom resource, whose validation rejects null otherwise. Elsewhere
//     it's omitted, and the server removes it if this manager owned it.
//   - Empty sends [] or {} (owned and empty), as does a value that is only
//     said to be present, as by {} of an apply that was fed
//   - removing a list-map element or a map entry omits it: an apply can't
//     remove what another manager owns, and the server removes what this
//     manager owned and no longer applies (null in a map sets an entry to
//     its zero value, rather than removing it)
//   - a list or map with only removals, or a struct with nothing else to
//     send, is omitted, so that the manager doesn't own it empty
//   - an atomic struct with intent is sent whole, as the server replaces it
//   - an element that was removed, and set with another key, is sent whole, as
//     it's new to the server, which keeps the one with the old key if another
//     manager owns it
//   - an element whose key the base's list repeats is sent whole, as the
//     server replaces every element with the key by what is applied
//   - a value that repeats a list map's key can't be sent: the server refuses
//     it, so it is an error
//
// An unstructured die with a schema follows the schema as a typed die
// follows its type: Clear on an object's field sends null, and atomic
// values, lists included, are sent whole. Where its schema is unknown, an
// object is a map, and a list is atomic.
func (h *Holder) ApplyPatch() ([]byte, error) {
	v, err := encodeApply(h, h.Base.Type(), h.Ov, nil, h.Schema)
	if err != nil {
		return nil, err
	}
	obj, _ := v.(map[string]any)
	if obj == nil {
		obj = map[string]any{}
	}
	// an apply request always identifies its object, even when its value
	// doesn't, as when a client decoded it
	if id, ok := identityOf(h.Base.Type()); ok {
		obj["apiVersion"], obj["kind"] = id.apiVersion, id.kind
	}
	current, err := valueJSON(h, nil)
	if err != nil {
		return nil, err
	}
	if cur, ok := current.(map[string]any); ok {
		for _, k := range []string{"apiVersion", "kind"} {
			if v, ok := cur[k]; ok && v != "" {
				obj[k] = v
			}
		}
		if md, ok := cur["metadata"].(map[string]any); ok {
			omd, _ := obj["metadata"].(map[string]any)
			if omd == nil {
				omd = map[string]any{}
			}
			for _, k := range []string{"name", "namespace"} {
				if v, ok := md[k]; ok {
					omd[k] = v
				}
			}
			if len(omd) > 0 {
				obj["metadata"] = omd
			}
		}
	}
	return json.Marshal(obj)
}

// acceptsNull reports whether the server takes null in an apply as absent
// for every field of the die's object: a server that converts the object
// through Go types, as for built-in types, while a custom resource's
// validation rejects null for a field that isn't nullable. A typed die's
// object is taken to be served from Go types if its type is from k8s.io; an
// unstructured die's, if its schema says so.
func (h *Holder) acceptsNull() bool {
	if h.Schema != nil {
		return h.Schema.GoTypes
	}
	return strings.HasPrefix(h.Base.Type().PkgPath(), "k8s.io/")
}

// omitted is what encodeApply returns for intent that an apply leaves out.
var omitted any = new(struct{ omitted bool })

func encodeApply(h *Holder, t reflect.Type, n *Onode, p Path, sc *Schema) (any, error) {
	if n == nil {
		return omitted, nil
	}
	switch {
	case n.removes():
		return nil, nil
	case n.Op == OpEmpty && len(n.Order) == 0 && n.Val.IsValid():
		return toJSON(n.Val)
	case n.Op == OpEmpty && len(n.Order) == 0:
		return emptyJSON(t), nil
	case n.replaces():
		v, err := h.encodeApplied(t, p)
		if err != nil {
			return nil, err
		}
		return n.leaveOut(v, t, sc), nil
	case sc.atomic():
		// intent within a value the server replaces whole
		return h.encodeApplied(t, p)
	case sc.unknownList(t, n):
		// as a list is, unless its schema says otherwise
		if has, err := h.Has(p); err != nil || !has {
			return omitted, err
		}
		return h.encodeApplied(t, p)
	}
	t = shapeOf(Deref(t), n, sc)
	switch t.Kind() {
	case reflect.Struct:
		obj := map[string]any{}
		sd := Describe(t)
		for _, id := range n.Order {
			s := n.Steps[id]
			fd := sd.Field(s.name)
			k := n.Kids[id]
			if k.Left || k.removes() && !fd.Nullable && !h.acceptsNull() {
				continue
			}
			var v any
			var err error
			if whole := fd.Atomic || fd.Kind == KindLeaf && k.Present; whole && !k.removes() {
				v, err = h.encodeApplied(fd.Typ, p.child(s))
			} else {
				v, err = encodeApply(h, fd.Typ, k, p.child(s), nil)
			}
			if err != nil {
				return nil, err
			}
			if v != omitted {
				obj[fd.Wire] = v
			}
		}
		maps.Copy(obj, n.Extra)
		if len(obj) == 0 && len(p) > 0 && !n.Present {
			return omitted, nil
		}
		return obj, nil
	case reflect.Slice:
		arr := []any{}
		below, err := h.below(p)
		if err != nil {
			return nil, err
		}
		for _, id := range n.Order {
			k, s := n.Kids[id], n.Steps[id]
			if k.Left || k.removes() {
				continue
			}
			var e any
			if _, _, count, ferr := findElems(below, s); ferr == nil && count > 1 && !k.idle() {
				e, err = h.encodeApplied(t.Elem(), p.child(s))
			} else {
				e, err = encodeApply(h, t.Elem(), k, p.child(s), sc.elem())
			}
			if err != nil {
				return nil, err
			}
			if e == omitted {
				// an element is identified by its keys, even with nothing
				// else to send
				e = map[string]any{}
			}
			s.setKeys(e)
			arr = append(arr, e)
		}
		if len(arr) == 0 && !n.Present {
			return omitted, nil
		}
		return arr, nil
	case reflect.Map:
		obj := map[string]any{}
		// an unstructured object whose schema is known has fields, as a
		// struct does, rather than entries
		object := sc != nil && sc.Kind == SchemaObject
		for _, id := range n.Order {
			k, s := n.Kids[id], n.Steps[id]
			ksc := sc.elem()
			if object {
				ksc = sc.field(s.name)
			}
			if k.Left {
				continue
			}
			if k.removes() {
				if object && (h.acceptsNull() || (ksc != nil && ksc.Nullable)) {
					obj[s.name] = nil
				}
				continue
			}
			v, err := encodeApply(h, t.Elem(), k, p.child(s), ksc)
			if err != nil {
				return nil, err
			}
			if v != omitted {
				obj[s.name] = v
			}
		}
		if len(obj) == 0 && !n.Present && (!object || len(p) > 0) {
			return omitted, nil
		}
		return obj, nil
	}
	return valueJSON(h, p)
}

// encodeApplied encodes the value at p, a t, for an apply to send whole, or
// returns an error if it repeats a list map's key, which the server would
// refuse.
func (h *Holder) encodeApplied(t reflect.Type, p Path) (any, error) {
	if e := Deref(t); !structured(e) && (e.Kind() != reflect.Slice && e.Kind() != reflect.Map || !structured(e.Elem())) {
		// a value that has no list map in it
		return h.EncodeAt(p)
	}
	v, err := h.ValueAt(p)
	if err != nil {
		return nil, err
	}
	var r repeats
	r.at(h.Base.Type(), p, v)
	if err := r.more(&repeats{}); err != nil {
		return nil, Errorf("%w, which an apply can't send: leave one, or release a merge patch", err)
	}
	return h.EncodeAt(p)
}

// below returns the value at p without the intent within it, not copied.
func (h *Holder) below(p Path) (reflect.Value, error) {
	src, n := h.Base, h.Ov
	for _, s := range p {
		var err error
		if src, err = descend(readOp(src, n), s); err != nil {
			return src, err
		}
		n = n.kid(s)
	}
	return readOp(src, n), nil
}

// valueJSON is the value at p in its generic JSON form.
func valueJSON(h *Holder, p Path) (any, error) {
	v, err := h.ValueAt(p)
	if err != nil {
		return nil, err
	}
	return toJSON(v)
}

// mergePatch encodes the intent as an RFC 7386 JSON merge patch against base.
// Lists are always sent whole, which is all a merge patch can express, with
// what is known of their elements only from the wire. A value that the base
// doesn't have is sent as it is, empty or zero too.
func (h *Holder) MergePatch() ([]byte, error) {
	base := &Holder{Base: h.Base, Wire: h.Wire}
	v, ok, err := encodeMerge(h, base, h.Base.Type(), h.Ov, nil)
	if err != nil {
		return nil, err
	}
	if !ok {
		return []byte("{}"), nil
	}
	return json.Marshal(v)
}

func encodeMerge(h, base *Holder, t reflect.Type, n *Onode, p Path) (any, bool, error) {
	if n == nil {
		return nil, false, nil
	}
	if n.removes() {
		has, err := base.Has(p)
		return nil, has, err
	}
	if n.Op != opNone {
		return mergePatchAt(h, base, p)
	}
	t = shapeOf(Deref(t), n, nil)
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		obj := map[string]any{}
		for _, id := range n.Order {
			s := n.Steps[id]
			var kt reflect.Type
			if t.Kind() == reflect.Struct {
				kt = Describe(t).Field(s.name).Typ
			} else {
				kt = t.Elem()
			}
			v, ok, err := encodeMerge(h, base, kt, n.Kids[id], p.child(s))
			if err != nil {
				return nil, false, err
			}
			if ok {
				obj[s.name] = v
			}
		}
		if len(n.Extra) > 0 {
			// what the base has of them
			var was map[string]any
			if w := base.presence(p); w != nil {
				was = w.extra
			}
			for k, v := range n.Extra {
				if a, ok := was[k]; ok {
					if v, ok = mergeDiff(a, v); !ok {
						continue
					}
				}
				obj[k] = v
			}
		}
		if len(obj) == 0 && n.Present && len(p) > 0 {
			has, err := base.Has(p)
			return obj, !has, err
		}
		return obj, len(obj) > 0, nil
	}
	return mergePatchAt(h, base, p)
}

// mergePatchAt returns the merge patch that turns base's value at p into h's, and
// whether they differ. A value base doesn't have is h's, whole, however empty.
func mergePatchAt(h, base *Holder, p Path) (any, bool, error) {
	was, err := base.Has(p)
	if err != nil {
		return nil, false, err
	}
	is, err := h.Has(p)
	if err != nil || !is {
		return nil, was, err
	}
	b, err := h.EncodeAt(p)
	if err != nil || !was {
		return b, b != nil, err
	}
	a, err := base.EncodeAt(p)
	if err != nil {
		return nil, false, err
	}
	v, ok := mergeDiff(a, b)
	return v, ok, nil
}

// shapeOf is the type to encode an unstructured value's intent as: a list
// when it is addressed by keys, an object otherwise.
func shapeOf(t reflect.Type, n *Onode, sc *Schema) reflect.Type {
	if t.Kind() != reflect.Interface {
		return t
	}
	switch {
	case sc == nil:
	case sc.Kind == SchemaListMap:
		return reflect.TypeFor[[]any]()
	case sc.Kind == SchemaObject || sc.Kind == SchemaMap:
		return reflect.TypeFor[map[string]any]()
	}
	for _, s := range n.Steps {
		if s.kind == stepKey {
			return reflect.TypeFor[[]any]()
		}
	}
	return reflect.TypeFor[map[string]any]()
}

// unknownList reports whether intent is within an unstructured list with no
// schema, which the server replaces whole unless its schema says it's a list
// map.
func (s *Schema) unknownList(t reflect.Type, n *Onode) bool {
	return s == nil && Deref(t).Kind() == reflect.Interface && shapeOf(Deref(t), n, s).Kind() == reflect.Slice
}

// mergeDiff returns the merge patch that turns a into b.
func mergeDiff(a, b any) (any, bool) {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		obj := map[string]any{}
		for k, bv := range bm {
			if av, ok := am[k]; ok {
				if d, changed := mergeDiff(av, bv); changed {
					obj[k] = d
				}
			} else {
				obj[k] = bv
			}
		}
		for k := range am {
			if _, ok := bm[k]; !ok {
				obj[k] = nil
			}
		}
		return obj, len(obj) > 0
	}
	if reflect.DeepEqual(a, b) {
		return nil, false
	}
	return b, true
}

func emptyJSON(t reflect.Type) any {
	if Deref(t).Kind() == reflect.Slice {
		return []any{}
	}
	return map[string]any{}
}

// toJSON converts a value to its generic JSON form. A value that's encoded
// field by field goes through encodeAt instead, for its presence.
func toJSON(v reflect.Value) (any, error) {
	b, err := json.Marshal(v.Interface())
	if err != nil {
		return nil, Wrap(err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, Wrap(err)
	}
	return out, nil
}
