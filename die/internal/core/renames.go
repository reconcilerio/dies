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

// An element of a list map may be renamed: its key written to another. Its
// intent stays at the key it had, its origin, which is what finds the element
// in the base, now and once the die is rebased. The list's node knows which of
// its elements each key is of, so that the element is read and written by the
// key it has, as the list has it.
//
// The keys it had before still lead to it, while no other element has them, as
// the dies of it that were made by them are still of it. A step that is exact is
// of an element that has the key now, as what's written to the list, rather than
// to a die of an element, is: a new element may have the key that a renamed one
// had. Its node is then under an id of its own, and its step fresh, as the
// element with that key in the base isn't it.

// exactly returns a step of the element that has its key now.
func (s Step) exactly() Step {
	s.exact = s.kind == stepKey
	return s
}

// ExactStep is a step of the element of a list map that has a key now, rather
// than of one that had it, and was renamed.
func ExactStep(s Step) Step { return s.exactly() }

// keyID returns the id of the key the kid with an id has now.
func (n *Onode) keyID(id string) string {
	if k := n.Kids[id]; k != nil && k.Key != nil {
		return k.Key.id()
	}
	return n.Steps[id].id()
}

// keyStep returns the step of the key the kid with an id has now.
func (n *Onode) keyStep(id string) Step {
	if k := n.Kids[id]; k != nil && k.Key != nil {
		return *k.Key
	}
	s := n.Steps[id]
	s.fresh = false
	return s
}

// slot returns the id that the node of a step's value is under, or would be.
func (n *Onode) slot(s Step) string {
	key := s.id()
	if n == nil || n.Moved == nil || s.kind != stepKey {
		return key
	}
	id := key
	if to, ok := n.Moved[key]; ok {
		id = to
	}
	if !s.exact {
		return id
	}
	other := func(id string) bool {
		k := n.Kids[id]
		return k != nil && !k.removes() && n.keyID(id) != key
	}
	if other(id) {
		for id = key; other(id); id += "+" {
		}
	}
	return id
}

// from returns the step of a step's element in the value below the node, given
// what that has: that of the key it had there, if it was renamed.
func (n *Onode) from(s Step, has func(Step) bool) Step {
	if n == nil || n.Moved == nil || s.kind != stepKey {
		return s
	}
	id := n.slot(s)
	if n.Kids[id] == nil {
		s.fresh = id != s.id()
		return s
	}
	return n.origin(id, has)
}

