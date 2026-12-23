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
// by its index: it is read and written as a detached copy, and a change is
// written back as the whole list, as befits an atomic list.
type element struct {
	member *Member
	// at is the element's location in the source, or for an element of an
	// atomic list, the list's
	at Path
	// index and detached locate an element of an atomic list
	index    int
	detached *Holder
	// view presents the element, for members with an element view
	view *Viewing
	key  []any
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

func (e element) write(v *Viewing, rest Path, o Op, val reflect.Value, t reflect.Type) error {
	switch {
	case e.view != nil:
		return e.view.write(rest, o, val)
	case e.detached == nil:
		return v.writeSource(e.at.join(rest), o, val, t)
	}
	if _, err := e.detached.Write(nil, rest, SetOp(o, val), o != OpClear); err != nil {
		return err
	}
	list, err := v.Src.valueAt(e.at, nil)
	if err != nil {
		return err
	}
	el, err := e.detached.Materialize()
	if err != nil {
		return err
	}
	list = DeepCopy(list)
	list.Index(e.index).Set(adapt(el, list.Type().Elem()))
	return v.writeSource(e.at, OpSet, list, nil)
}

// remove removes the element from its list, or clears a single value.
func (e element) remove(v *Viewing) error {
	if e.detached == nil {
		return v.writeSource(e.at, OpClear, reflect.Value{}, nil)
	}
	list, err := v.Src.valueAt(e.at, nil)
	if err != nil {
		return err
	}
	out := reflect.MakeSlice(list.Type(), 0, list.Len()-1)
	out = reflect.AppendSlice(out, list.Slice(0, e.index))
	out = reflect.AppendSlice(out, list.Slice(e.index+1, list.Len()))
	return v.writeSource(e.at, OpSet, DeepCopy(out), nil)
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
			for j := range list.Len() {
				if err := add(m, at, j, &Holder{Base: DeepCopy(list.Index(j)), Mutable: true}); err != nil {
					return err
				}
			}
			return nil
		}
		for j := range list.Len() {
			el := list.Index(j)
			sd := Describe(el.Type())
			vals := make([]any, len(listKeys))
			for k, key := range listKeys {
				vals[k] = el.FieldByIndex(sd.Field(key).index).Interface()
			}
			if err := add(m, at.child(KeyStep(el.Type(), listKeys, vals)), -1, nil); err != nil {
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

func (v *Viewing) writeAggregate(b Binding, rest Path, o Op, val reflect.Value) error {
	if len(rest) == 0 {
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
		return v.create(b, rest, o, val)
	case 1:
		e := found[0]
		if len(rest) == 1 && o == OpClear {
			return e.remove(v)
		}
		return e.write(v, rest[1:], o, val, TypeAt(v.Vtype, b.view.join(rest)))
	default:
		return v.duplicate(b, rest[0], found)
	}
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
func (v *Viewing) create(b Binding, rest Path, o Op, val reflect.Value) error {
	if o == OpClear && len(rest) == 1 {
		// removing an element that isn't there
		return nil
	}
	candidates := v.lists(b, true)
	if len(candidates) == 0 {
		panic(Errorf("die: can't add %s%s: no source list takes new elements", b.view, rest[0]))
	}
	if len(candidates) != 1 {
		panic(Errorf("die: adding %s%s is ambiguous: it could go to %s", b.view, rest[0], describeMembers(candidates)))
	}
	m := candidates[0]
	at := v.At.join(m.Src)
	if m.View != nil {
		return v.createVia(b, m, at, rest, o, val)
	}
	if len(v.Src.listKeys(at, v.keys(b))) > 0 {
		return v.writeSource(at.child(rest[0]).join(rest[1:]), o, val, TypeAt(v.Vtype, b.view.join(rest)))
	}
	// a new element of an atomic list is appended to it
	list, err := v.Src.valueAt(at, nil)
	if err != nil {
		return err
	}
	el := &Holder{Base: newElem(list.Type().Elem(), rest[0]), Mutable: true}
	if _, err := el.Write(nil, rest[1:], SetOp(o, val), o != OpClear); err != nil {
		return err
	}
	ev, err := el.Materialize()
	if err != nil {
		return err
	}
	out := reflect.Append(DeepCopy(list), adapt(ev, list.Type().Elem()))
	return v.writeSource(at, OpSet, out, nil)
}

// createVia adds an element to a source list whose elements a jig
// presents: a new element of the source's type, written through the jig, of
// the element's keys and then what's written, added to the list by its own
// keys, or appended, of a list without them. What the jig doesn't bind of
// the element written isn't in the source's element: it has no place there.
func (v *Viewing) createVia(b Binding, m *Member, at Path, rest Path, o Op, val reflect.Value) error {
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
	if err := ev.write(nil, OpSet, newElem(elemType, rest[0])); err != nil {
		return err
	}
	if err := ev.write(rest[1:], o, val); err != nil {
		return err
	}
	sv, err := el.Materialize()
	if err != nil {
		return err
	}
	if keys := v.Src.listKeys(at, nil); len(keys) > 0 {
		return v.writeSource(at.child(KeyStepOf(st, keys, sv)), OpSet, sv, nil)
	}
	list, err := v.Src.valueAt(at, nil)
	if err != nil {
		return err
	}
	out := reflect.Append(DeepCopy(list), adapt(sv, list.Type().Elem()))
	return v.writeSource(at, OpSet, out, nil)
}

func (v *Viewing) duplicate(b Binding, s Step, found []element) error {
	var ms []*Member
	for _, e := range found {
		ms = append(ms, e.member)
	}
	return Errorf("die: %s%s is ambiguous: it is in %s", b.view, s, describeMembers(ms))
}
