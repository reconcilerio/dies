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

type Member struct {
	Src  Path
	Root reflect.Type
	// Expr, if set, makes the member every location a JSONPath expression
	// matches, relative to Src, each an element: resolved each time the
	// aggregate's elements are listed, as what it matches may change
	Expr string
	// single members are one value, present when set, rather than a list
	Single bool
	// view presents source elements of another type as X
	View *ViewSource
	// Err is why the member couldn't be made, reported by its binding
	Err error
}

// ViewSource is a view, erased: its bindings for a source type, and the type
// it presents.
type ViewSource struct {
	BindingsFor func(t reflect.Type) ([]Binding, bool)
	Type        reflect.Type
}

type Aggregate struct {
	Members []Member
}

// element is an element of an aggregate, located in its source.
//
// An element of a keyed source list, or a single value, is located by its
// path. An element of an atomic list has no key of its own, so it is located
// by its index: it is read as a detached copy, and a change is written as the
// whole list, as befits an atomic list.
type element struct {
	member *Member
	// at is the element's location in the source, or for an element of an
	// atomic list, the list's
	at Path
	// index and detached locate an element of an atomic list
	index    int
	detached *Holder
	// view presents the element, for members with an element view, and
	// through is what presents it to write, of an element of an atomic list
	view, through *Viewing
	key           []any
}

func (e element) valueAt(v *Viewing, rest Path, t reflect.Type) (reflect.Value, error) {
	switch {
	case e.view != nil:
		val, err := e.view.valueAt(rest)
		return adapt(val, t), err
	case e.detached != nil:
		val, err := e.detached.ValueAt(rest)
		return adapt(val, t), err
	}
	return v.Src.valueAt(e.at.join(rest), t)
}

func (e element) has(v *Viewing, rest Path) (bool, error) {
	switch {
	case e.view != nil:
		return e.view.has(rest)
	case e.detached != nil:
		return e.detached.Has(rest)
	}
	return v.Src.has(e.at.join(rest))
}

// presence returns the presence of the element's value at a path, a t of the
// field fd, if it is one's.
func (e element) presence(v *Viewing, rest Path, t reflect.Type, fd *FieldDesc) *pnode {
	switch {
	case e.view != nil:
		return e.view.presence(rest)
	case e.detached != nil:
		return e.detached.presence(rest)
	}
	return v.Src.presence(e.at.join(rest), t, fd)
}

// located returns the element's location in the source, by its index if it has
// no key.
func (e element) located() Path {
	if e.detached != nil {
		return e.at.child(IndexStep(e.index))
	}
	return e.at
}

func (e element) write(v *Viewing, rest Path, n *Onode, t reflect.Type, fd *FieldDesc) error {
	switch {
	case e.through != nil:
		return e.through.write(rest, n)
	case e.view != nil:
		return e.view.write(rest, n)
	}
	return v.Src.write(e.located().join(rest), n, t, fd)
}

// remove removes the element from its list, or clears a single value.
func (e element) remove(v *Viewing) error {
	return v.Src.write(e.located(), &Onode{Op: OpClear}, nil, nil)
}

func describeMembers(ms []*Member) string {
	var names []string
	for _, m := range ms {
		names = append(names, m.Src.String())
	}
	return strings.Join(names, " and ")
}

// fieldAt returns the descriptor of the field at a path.
// FieldAt returns the field at a path of a type.
func FieldAt(root reflect.Type, p Path) *FieldDesc { return fieldAt(root, p) }

func fieldAt(root reflect.Type, p Path) *FieldDesc {
	return Describe(Deref(TypeAt(root, p[:len(p)-1]))).Field(p[len(p)-1].name)
}

// keys are the key fields of the view's list map.
func (v *Viewing) keys(b Binding) []string {
	return Describe(Deref(TypeAt(v.Vtype, b.view[:len(b.view)-1]))).Field(b.view[len(b.view)-1].name).Keys
}

