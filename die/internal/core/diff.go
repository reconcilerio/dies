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
	"reflect"
	"slices"
	"strings"
)

// Became is how a value came to be what it is, for what is recorded of a field
// that is omitted when empty, and now is: a Go value can't say if it was set to
// its zero value or is absent.
type Became bool

const (
	// Assigned is a value whose fields code assigned, as die.StampValue's
	// does. The zero value is what the field was set to.
	Assigned Became = false
	// Given is a value given whole, as one a list map sets or a die is
	// replaced with, or that a transform returns. The field is one it doesn't
	// have, unless its presence says it does, and is cleared.
	Given Became = true
)

// DiffInto records the changes from before to after, both of type t at p, as
// intent. die.StampValue uses it so raw mutations are tracked like setter calls. A
// raw assignment that does not change the value cannot be seen, so explicit
// zero values must be written with setters.
//
// old is the root's intent before the changes, which says what elements a list
// map had removed. That is ov, but of a view, whose changes are recorded alone
// and then replayed to its source.
//
// w is the presence of the root's base, or nil. What it knows only of the wire,
// as of the fields a Go type doesn't have, is kept of a value that is set whole:
// see [changedWire]. aw is the presence of after, or nil of a value from Go,
// which has no such fields: those it has are written, as the rest of it is.
func DiffInto(ov, old *Onode, w, aw *pnode, p Path, t reflect.Type, before, after reflect.Value, how Became) (*Onode, error) {
	same := reflect.DeepEqual(before.Interface(), after.Interface())
	if same && (aw == nil || presenceIn(ov, w, p).covers(aw)) {
		return ov, nil
	}
	set := func() (*Onode, error) {
		sw, err := setWire(nil, t, before, after, presenceIn(ov, w, p), aw, how)
		return with(ov, p, SetOpWire(OpSet, DeepCopy(after), sw)), err
	}
	clear := func() (*Onode, error) { return with(ov, p, SetOp(OpClear, reflect.Value{})), nil }

	switch t.Kind() {
	case reflect.Pointer:
		if after.IsNil() {
			return clear()
		}
		if before.IsNil() || Deref(t).Kind() != reflect.Struct || customJSON(t.Elem()) {
			return set()
		}
		return DiffInto(ov, old, w, aw, p, t.Elem(), before.Elem(), after.Elem(), how)
	case reflect.Struct:
		if customJSON(t) {
			return set()
		}
		if aw != nil && len(aw.extra) > 0 {
			ov = diffExtra(ov, w, aw, p)
		}
		for _, fd := range Describe(t).Fields {
			s := FieldStep(fd.Wire)
			fp, fw := p.child(s), aw.kid(s)
			bv, av := before.FieldByIndex(fd.index), after.FieldByIndex(fd.index)
			var err error
			switch fd.Kind {
			case KindStruct:
				ov, err = DiffInto(ov, old, w, fw, fp, fd.Typ, bv, av, how)
			case KindListMap:
				ov, err = diffList(ov, old, w, fw, fp, fd, bv, av, how)
			case KindMap:
				ov, err = diffMap(ov, w, fw, fp, fd, bv, av, how)
			default:
				if reflect.DeepEqual(bv.Interface(), av.Interface()) && (fw == nil || presenceIn(ov, w, fp).covers(fw)) {
					continue
				}
				if nilable(av) && av.IsNil() || how == Given && !nilable(av) && !aw.has(fd, av) {
					ov = with(ov, fp, SetOp(OpClear, reflect.Value{}))
					continue
				}
				var sw *pnode
				if holdsStructs(fd.Typ) {
					sw, err = setWire(fd, fd.Typ, bv, av, presenceIn(ov, w, fp), fw, how)
				}
				ov = with(ov, fp, SetOpWire(OpSet, DeepCopy(av), sw))
			}
			if err != nil {
				return nil, err
			}
		}
		return ov, nil
	}
	if nilable(after) && after.IsNil() {
		return clear()
	}
	return set()
}

// has reports whether a struct whose presence is n has a field, whose value is
// v: as the wire had it, or by the Go rule of one from Go.
func (n *pnode) has(fd *FieldDesc, v reflect.Value) bool {
	s := FieldStep(fd.Wire)
	return n.kid(s).said() || n.follows(&s) && goPresent(fd, v)
}

// presenceIn returns the presence at a path of a root with the intent ov over a
// base with the presence w.
func presenceIn(ov *Onode, w *pnode, p Path) *pnode {
	return (&Holder{Ov: ov, Wire: w}).presence(p)
}

