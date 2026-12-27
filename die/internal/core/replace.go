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

import "reflect"

// ReplaceAt replaces the value at at+rel with a copy of src's, a die or a
// handle of any root, as intent: what differs is written, as writes of each
// change would be, so the intent is the diff from the value to src's. A
// field src doesn't have is cleared, as are a map's keys and a list map's
// elements, and the value is cleared when src is absent. Nothing is written
// where they're the same. The fields their Go type doesn't have that src's
// value has are written too, and those only the value has are kept, as src may
// be of what doesn't know of them, such as a Go value. The value shares nothing with src's, so later
// writes to either aren't seen by the other.
func ReplaceAt(h *Holder, at, rel Path, src Located) error {
	present, after, err := ReadLocated(src, TypeAt(h.Base.Type(), at.join(rel)))
	if err != nil {
		return err
	}
	var aw *pnode
	if sh, sp, ok := stateOf(src); ok && present {
		aw = sh.presence(sp)
	}
	if q, last := at.join(rel).flat(); last != nil {
		// an inlined struct is replaced field by field, of what differs
		for _, fd := range Describe(last.inline).Fields {
			var fv reflect.Value
			if present {
				fv = after.FieldByIndex(fd.index)
			}
			s := FieldStep(fd.Wire)
			fw := aw.kid(s)
			has := fv.IsValid() && !fv.IsZero()
			if !has && fv.IsValid() && fw.said() {
				// src's is its zero value, which clearing it wouldn't say
				if has, err = h.Has(q.child(s)); err != nil {
					return err
				}
			}
			if err := replaceValueAt(h, q, Path{s}, has, fv, fw, true); err != nil {
				return err
			}
		}
		return nil
	}
	return replaceValueAt(h, at, rel, present, after, aw, true)
}

// ReplaceValueAt replaces the value at at+rel with after, a value of its
// type that the caller doesn't keep, as intent, as [ReplaceAt] does: or
// clears it, unless present.
func ReplaceValueAt(h *Holder, at, rel Path, present bool, after reflect.Value) error {
	return replaceValueAt(h, at, rel, present, after, nil, false)
}

// replaceValueAt is [ReplaceValueAt], of a value another die holds, if held,
// whose list maps are kept as they are, and whose presence is aw.
func replaceValueAt(h *Holder, at, rel Path, present bool, after reflect.Value, aw *pnode, held bool) error {
	at, rel = Flat(at), Flat(rel)
	full := at.join(rel)
	op := SetOpWire(OpSet, after, aw)
	if !present {
		op = SetOp(OpClear, reflect.Value{})
	}
	op, err := h.keyed(full, op)
	if err != nil {
		return err
	}
	if n := op(&Onode{}); present {
		after, aw = n.Val, n.Wire
	}
	t := TypeAt(h.Base.Type(), full)
	has, err := h.Has(full)
	if err != nil {
		return err
	}
	switch {
	case !present:
		if !has {
			return nil
		}
		_, err = h.Write(at, rel, SetOp(OpClear, reflect.Value{}), false)
		return err
	case !has, t.Kind() == reflect.Interface:
		// set whole: there's nothing to diff against, and an unstructured
		// value takes unstructured form as it is written
		if !holdsStructs(t) {
			aw = nil
		}
		_, err = h.write(at, rel, SetOpWire(OpSet, after, aw), true, held)
		return err
	}
	before, err := h.ValueAt(full)
	if err != nil {
		return err
	}
	if FirstIndex(full) >= 0 {
		// a list element found by its index is written whole
		w, err := setWire(listFieldAt(h.Base.Type(), full), t, before, after, h.presence(full), aw, Given)
		if err != nil {
			return err
		}
		_, err = h.write(at, rel, SetOpWire(OpSet, after, w), true, held)
		return err
	}
	if reflect.DeepEqual(before.Interface(), after.Interface()) && (aw == nil || h.presence(full).covers(aw)) {
		if repeated, err := h.repeated(full); err != nil || !repeated {
			return err
		}
		// one of several with its key, which is the only one once it's written
		_, err = h.write(at, rel, SetOpWire(OpSet, after, h.presence(full)), true, true)
		return err
	}
	if !held {
		if err := CheckRepeats(h.Base.Type(), full, before, after); err != nil {
			return err
		}
	}
	ov, err := diffAt(h, full, t, before, after, aw)
	if err != nil {
		return err
	}
	_, err = h.replace(at, full, ov)
	return err
}