// elements lists the elements of an aggregate, with where each is in the
// source.
func (v *Viewing) elements(b Binding) ([]element, error) {
	keys := v.keys(b)
	elemType := TypeAt(v.Vtype, b.view).Elem()
	var out []element
	add := func(m *Member, at Path, index int, detached *Holder) error {
		e := element{member: m, at: at, index: index, detached: detached}
		if m.View != nil {
			src := v.Src
			sat := at
			if detached != nil {
				src, sat = HolderSource{H: detached}, nil
			}
			// an untyped source's elements are presented by the jig's
			// bindings by path, of unknown kinds
			var st reflect.Type
			if t := src.typeAt(sat); t != nil {
				st = Deref(t)
			}
			binds, ok := m.View.BindingsFor(st)
			if !ok {
				return Errorf("die: the jig for %s has no bindings for %s", b.view, st)
			}
			e.view = &Viewing{Src: src, At: sat, Binds: binds, Vtype: m.View.Type}
			if detached != nil {
				e.through = &Viewing{Src: v.Src, At: e.located(), Binds: binds, Vtype: m.View.Type}
			}
		}
		val, err := e.valueAt(v, nil, elemType)
		if err != nil {
			return err
		}
		sd := Describe(elemType)
		for _, k := range keys {
			e.key = append(e.key, sd.Field(k).keyValue(val.FieldByIndex(sd.Field(k).index)).Interface())
		}
		out = append(out, e)
		return nil
	}
	from := func(m *Member, at Path) error {
		if m.Expr != "" {
			matches, err := v.Src.find(at, m.Expr)
			if err != nil {
				return err
			}
			for _, p := range matches {
				p = v.keyed(b, m, p)
				if err := add(m, p, -1, nil); err != nil {
					return err
				}
			}
			return nil
		}
		if m.Single {
			has, err := v.Src.has(at)
			if err != nil {
				return err
			}
			if has {
				if err := add(m, at, -1, nil); err != nil {
					return err
				}
			}
			return nil
		}
		lt := v.Src.typeAt(at)
		if lt == nil {
			lt = reflect.SliceOf(elemType)
		}
		list, err := v.Src.valueAt(at, lt)
		if err != nil {
			return err
		}
		listKeys := v.Src.listKeys(at, keys)
		if len(listKeys) == 0 {
			// an atomic list's elements are found by index
			wires := v.Src.presence(at, nil, nil).elems(nil, list)
			for j := range list.Len() {
				if err := add(m, at, j, &Holder{Base: DeepCopy(list.Index(j)), Wire: wires[j], Mutable: true}); err != nil {
					return err
				}
			}
			return nil
		}
		// a key the list repeats is one element, that which it reads
		unique := UniqueElems(list, listKeys)
		n := list.Len()
		if unique != nil {
			n = len(unique)
		}
		for j := range n {
			el := list.Index(j)
			if unique != nil {
				el = list.Index(unique[j])
			}
			if err := add(m, at.child(KeyStepOf(el.Type(), listKeys, el)), -1, nil); err != nil {
				return err
			}
		}
		return nil
	}
	for i := range b.agg.Members {
		m := &b.agg.Members[i]
		// a source within every element of a list is one in each
		ats, err := v.Src.locations(v.At.join(m.Src))
		if err != nil {
			return nil, err
		}
		for _, at := range ats {
			if err := from(m, at); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// find returns the elements whose key matches a view key step.
func (v *Viewing) find(b Binding, s Step) ([]element, error) {
	elements, err := v.elements(b)
	if err != nil {
		return nil, err
	}
	var out []element
	for _, e := range elements {
		if reflect.DeepEqual(e.key, s.vals) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (v *Viewing) readAggregate(b Binding, rest Path) (reflect.Value, error) {
	t := TypeAt(v.Vtype, b.view.join(rest))
	if len(rest) == 0 {
		elements, err := v.elements(b)
		if err != nil {
			return reflect.Value{}, err
		}
		elemType := t.Elem()
		list := reflect.MakeSlice(t, 0, 0)
		for _, e := range elements {
			val, err := e.valueAt(v, nil, elemType)
			if err != nil {
				return reflect.Value{}, err
			}
			list = reflect.Append(list, val)
		}
		if list.Len() == 0 {
			return reflect.Zero(t), nil
		}
		return list, nil
	}
	if rest[0].kind != stepKey {
		panic(Errorf("die: an aggregate list is addressed by key, not %s", rest[0]))
	}
	found, err := v.find(b, rest[0])
	if err != nil {
		return reflect.Value{}, err
	}
	switch len(found) {
	case 0:
		val := newElem(TypeAt(v.Vtype, b.view).Elem(), rest[0])
		for _, s := range rest[1:] {
			if val, err = descend(val, s); err != nil {
				return reflect.Value{}, err
			}
		}
		return adapt(DeepCopy(val), t), nil
	case 1:
		return found[0].valueAt(v, rest[1:], t)
	default:
		return reflect.Value{}, v.duplicate(b, rest[0], found)
	}
}

func (v *Viewing) hasAggregate(b Binding, rest Path) (bool, error) {
	if len(rest) == 0 {
		elements, err := v.elements(b)
		return len(elements) > 0, err
	}
	found, err := v.find(b, rest[0])
	if err != nil {
		return false, err
	}
	switch len(found) {
	case 0:
		return false, nil
	case 1:
		return found[0].has(v, rest[1:])
	default:
		return false, v.duplicate(b, rest[0], found)
	}
}

// presenceOfAggregate returns the presence of an aggregate, of that of its
// elements, or of one of them.
func (v *Viewing) presenceOfAggregate(b Binding, rest Path) *pnode {
	at := b.view.join(rest)
	if len(rest) > 0 {
		found, err := v.find(b, rest[0])
		if err != nil || len(found) != 1 {
			return nil
		}
		return found[0].presence(v, rest[1:], TypeAt(v.Vtype, at), v.fieldAt(at))
	}
	elements, err := v.elements(b)
	if err != nil {
		return nil
	}
	elem := TypeAt(v.Vtype, at).Elem()
	wires := make([]*pnode, len(elements))
	list := reflect.MakeSlice(reflect.SliceOf(elem), 0, len(elements))
	for i, e := range elements {
		val, err := e.valueAt(v, nil, elem)
		if err != nil {
			return nil
		}
		list, wires[i] = reflect.Append(list, val), e.presence(v, nil, elem, nil)
	}
	return listWire(v.fieldAt(at), list, wires)
}

func (v *Viewing) writeAggregate(b Binding, rest Path, n *Onode) error {
	if len(rest) == 0 {
		if n.Op == OpSet {
			return v.setAggregate(b, n)
		}
		panic(Errorf("die: %s is an aggregate of %s; write its elements, not the whole list", b.view, describeMembers(v.lists(b, true))))
	}
	if rest[0].kind != stepKey {
		panic(Errorf("die: an aggregate list is addressed by key, not %s", rest[0]))
	}
	found, err := v.find(b, rest[0])
	if err != nil {
		return err
	}
	switch len(found) {
	case 0:
		return v.create(b, rest, n)
	case 1:
		e := found[0]
		if len(rest) == 1 && n.Op == OpClear {
			return e.remove(v)
		}
		at := b.view.join(rest)
		return e.write(v, rest[1:], n, TypeAt(v.Vtype, at), v.fieldAt(at))
	default:
		return v.duplicate(b, rest[0], found)
	}
}

// setAggregate writes an aggregate's list as writes of each of its elements that
// differs, and then puts those that are of the same source list in its order.
func (v *Viewing) setAggregate(b Binding, n *Onode) error {
	before, err := v.readAggregate(b, nil)
	if err != nil {
		return err
	}
	after := n.Val
	if after.IsNil() {
		after = reflect.MakeSlice(after.Type(), 0, 0)
	}
	fd := v.fieldAt(b.view)
	if LastElems(after, fd.Keys) != nil {
		return Errorf("die: %s can't have two elements with a key: its elements are of %s", b.view, describeMembers(v.lists(b, true)))
	}
	d, err := diffElems(nil, nil, nest(b.view, v.presenceOfAggregate(b, nil)), n.Wire, b.view, fd, before, after, Given, &placing{})
	if err != nil {
		return err
	}
	if err := v.replay(NodeAt(d, b.view), b.view); err != nil {
		return err
	}
	return v.arrange(b, fd, after)
}

// arrange puts the elements of an aggregate that are of the same source list in
// the order that they have in list. Those of one source list are always before
// or after those of another, as the aggregate has them.
func (v *Viewing) arrange(b Binding, fd *FieldDesc, list reflect.Value) error {
	place := make(map[string]int, list.Len())
	for i := range list.Len() {
		place[elemStep(fd, list.Index(i)).id()] = i
	}
	elements, err := v.elements(b)
	if err != nil {
		return err
	}
	elem := TypeAt(v.Vtype, b.view).Elem()
	type slot struct {
		e     element
		place int
	}
	var lists []Path
	slots := map[string][]slot{}
	for _, e := range elements {
		at := e.located()
		if len(at) == 0 || at[len(at)-1].kind != stepKey && at[len(at)-1].kind != stepIndex {
			// a single value
			continue
		}
		at = at[:len(at)-1]
		if slots[at.String()] == nil {
			lists = append(lists, at)
		}
		slots[at.String()] = append(slots[at.String()], slot{e, place[KeyStep(elem, fd.Keys, e.key).id()]})
	}
	for _, at := range lists {
		s := slots[at.String()]
		less := func(a, b slot) int { return a.place - b.place }
		if slices.IsSortedFunc(s, less) {
			continue
		}
		t := v.Src.typeAt(at)
		if t == nil {
			t = anyType
		}
		l, err := v.Src.valueAt(at, t)
		if err != nil {
			return err
		}
		if l = DeepCopy(l); l.Kind() == reflect.Interface {
			l = l.Elem()
		}
		keys := v.Src.listKeys(at, v.keys(b))
		var sfd *FieldDesc
		var wires []*pnode
		if t != anyType {
			if len(keys) > 0 {
				sfd = &FieldDesc{Kind: KindListMap, Keys: keys}
			}
			wires = v.Src.presence(at, nil, nil).elems(sfd, l)
		}
		index := make([]int, len(s))
		for i, s := range s {
			last := s.e.located()[len(at)]
			if index[i] = last.index; last.kind == stepKey {
				if index[i], err = FindElem(l, last); err != nil {
					return err
				}
			}
		}
		to := slices.Clone(index)
		slices.Sort(to)
		order := make([]int, len(s))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int { return less(s[a], s[b]) })
		out := reflect.MakeSlice(l.Type(), l.Len(), l.Len())
		reflect.Copy(out, l)
		moved := slices.Clone(wires)
		for i, from := range order {
			out.Index(to[i]).Set(l.Index(index[from]))
			if wires != nil {
				moved[to[i]] = wires[index[from]]
			}
		}
		if err := v.Src.write(at, &Onode{Op: OpSet, Val: out, Wire: listWire(sfd, out, moved)}, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// keyed returns the path of an element an expression matched in a list of
// an untyped source by index, which the source finds by key, as the view's
// keys say: the element's, of its own fields, or of those an element jig
// binds each key to, when it binds it to a field of the element. An element
// that can't be found by key, as of a jig binding a key deeper, is found by
// index.
func (v *Viewing) keyed(b Binding, m *Member, p Path) Path {
	n := len(p)
	if n == 0 || p[n-1].kind != stepIndex || v.Src.typeAt(p[:n-1]) != nil {
		return p
	}
	keys := v.keys(b)
	raw, err := v.Src.valueAt(p, anyType)
	if err != nil || len(keys) == 0 {
		return p
	}
	obj, ok := raw.Interface().(map[string]any)
	if !ok {
		return p
	}
	fields := keys
	if m.View != nil {
		binds, ok := m.View.BindingsFor(nil)
		if !ok {
			return p
		}
		fields = make([]string, len(keys))
		for i, k := range keys {
			for _, vb := range binds {
				if len(vb.view) == 1 && vb.view[0].kind == stepField && vb.view[0].name == k &&
					len(vb.src) == 1 && vb.src[0].kind == stepField && vb.tf == nil {
					fields[i] = vb.src[0].name
				}
			}
			if fields[i] == "" {
				return p
			}
		}
	}
	elem := TypeAt(v.Vtype, b.view).Elem()
	vals := make([]any, len(keys))
	for i, k := range keys {
		kv, err := fromUnstructured(obj[fields[i]], Describe(elem).Field(k).Typ)
		if err != nil {
			return p
		}
		vals[i] = kv.Interface()
	}
	if m.View != nil {
		// the source's key fields aren't the view's: matched as they are
		return p[:n-1].child(Step{kind: stepKey, keys: fields, vals: vals})
	}
	return p[:n-1].child(KeyStep(elem, keys, vals))
}

// lists are the members that are lists, optionally including those whose
// elements are presented by a view.
func (v *Viewing) lists(b Binding, viewed bool) []*Member {
	var out []*Member
	for i := range b.agg.Members {
		m := &b.agg.Members[i]
		// the matches of an expression are elements, not a list to add to, and
		// a list in every element of another is several
		if !m.Single && m.Expr == "" && !OfEach(m.Src) && (viewed || m.View == nil) {
			out = append(out, m)
		}
	}
	return out
}

// create adds an element, which is only possible when exactly one source
// list could take it.
func (v *Viewing) create(b Binding, rest Path, n *Onode) error {
	if n.Op == OpClear && len(rest) == 1 {
		// removing an element that isn't there
		return nil
	}
	candidates := v.lists(b, true)
	for _, m := range candidates {
		if at := v.At.join(m.Src); v.home != nil && samePath(at, v.home) {
			candidates = []*Member{m}
			break
		}
	}
	if len(candidates) == 0 {
		panic(Errorf("die: can't add %s%s: no source list takes new elements", b.view, rest[0]))
	}
	if len(candidates) != 1 {
		panic(Errorf("die: adding %s%s is ambiguous: it could go to %s", b.view, rest[0], describeMembers(candidates)))
	}
	m := candidates[0]
	at := v.At.join(m.Src)
	if m.View != nil {
		return v.createVia(b, m, at, rest, n)
	}
	if len(v.Src.listKeys(at, v.keys(b))) > 0 {
		vp := b.view.join(rest)
		return v.Src.write(at.child(rest[0]).join(rest[1:]), n, TypeAt(v.Vtype, vp), v.fieldAt(vp))
	}
	// a new element of an atomic list is appended to it
	list, err := v.Src.valueAt(at, nil)
	if err != nil {
		return err
	}
	el := &Holder{Base: newElem(list.Type().Elem(), rest[0]), Mutable: true}
	if err := (HolderSource{H: el}).write(rest[1:], n, nil, nil); err != nil {
		return err
	}
	return v.appendTo(at, list, el)
}

// appendTo writes an atomic list at a path of the source with a new element
// after those it has.
func (v *Viewing) appendTo(at Path, list reflect.Value, el *Holder) error {
	ev, err := el.Materialize()
	if err != nil {
		return err
	}
	e := Elems{List: DeepCopy(list)}
	if w := v.Src.presence(at, nil, nil); w != nil {
		e.wires = w.elems(nil, list)
	}
	var ew *pnode
	if el.Ov.wired() {
		ew = el.presence(nil)
	}
	e.append(adapt(ev, list.Type().Elem()), ew)
	return v.Src.write(at, &Onode{Op: OpSet, Val: e.List, Wire: listWire(nil, e.List, e.wires)}, nil, nil)
}

// createVia adds an element to a source list whose elements a jig
// presents: a new element of the source's type, written through the jig, of
// the element's keys and then what's written, added to the list by its own
// keys, or appended, of a list without them. What the jig doesn't bind of
// the element written isn't in the source's element: it has no place there.
func (v *Viewing) createVia(b Binding, m *Member, at Path, rest Path, n *Onode) error {
	lt := v.Src.typeAt(at)
	if lt == nil {
		return Errorf("die: the elements of %s are presented by a jig, which needs a typed source", b.view)
	}
	st := Deref(Deref(lt).Elem())
	binds, ok := m.View.BindingsFor(st)
	if !ok {
		return Errorf("die: the jig for %s has no bindings for %s", b.view, st)
	}
	el := &Holder{Base: reflect.New(st).Elem(), Mutable: true}
	ev := &Viewing{Src: HolderSource{H: el}, Binds: binds, Vtype: m.View.Type}
	elemType := TypeAt(v.Vtype, b.view).Elem()
	if err := ev.write(nil, &Onode{Op: OpSet, Val: newElem(elemType, rest[0])}); err != nil {
		return err
	}
	if err := ev.write(rest[1:], n); err != nil {
		return err
	}
	sv, err := el.Materialize()
	if err != nil {
		return err
	}
	if keys := v.Src.listKeys(at, nil); len(keys) > 0 {
		var w *pnode
		if el.Ov.wired() {
			w = el.presence(nil)
		}
		return v.Src.write(at.child(KeyStepOf(st, keys, sv)), &Onode{Op: OpSet, Val: sv, Wire: w}, nil, nil)
	}
	list, err := v.Src.valueAt(at, nil)
	if err != nil {
		return err
	}
	return v.appendTo(at, list, el)
}

// CheckElements returns an error if two elements of an aggregate have the same
// key, of two sources, or of one whose elements have none, which nothing says
// which of to read or write.
func (v *Viewing) CheckElements() error {
	for _, b := range v.Binds {
		if b.agg == nil {
			continue
		}
		elements, err := v.elements(b)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, e := range elements {
			s := KeyStep(TypeAt(v.Vtype, b.view).Elem(), v.keys(b), e.key)
			if seen[s.id()] {
				return repeated{at: b.view, step: s}.err()
			}
			seen[s.id()] = true
		}
	}
	return nil
}

func (v *Viewing) duplicate(b Binding, s Step, found []element) error {
	var ms []*Member
	for _, e := range found {
		ms = append(ms, e.member)
	}
	return Errorf("die: %s%s is ambiguous: it is in %s", b.view, s, describeMembers(ms))
}