// diffExtra records the fields that a value's Go type doesn't have which aw
// has, and it hasn't. Those that only it has are kept: that aw doesn't have
// them may be as whatever made it doesn't know of them.
func diffExtra(ov *Onode, w, aw *pnode, p Path) *Onode {
	var has map[string]any
	if n := presenceIn(ov, w, p); n != nil {
		has = n.extra
	}
	extra := map[string]any{}
	for k, v := range aw.extra {
		if was, ok := has[k]; !ok || !reflect.DeepEqual(was, v) {
			extra[k] = v
		}
	}
	if len(extra) == 0 {
		return ov
	}
	return with(ov, p, addExtra(extra))
}

// holdsStructs reports whether a value of a type is a struct with fields, or a
// list or map of them, which may have some that its Go type doesn't.
func holdsStructs(t reflect.Type) bool {
	t = Deref(t)
	return structured(t) || (t.Kind() == reflect.Slice || t.Kind() == reflect.Map) && structured(t.Elem())
}

// setWire returns the presence of after, which is set whole where before was,
// a t of the field fd, if it is one's, given the presence of each.
func setWire(fd *FieldDesc, t reflect.Type, before, after reflect.Value, w, aw *pnode, how Became) (*pnode, error) {
	if w == nil || !holdsStructs(t) {
		return aw, nil
	}
	b, a := reflect.Indirect(before), reflect.Indirect(after)
	if !b.IsValid() || !a.IsValid() {
		return aw, nil
	}
	if a.Kind() == reflect.Slice {
		var wires []*pnode
		if aw != nil {
			wires = aw.elems(fd, a)
		}
		wires, err := keepWires(fd, b, a, w, wires, how)
		return listWire(fd, a, wires), err
	}
	return changedWire(t, before, after, w, aw, how)
}

// ChangedWire is [changedWire] of a whole value from Go, for the presence of a root.
func (h *Holder) ChangedWire(after reflect.Value) (*pnode, error) {
	t := h.Base.Type()
	if h.Wire == nil || !structured(t) {
		return nil, nil
	}
	return changedWire(t, h.Base, after, h.Wire, nil, Given)
}

// changedWire returns the presence of after, a t that before became, whose
// presence is w: what is still so of it, with that of after, if it has one.
func changedWire(t reflect.Type, before, after reflect.Value, w, aw *pnode, how Became) (*pnode, error) {
	if w == nil {
		return aw, nil
	}
	ov, err := DiffInto(nil, nil, w, aw, nil, t, before, after, how)
	if err != nil {
		return nil, err
	}
	return CommitWire(w, ov), nil
}

// diffList records the changes to a list map's elements by their keys, so what
// others change of the rest is kept. Those leave its elements where they were,
// and add new ones after them: a list in another order than that is set whole.
func diffList(ov, old *Onode, w, aw *pnode, p Path, fd *FieldDesc, before, after reflect.Value, how Became) (*Onode, error) {
	if after.IsNil() && !before.IsNil() {
		return with(ov, p, SetOp(OpClear, reflect.Value{})), nil
	}
	if before.IsNil() && after.IsNil() {
		return ov, nil
	}
	if before.IsNil() && after.Len() == 0 {
		// no element says that it's there
		return with(ov, p, SetOp(OpEmpty, reflect.Value{})), nil
	}
	if LastElems(before, fd.Keys) != nil || LastElems(after, fd.Keys) != nil {
		return diffRepeated(ov, old, w, aw, p, fd, before, after, how)
	}
	places := placing{was: NodeAt(old, p)}
	ov, err := diffElems(ov, old, w, aw, p, fd, before, after, how, &places)
	if err != nil {
		return nil, err
	}
	return places.order(ov, w, p, fd, after), nil
}

// diffElems records the changes to the elements of a list map that doesn't
// repeat a key, whatever their order, which it tells places.
func diffElems(ov, old *Onode, w, aw *pnode, p Path, fd *FieldDesc, before, after reflect.Value, how Became, places *placing) (*Onode, error) {
	elem := fd.Typ.Elem()
	stepOf := func(e reflect.Value) Step { return elemStep(fd, e) }
	seen := map[string]bool{}
	for i := range after.Len() {
		ae := after.Index(i)
		s := stepOf(ae)
		seen[s.id()] = true
		j, err := FindElem(before, s)
		if err != nil {
			return nil, err
		}
		places.next(s, j)
		if j >= 0 {
			if ov, err = DiffInto(ov, old, w, aw.kid(s), p.child(s), elem, before.Index(j), ae, how); err != nil {
				return nil, err
			}
		} else {
			ov = with(ov, p.child(s), SetOpWire(OpSet, DeepCopy(ae), aw.kid(s)))
		}
	}
	for i := range before.Len() {
		if s := stepOf(before.Index(i)); !seen[s.id()] {
			ov = with(ov, p.child(s), SetOp(OpClear, reflect.Value{}))
		}
	}
	return ov, nil
}