// origin is [Onode.from] of the kid with an id.
func (n *Onode) origin(id string, has func(Step) bool) Step {
	k, at := n.Kids[id], n.Steps[id]
	if k.Key != nil && !at.fresh && n.Kids[k.Key.id()] == nil && !has(at) && has(*k.Key) {
		// it is renamed there already, as once what was released was applied
		return *k.Key
	}
	return at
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

// down reads one step down from the value below the node.
func (n *Onode) down(src reflect.Value, s Step) (reflect.Value, error) {
	if n == nil || n.Moved == nil {
		return descend(src, s)
	}
	return descend(src, n.fromIn(src, s))
}

// fromIn is [Onode.from] of a value.
func (n *Onode) fromIn(src reflect.Value, s Step) Step {
	if n == nil || n.Moved == nil {
		return s
	}
	return n.from(s, hasElem(src))
}

// downWire is [Onode.down] of the presence of the value below the node.
func (n *Onode) downWire(w *pnode, s Step) *pnode {
	if n == nil || n.Moved == nil {
		return w.kid(s)
	}
	return w.kid(n.from(s, func(s Step) bool { return w.kid(s) != nil }))
}

// moved records which key the kid with an id has now, once it was written. It
// must only be called on a node that is not yet shared.
func (n *Onode) moved(id string, k *Onode) *Onode {
	at := n.Steps[id]
	if k.Op == opNone && k.Key == nil && !at.fresh && len(n.Moved) == 0 && !k.writesKey(at) {
		return k
	}
	if k.removes() {
		// no key leads to an element that isn't there
		maps.DeleteFunc(n.Moved, func(_, to string) bool { return to == id })
		if k.Key != nil {
			k = k.clone()
			k.Key = nil
		}
		return k
	}
	now, same := at.keyOf(k)
	if same && k.Key == nil && !at.fresh && n.Moved == nil {
		return k
	}
	if key := now.id(); key == id {
		delete(n.Moved, key)
	} else {
		if n.Moved == nil {
			n.Moved = map[string]string{}
		}
		n.Moved[key] = id
	}
	switch {
	case same && k.Key != nil:
		k = k.clone()
		k.Key = nil
	case !same && (k.Key == nil || k.Key.id() != now.id()):
		k = k.clone()
		k.Key = &now
	}
	return k
}

// writesKey reports whether an element's intent has any for its key fields.
func (n *Onode) writesKey(s Step) bool {
	for _, k := range s.keys {
		if n.Kids["f"+k] != nil {
			return true
		}
	}
	return false
}

// keyOf returns the step of the key that an element at s has once the intent n
// is applied to it, which is s but for the keys the intent writes, and whether
// it's the same.
func (s Step) keyOf(n *Onode) (Step, bool) {
	s.fresh, s.exact = false, false
	vals, same := slices.Clone(s.vals), true
	for i, key := range s.keys {
		var v reflect.Value
		k := n.Kids["f"+key]
		switch {
		case k != nil && k.Op == OpSet:
			v = k.Val
		case k != nil && k.Op != opNone:
		case n.Op == OpSet || n.Op == OpClear && n.Val.IsValid():
			v = fieldOf(n.Val, key)
		default:
			continue
		}
		for v.IsValid() && v.Kind() == reflect.Interface {
			v = v.Elem()
		}
		if s.elem == nil {
			if !v.IsValid() {
				// it has no key: nothing else identifies it
				return s, true
			}
			vals[i] = v.Interface()
			same = same && reflect.DeepEqual(vals[i], s.vals[i])
			continue
		}
		t := Describe(s.elem).Field(key).Typ
		switch {
		case !v.IsValid():
			v = reflect.Zero(t)
		case v.Type() != t:
			var err error
			if v, err = fromUnstructured(v.Interface(), t); err != nil {
				return s, true
			}
		}
		vals[i] = v.Interface()
		same = same && vals[i] == s.vals[i]
	}
	if same {
		return s, true
	}
	now := UnstructuredKeyStep(s.keys, vals)
	if s.elem != nil {
		now = KeyStep(s.elem, s.keys, vals)
	}
	return now, now.id() == s.id()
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

// retally records which key each kid has now, and forgets those they had. It
// must only be called on a node that is not yet shared.
func (n *Onode) retally() {
	n.Moved = nil
	for _, id := range n.Order {
		n.Kids[id] = n.moved(id, n.Kids[id])
	}
}

// Renames reports whether there's an element that was renamed, or that has the
// key of one that was, at any depth.
func (n *Onode) Renames() bool {
	if n == nil {
		return false
	}
	if n.Moved != nil {
		return true
	}
	for _, k := range n.Kids {
		if k.Renames() {
			return true
		}
	}
	return false
}

// Settled returns the intent, whose elements only the keys they have now lead
// to, for a value that may have others with those they had.
func Settled(n *Onode) *Onode {
	if !n.Renames() {
		return n
	}
	c := n.clone()
	for id, k := range c.Kids {
		c.Kids[id] = Settled(k)
	}
	if c.Moved != nil {
		c.retally()
	}
	return c
}

// known returns the intent over a value with each renamed element that the value
// doesn't have marked as new. Part of the intent may not say that another has,
// or had, the key it has now, which it would then be taken for: see
// [Onode.origin].
func (n *Onode) known(src reflect.Value) (*Onode, error) {
	if !n.Renames() {
		return n, nil
	}
	src = readOp(src, n)
	c := n.clone()
	has := hasElem(src)
	for _, id := range n.Order {
		k := n.Kids[id]
		if s := n.Steps[id]; k.Key != nil && !has(s) && n.origin(id, has).id() == s.id() {
			s.fresh = true
			c.Steps[id] = s
		}
		if !k.Renames() {
			continue
		}
		v, err := n.down(src, n.keyStep(id))
		if err != nil {
			return nil, err
		}
		if c.Kids[id], err = k.known(v); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// Folded returns the intent kept of what was folded into the base with the
// rest: where that renamed an element, or added it, the base has it now.
func Folded(kept, fold *Onode) *Onode {
	if kept == nil || fold == nil || kept.Op != opNone || !kept.Renames() && !fold.Renames() {
		return kept
	}
	c := kept.clone()
	c.Moved, c.Order, c.Kids, c.Steps = nil, nil, nil, nil
	keyed := false
	for _, id := range kept.Order {
		s, k := kept.Steps[id], kept.Kids[id]
		if fold.slot(s) != id && fold.Kids[id] == nil {
			// the base has another element with the key now: this isn't that one
			if k.removes() {
				continue
			}
			s.fresh = s.kind == stepKey
		}
		if f := fold.Kids[id]; f != nil {
			k = Folded(k, f)
			if s.kind == stepKey {
				s = fold.keyStep(id)
				id = s.id()
			}
		}
		if s.kind == stepKey {
			keyed = true
			if id = s.id(); s.fresh {
				id += "+"
			}
			for c.Kids[id] != nil {
				id += "+"
			}
		}
		c.put(id, s, k)
	}
	if keyed {
		c.retally()
	}
	return c
}

// renamedAlong returns the location of the first list on the way to p whose
// elements were renamed, or p: what is written within one may be at another of
// the keys that lead to it.
func renamedAlong(p Path, ovs ...*Onode) Path {
	at := len(p)
	for _, n := range ovs {
		for i := 0; i < at && n != nil; i++ {
			if n.Moved != nil {
				at = i
				break
			}
			n = n.kid(p[i])
		}
	}
	return p[:at:at]
}

// applyRenamed is [applyKids] of the elements of a list some of which are
// renamed: each is found by the key it had before any is written.
func applyRenamed(dst reflect.Value, n *Onode) error {
	type found struct {
		s                  Step
		first, last, count int
	}
	at := make([]found, len(n.Order))
	for i, id := range n.Order {
		s := n.origin(id, hasElem(dst))
		at[i].s = s
		var err error
		if at[i].first, at[i].last, at[i].count, err = findElems(dst, s); err != nil {
			return err
		}
		if n.Kids[id].idle() {
			at[i].count = 0
		}
	}
	was := dst.Len()
	list := reflect.MakeSlice(dst.Type(), was, was+len(at))
	reflect.Copy(list, dst)
	gone := make([]bool, was)
	for i, id := range n.Order {
		k, f := n.Kids[id], at[i]
		if f.count > 1 {
			// what is written to a key the list repeats leaves one, where the
			// first was: see applyKids
			for j := range was {
				match, err := f.s.matches(elemDesc(dst), dst.Index(j))
				if err != nil {
					return err
				}
				gone[j] = gone[j] || match && j != f.first
			}
			list.Index(f.first).Set(dst.Index(f.last))
		}
		switch {
		case k.idle() && f.first >= 0:
		case k.removes():
			if f.first >= 0 {
				gone[f.first] = true
			}
		default:
			j := f.first
			if j < 0 {
				list = reflect.Append(list, newElem(dst.Type().Elem(), n.Steps[id]))
				j = list.Len() - 1
			}
			if err := apply(list.Index(j), k); err != nil {
				return err
			}
		}
	}
	out := reflect.MakeSlice(dst.Type(), 0, list.Len())
	for j := range list.Len() {
		if j >= was || !gone[j] {
			out = reflect.Append(out, list.Index(j))
		}
	}
	dst.Set(out)
	return nil
}