// repeated reports whether a path is of a list map's element whose key the
// list repeats.
func (h *Holder) repeated(p Path) (bool, error) {
	if len(p) == 0 || p[len(p)-1].kind != stepKey {
		return false, nil
	}
	at := p[:len(p)-1]
	var l reflect.Value
	var err error
	if h.View != nil || p.indexed() >= 0 {
		l, err = h.ValueAt(at)
	} else if n := NodeAt(h.Ov, p); n != nil && !n.idle() {
		// written by its key, it's the only one
		return false, nil
	} else {
		l, err = h.below(at)
	}
	if err != nil {
		return false, err
	}
	_, _, count, err := findElems(l, p[len(p)-1])
	return count > 1, err
}

// diffAt returns the holder's intent with the change at p from before to
// after. A field is diffed as part of its struct, as a view diffs its
// source, so that a map or list map field's change is recorded by key.
func diffAt(h *Holder, p Path, t reflect.Type, before, after reflect.Value, aw *pnode) (*Onode, error) {
	ov, old, w := h.Ov, IntentOf(h), h.Wire
	if h.View != nil {
		// a view's writes go to its source, replayed from this diff alone
		ov, w = nil, nest(p, h.presence(p))
	}
	if len(p) == 0 || p[len(p)-1].kind != stepField {
		return DiffInto(ov, old, w, aw, p, t, before, after, Given)
	}
	pp := p[:len(p)-1]
	pt := TypeAt(h.Base.Type(), pp)
	if Deref(pt).Kind() != reflect.Struct {
		return DiffInto(ov, old, w, aw, p, t, before, after, Given)
	}
	if aw == nil && !holdsStructs(t) {
		// a value that is given is there, though it's a zero value
		aw = &pnode{loose: true}
	}
	pbefore, err := h.ValueAt(pp)
	if err != nil {
		return nil, err
	}
	pafter := DeepCopy(pbefore)
	target := pafter
	if target.Kind() == reflect.Pointer {
		if target.IsNil() {
			return DiffInto(ov, old, w, aw, p, t, before, after, Given)
		}
		target = target.Elem()
	}
	target.FieldByIndex(Describe(target.Type()).Field(p[len(p)-1].name).index).Set(after)
	return DiffInto(ov, old, w, nest(p[len(p)-1:], aw), pp, pt, pbefore, pafter, Given)
}

// ReadLocated returns whether src, a die or a handle, is present and, if it
// is, a copy of its value, as a t: a value and a pointer to one are the same
// location's, as a die is of a struct field or a pointer to one, and a list
// is of any slice type of its elements, as a named list type is.
func ReadLocated(src Located, t reflect.Type) (bool, reflect.Value, error) {
	h, p, ok := stateOf(src)
	if !ok {
		return false, reflect.Value{}, Errorf("die: replacing from %s: it is not a die or a handle", src.DiePath())
	}
	has, err := h.Has(p)
	if err != nil || !has {
		return false, reflect.Value{}, err
	}
	v, err := h.ValueAt(p)
	if err != nil {
		return false, reflect.Value{}, err
	}
	v, ok, err = asType(v, t)
	if err != nil {
		return false, reflect.Value{}, Errorf("die: replacing from %s: %w", src.DiePath(), err)
	}
	if !ok {
		return false, reflect.Value{}, nil
	}
	return true, DeepCopy(v), nil
}

// stateOf returns the holder of a die or a handle, and its location within it,
// or false for anything else.
func stateOf(src Located) (*Holder, Path, bool) {
	h, p, ok := StateOf(src)
	if !ok && HandleStateOf != nil {
		h, p, ok = HandleStateOf(src)
	}
	return h, p, ok
}

// asType returns the value of a location as a t, or false for a nil pointer
// to one.
func asType(v reflect.Value, t reflect.Type) (reflect.Value, bool, error) {
	switch {
	case !v.IsValid():
		return v, false, nil
	case v.Type() == t:
	case t.Kind() == reflect.Interface:
		// unstructured: what a value of any type is, written
	case v.Kind() == reflect.Pointer && v.Type().Elem() == t:
		if v.IsNil() {
			return v, false, nil
		}
		v = v.Elem()
	case t.Kind() == reflect.Pointer && t.Elem() == v.Type():
		ptr := reflect.New(v.Type())
		ptr.Elem().Set(v)
		v = ptr
	case t.Kind() == reflect.Slice && v.Kind() == reflect.Slice && t.Elem() == v.Type().Elem():
		v = v.Convert(t)
	default:
		return v, false, Errorf("die: it is a %s, not a %s", v.Type(), t)
	}
	return v, true, nil
}