// placing follows the places that writing a list map's elements by their keys
// puts them in, to find whether they're in the order of the list given.
type placing struct {
	// was is the intent for the list before the writes
	was *Onode
	// last is the place of the last element that the list had
	last         int
	added, moved bool
}

// next is given each element of the list, in order, with its index in the list
// as it was, or less than 0 of a new one.
func (o *placing) next(s Step, was int) {
	switch {
	case was >= 0:
		o.moved = o.moved || o.added || was < o.last
		o.last = was
	default:
		// one that was removed is put back where it was
		k := o.was.kid(s)
		o.added, o.moved = true, o.moved || k != nil && k.removes() || o.was != nil && o.was.combined
	}
}

// order returns the intent ov, that writes of a list map's elements at p made
// of it, with the list set whole if they don't leave them in the order of after.
func (o *placing) order(ov *Onode, w *pnode, p Path, fd *FieldDesc, after reflect.Value) *Onode {
	if !o.moved {
		return ov
	}
	wires := presenceIn(ov, w, p).elems(fd, after)
	return with(ov, p, SetOpWire(OpSet, DeepCopy(after), listWire(fd, after, wires)))
}

// diffRepeated is diffList of a list map that repeats a key, before or after.
// An element that a key still has once, or still doesn't, is written by it.
// The elements that share a key can't be written one by one, so where they
// change, but for one of them being left, the list is set whole.
func diffRepeated(ov, old *Onode, w, aw *pnode, p Path, fd *FieldDesc, before, after reflect.Value, how Became) (*Onode, error) {
	elem := fd.Typ.Elem()
	group := func(l reflect.Value) (map[string][]int, []Step) {
		byID, steps := map[string][]int{}, make([]Step, l.Len())
		for i := range steps {
			steps[i] = elemStep(fd, l.Index(i))
			byID[steps[i].id()] = append(byID[steps[i].id()], i)
		}
		return byID, steps
	}
	was, wasSteps := group(before)
	is, isSteps := group(after)
	lw := presenceIn(ov, w, p)
	wires, awires := lw.elems(fd, before), aw.elems(fd, after)
	same := func(a, b []int) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if !reflect.DeepEqual(before.Index(a[i]).Interface(), after.Index(b[i]).Interface()) || !wires[a[i]].covers(awires[b[i]]) {
				return false
			}
		}
		return true
	}
	for id, b := range is {
		if len(b) > 1 && !same(was[id], b) {
			kept, err := keepWires(fd, before, after, lw, awires, how)
			if err != nil {
				return nil, err
			}
			return with(ov, p, SetOpWire(OpSet, DeepCopy(after), listWire(fd, after, kept))), nil
		}
	}
	var err error
	places := placing{was: NodeAt(old, p)}
	for i, s := range isSteps {
		a, b := was[s.id()], is[s.id()]
		switch {
		case len(a) == 0:
			places.next(s, -1)
		case len(b) > 1:
			places.next(s, a[slices.Index(b, i)])
		default:
			// where the first with its key was
			places.next(s, a[0])
		}
		switch {
		case len(b) > 1:
			// as they were
		case len(a) == 1:
			if ov, err = DiffInto(ov, old, w, awires[i], p.child(s), elem, before.Index(a[0]), after.Index(i), how); err != nil {
				return nil, err
			}
		case len(a) > 1:
			// one of several is left, as it is or was changed: which is written
			// over the last, for what's known only of its presence
			last := a[len(a)-1]
			if reflect.DeepEqual(before.Index(last).Interface(), after.Index(i).Interface()) {
				ew, err := changedWire(elem, before.Index(last), after.Index(i), presenceIn(ov, w, p.child(s)), awires[i], how)
				if err != nil {
					return nil, err
				}
				ov = with(ov, p.child(s), SetOpWire(OpSet, DeepCopy(after.Index(i)), ew))
				continue
			}
			if ov, err = DiffInto(ov, old, w, awires[i], p.child(s), elem, before.Index(last), after.Index(i), how); err != nil {
				return nil, err
			}
		default:
			ov = with(ov, p.child(s), SetOpWire(OpSet, DeepCopy(after.Index(i)), awires[i]))
		}
	}
	for _, s := range wasSteps {
		if len(is[s.id()]) == 0 {
			ov = with(ov, p.child(s), SetOp(OpClear, reflect.Value{}))
		}
	}
	return places.order(ov, w, p, fd, after), nil
}

// keepWires returns the presence of each element of a list that is set whole
// where before was, whose presence is w, given that of each of after, if they
// have any: what an element had is kept of the one it is now.
//
// That is the one that is equal to it, wherever it is; or else, of a list map,
// the next with its key, and of an atomic list, whose elements nothing
// identifies, that which is the most like it, of those that have a field in
// common. One like none of them is new.
func keepWires(fd *FieldDesc, before, after reflect.Value, w *pnode, wires []*pnode, how Became) ([]*pnode, error) {
	elem := after.Type().Elem()
	if w == nil || !structured(elem) || before.Kind() != reflect.Slice {
		return wires, nil
	}
	was := w.elems(fd, before)
	out := make([]*pnode, after.Len())
	copy(out, wires)
	from := make([]int, after.Len())
	used := make([]bool, before.Len())
	for i := range from {
		from[i] = -1
		// most are where they were
		if i < len(used) && reflect.DeepEqual(before.Index(i).Interface(), after.Index(i).Interface()) {
			from[i], used[i] = i, true
		}
	}
	// best gives an element that has none the one before it is the most like
	best := func(like func(b, a reflect.Value) int) {
		for i := range from {
			if from[i] >= 0 {
				continue
			}
			most := 0
			for j := range used {
				if used[j] {
					continue
				}
				if n := like(before.Index(j), after.Index(i)); n > most || n == most && n > 0 && j == i {
					from[i], most = j, n
				}
			}
			if from[i] >= 0 {
				used[from[i]] = true
			}
		}
	}
	when := func(is bool) int {
		if is {
			return 1
		}
		return 0
	}
	best(func(b, a reflect.Value) int { return when(reflect.DeepEqual(b.Interface(), a.Interface())) })
	if fd != nil && fd.Kind == KindListMap {
		best(func(b, a reflect.Value) int { return when(elemStep(fd, b).id() == elemStep(fd, a).id()) })
	} else {
		best(likeness)
	}
	for i, j := range from {
		if j < 0 {
			continue
		}
		var err error
		if out[i], err = changedWire(elem, before.Index(j), after.Index(i), was[j], out[i], how); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// likeness returns how many of a struct's fields, of those that are set, are the
// same in another.
func likeness(b, a reflect.Value) int {
	b, a = reflect.Indirect(b), reflect.Indirect(a)
	if !b.IsValid() || !a.IsValid() {
		return 0
	}
	n := 0
	for _, fd := range Describe(a.Type()).Fields {
		av, _ := a.FieldByIndexErr(fd.index)
		bv, _ := b.FieldByIndexErr(fd.index)
		if av.IsValid() && bv.IsValid() && !av.IsZero() && reflect.DeepEqual(bv.Interface(), av.Interface()) {
			n++
		}
	}
	return n
}

func diffMap(ov *Onode, w, aw *pnode, p Path, fd *FieldDesc, before, after reflect.Value, how Became) (*Onode, error) {
	if after.IsNil() && !before.IsNil() {
		return with(ov, p, SetOp(OpClear, reflect.Value{})), nil
	}
	if before.IsNil() && !after.IsNil() && after.Len() == 0 {
		// no entry says that it's there
		return with(ov, p, SetOp(OpEmpty, reflect.Value{})), nil
	}
	elem := Deref(fd.Typ).Elem()
	structs := structured(elem)
	// in the order of the keys, so that the intent's order doesn't vary
	for _, k := range sortedKeys(after) {
		av, bv := after.MapIndex(k), reflect.Value{}
		if !before.IsNil() {
			bv = before.MapIndex(k)
		}
		s := MapKeyStep(k.String())
		var ew, eaw *pnode
		if structs {
			ew, eaw = presenceIn(ov, w, p.child(s)), aw.kid(s)
		}
		if bv.IsValid() && reflect.DeepEqual(bv.Interface(), av.Interface()) && ew.covers(eaw) {
			continue
		}
		if bv.IsValid() && structs {
			var err error
			if eaw, err = changedWire(elem, bv, av, ew, eaw, how); err != nil {
				return nil, err
			}
		}
		ov = with(ov, p.child(s), SetOpWire(OpSet, DeepCopy(av), eaw))
	}
	for _, k := range sortedKeys(before) {
		if !after.MapIndex(k).IsValid() {
			ov = with(ov, p.child(MapKeyStep(k.String())), SetOp(OpClear, reflect.Value{}))
		}
	}
	return ov, nil
}

// sortedKeys returns the keys of a map of strings, in order.
func sortedKeys(m reflect.Value) []reflect.Value {
	keys := m.MapKeys()
	slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
	return keys
}

func nilable(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		return true
	}
	return false
}
