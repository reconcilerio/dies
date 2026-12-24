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

// Package core is the engine of dies: the state a die holds, the overlay of
// intent, paths, schemas, the codec, patches, diffs and views' runtime. Its
// names are exported for the die packages, not for users.
package core

import (
	"reflect"
	"slices"
)

var ErrImmutable = Errorf("die: an immutable die can't be written; write within DieStamp, or to a DieMutable copy")

var ErrImmutableChild = Errorf("die: cannot mutate through a child of an immutable die, mutate inside DieStamp instead")

// holder is the state of a root object. Child dies share their root's holder
// and address into it by path.
type Holder struct {
	// base is the fed or decoded value. It is never mutated.
	Base reflect.Value
	// ov is the intent recorded on top of base.
	Ov *Onode
	// wire is the presence of the base's values, when it was decoded, and the
	// fields its type doesn't have
	Wire    *pnode
	Mutable bool
	// view is set for a view, whose reads and writes go to its source
	View *Viewing
	// Schema is an unstructured value's structure, from a server's OpenAPI
	// schema, if it's known. It's part of the die, not its value: feeding
	// and copying the die keep it.
	Schema *Schema
	// root makes the root die over this holder, as the first die made at its
	// root, which knows its type, records it
	root func(*Holder) any
	// observers are called when what they observe changes: see Observe
	observers []*observing
	// notifying is how deep observers are cascading
	notifying int
	// holding is how many atomic stamps hold notifications back, and
	// pending the paths written while they do
	holding int
	pending []Path
	// leads are the keys that elements had before they were renamed, which the
	// overlay doesn't know of, and renaming what they are once the write being
	// made is: see leads.go
	leads    []lead
	renaming *[]lead
	// lineage is the holder's identity, and its source's: see ID
	lineage lineage
}

// SetRoot records how to make the root die over the holder, unless it's
// recorded.
func (h *Holder) SetRoot(root func(*Holder) any) {
	if h.root == nil {
		h.root = root
	}
}

// Root returns the root die over the holder, or nil if none was made.
func (h *Holder) Root() any {
	if h.root == nil {
		return nil
	}
	return h.root(h)
}

// valueAt returns a private copy of the value at p: base with the overlay
// applied. Only the overlay along p and below it is consulted.
func (h *Holder) ValueAt(p Path) (reflect.Value, error) {
	if err := One(p); err != nil {
		return reflect.Value{}, err
	}
	if q, last := p.flat(); len(q) != len(p) {
		v, err := h.ValueAt(q)
		if err != nil || last == nil {
			return v, err
		}
		return inlined(v, *last), nil
	}
	p = h.led(p)
	if h.View != nil {
		return h.View.valueAt(p)
	}
	if k := p.indexed(); k >= 0 {
		e, err := h.element(p[:k+1])
		if err != nil {
			return reflect.Value{}, err
		}
		if e != nil {
			return e.ValueAt(p[k+1:])
		}
		return reflect.Zero(TypeAt(h.Base.Type(), p)), nil
	}
	src := h.Base
	n := h.Ov
	for _, s := range p {
		var err error
		if src, err = n.down(readOp(src, n), s); err != nil {
			return reflect.Value{}, err
		}
		n = n.kid(s)
	}
	src = readOp(src, n)
	out := DeepCopy(src)
	if n != nil {
		if err := applyKids(out, n); err != nil {
			return reflect.Value{}, err
		}
	}
	return out, nil
}

// peek is [Holder.ValueAt] of a flat path, to only read: it isn't copied where
// no intent is within it.
func (h *Holder) peek(p Path) (reflect.Value, error) {
	n := h.Ov
	for _, s := range p {
		n = n.kid(s)
	}
	if h.View == nil && p.indexed() < 0 && (n == nil || n.bare()) {
		return h.below(p)
	}
	return h.ValueAt(p)
}

func (h *Holder) Has(p Path) (bool, error) {
	if err := One(p); err != nil {
		return false, err
	}
	if q, last := p.flat(); len(q) != len(p) {
		if last == nil {
			return h.Has(q)
		}
		// an inlined struct is there if any of its fields is
		for _, fd := range Describe(last.inline).Fields {
			has, err := h.Has(q.child(FieldStep(fd.Wire)))
			if err != nil || has {
				return has, err
			}
		}
		return false, nil
	}
	p = h.led(p)
	if h.View != nil {
		return h.View.has(p)
	}
	if k := p.indexed(); k >= 0 {
		e, err := h.element(p[:k+1])
		if err != nil || e == nil {
			return false, err
		}
		return e.Has(p[k+1:])
	}
	n := h.Ov
	for _, s := range p {
		if n == nil {
			break
		}
		if n.removes() {
			return false, nil
		}
		n = n.kid(s)
	}
	if n != nil {
		switch {
		case n.removes():
			return false, nil
		case n.Op == OpSet || n.Op == OpEmpty, creates(n):
			return true, nil
		}
	}
	if len(p) > 0 {
		last := p[len(p)-1]
		switch last.kind {
		case stepKey:
			l, err := h.peek(p[:len(p)-1])
			if err != nil {
				return false, err
			}
			i, err := FindElem(l, last)
			return i >= 0, err
		case stepMapKey, stepField:
			// the intent for p, and so its siblings', doesn't say
			m, err := h.below(p[:len(p)-1])
			if err != nil {
				return false, err
			}
			for m.Kind() == reflect.Interface && !m.IsNil() {
				m = m.Elem()
			}
			if m.Kind() == reflect.Map {
				if m.IsNil() {
					return false, nil
				}
				v := m.MapIndex(reflect.ValueOf(last.name).Convert(m.Type().Key()))
				return v.IsValid() && (v.Kind() != reflect.Interface || !v.IsNil()), nil
			}
		}
	}
	return h.present(p)
}

// write records intent at at+rel. Writes to a mutable holder are made in
// place. An immutable root returns a new holder, while an immutable child
// cannot be written.
//
// A value written may not give a list map a key twice that it didn't have
// twice already.
func (h *Holder) Write(at, rel Path, fn func(*Onode) *Onode, union bool) (*Holder, error) {
	return h.write(at, rel, fn, union, false)
}

// WriteHeld is [Holder.Write] of a value that was fed, or that another die
// holds, whose list maps are kept as they are, with any key they have twice.
func (h *Holder) WriteHeld(at, rel Path, fn func(*Onode) *Onode, union bool) (*Holder, error) {
	return h.write(at, rel, fn, union, true)
}

func (h *Holder) write(at, rel Path, fn func(*Onode) *Onode, union, held bool) (*Holder, error) {
	if OfEach(at) || OfEach(rel) {
		return nil, One(at.join(rel))
	}
	if q, last := at.join(rel).flat(); last != nil {
		panic(Errorf("die: %s is a struct inlined in %s: write its fields, as WriteInline does", last.inline, q))
	}
	at, rel = h.ledTo(at, rel)
	if h.View != nil {
		n := fn(&Onode{})
		full := at.join(rel)
		if err := h.View.write(full, n); err != nil {
			return h, err
		}
		if len(h.leads) > 0 || full.keyed() {
			h.leads = h.leadsAfter(intentAt(full, n), full)
		}
		return h, h.Notify(full.unkeyed())
	}
	if !h.Mutable && len(at) > 0 {
		// the types don't allow it: an immutable die's handles don't write
		panic(ErrImmutableChild)
	}
	full := at.join(rel)
	if k := full.indexed(); k >= 0 {
		return h.writeElement(at, full, k, fn, union, held)
	}
	ov := h.Ov
	// what the write may change: a union's members are siblings
	written := full
	if union {
		var err error
		var changed Path
		if ov, changed, err = h.clearUnionSiblings(ov, full, fn); err != nil {
			return nil, err
		}
		if changed != nil {
			written = changed
		}
	}
	if TypeAt(h.Base.Type(), full).Kind() == reflect.Interface {
		h.checkShape(full)
		// values written into an unstructured value take unstructured form
		var convErr error
		ov = with(ov, full, func(n *Onode) *Onode {
			n = fn(n)
			if n.Op == OpSet && n.Val.IsValid() {
				u, err := ToUnstructured(n.Val)
				if err != nil {
					convErr = err
					return n
				}
				n.Val = reflect.ValueOf(u)
			}
			return n
		})
		if convErr != nil {
			return nil, convErr
		}
		return h.replace(at, written, ov)
	}
	// neither a value written whole, nor an element whose key a write
	// changes, may repeat a key
	if n := fn(&Onode{}); n.Op == OpSet && !held {
		if err := h.checkWritten(full, n.Val); err != nil {
			return nil, err
		}
	}
	ov = with(ov, full, fn)
	if err := h.CheckRekeyed(ov, full); err != nil {
		return nil, err
	}
	return h.replace(at, written, ov)
}

// list returns a private copy of the list at p, or an invalid value when
// there is none.
func (h *Holder) list(p Path) (reflect.Value, error) {
	l, err := h.ValueAt(p)
	if err != nil {
		return reflect.Value{}, err
	}
	for l.Kind() == reflect.Interface || l.Kind() == reflect.Pointer {
		if l.IsNil() {
			return reflect.Value{}, nil
		}
		l = l.Elem()
	}
	if l.Kind() != reflect.Slice {
		return reflect.Value{}, nil
	}
	return l, nil
}

// element returns a detached holder of the list element that p, ending in an
// index step, selects, or nil when the list has no such element.
func (h *Holder) element(p Path) (*Holder, error) {
	l, err := h.list(p[:len(p)-1])
	if err != nil {
		return nil, err
	}
	i := p[len(p)-1].index
	if !l.IsValid() || i >= l.Len() {
		return nil, nil
	}
	out := &Holder{Base: l.Index(i), Mutable: true}
	if wires := h.wiresOf(p[:len(p)-1], l); wires != nil {
		out.Wire = wires[i]
	}
	return out, nil
}

// wiresOf returns the presence of each element of the list at p, l, or nil if
// it has none.
func (h *Holder) wiresOf(p Path, l reflect.Value) []*pnode {
	w := h.presence(p)
	if w == nil {
		return nil
	}
	return w.elems(listFieldAt(h.Base.Type(), p), l)
}

// presence returns the presence of the value at p, with that of the intent
// within it.
func (h *Holder) presence(p Path) *pnode {
	if q, last := p.flat(); last != nil {
		// an inlined struct is of its own fields of what inlines it
		w := h.presence(q)
		if w == nil {
			return nil
		}
		out := &pnode{loose: w.loose}
		for _, fd := range Describe(last.inline).Fields {
			s := FieldStep(fd.Wire)
			if w.kid(s) != nil {
				out.setKid(s, w.kid(s))
			} else if w.gone[s.id()] {
				out.setGone(s)
			}
		}
		return out
	} else {
		p = h.led(q)
	}
	if h.View != nil {
		return h.View.presence(p)
	}
	if k := p.indexed(); k >= 0 {
		e, err := h.element(p[:k+1])
		if err != nil || e == nil {
			return nil
		}
		return e.presence(p[k+1:])
	}
	n, w := h.at(p)
	if n != nil && !n.bare() {
		return CommitWire(w, n)
	}
	return n.wire(w)
}

// Presence is [Holder.presence], for the holder of a copy of the value.
func (h *Holder) Presence(p Path) *pnode { return h.presence(p) }

// Changed is [SetOp] of the value that code made of the one at p, keeping
// what is known only of the wire of what is still so of it.
func (h *Holder) Changed(p Path, before, after reflect.Value) func(*Onode) *Onode {
	w := Must(setWire(nil, after.Type(), before, after, h.presence(p), nil, Assigned))
	return SetOpWire(OpSet, after, w)
}

// at returns the intent at p, and the presence below it of the value there.
func (h *Holder) at(p Path) (*Onode, *pnode) {
	n, w := h.Ov, h.Wire
	for _, s := range p {
		w = n.wire(w)
		n, w = n.kid(s), n.downWire(w, s)
	}
	return n, w
}

// writeElement writes through the k-th step of full, an index step, by
// writing to a detached copy of the element and setting the whole list.
// Clearing the element itself removes it from the list.
func (h *Holder) writeElement(at, full Path, k int, fn func(*Onode) *Onode, union, held bool) (*Holder, error) {
	lp, i, rest := full[:k], full[k].index, full[k+1:]
	l, err := h.list(lp)
	if err != nil {
		return nil, err
	}
	if !l.IsValid() || i >= l.Len() {
		// a mistake in the code, as Remove's is: Len says how long the list is
		return nil, Errorf("die: writing %s: the list has %d elements", full[:k+1], lenOf(l))
	}
	// the list is set whole, of the presence its elements had, so that what
	// was on the wire of the others is kept, as of the element written
	els := Elems{List: l, wires: h.wiresOf(lp, l)}
	if len(rest) == 0 && fn(&Onode{}).removes() {
		out := reflect.MakeSlice(l.Type(), 0, l.Len()-1)
		els.List = reflect.AppendSlice(reflect.AppendSlice(out, l.Slice(0, i)), l.Slice(i+1, l.Len()))
		if els.wires != nil {
			els.wires = slices.Delete(els.wires, i, i+1)
		}
	} else {
		e := &Holder{Base: l.Index(i), Mutable: true}
		if els.wires != nil {
			e.Wire = els.wires[i]
		}
		if _, err := e.write(nil, rest, fn, union, held); err != nil {
			return nil, err
		}
		v, err := e.Materialize()
		if err != nil {
			return nil, err
		}
		l.Index(i).Set(v)
		if els.wires != nil {
			els.wires[i] = CommitWire(e.Wire, e.Ov)
		} else if e.Ov.wired() {
			els.wires = make([]*pnode, l.Len())
			els.wires[i] = CommitWire(nil, e.Ov)
		}
	}
	// the list is written at the same depth of at, so that writing through
	// a child of an immutable die is still refused
	if len(at) > k {
		at = lp
	}
	if len(h.leads) > 0 || Path(rest).keyed() {
		leads := h.leadsAfter(intentAt(full, fn(&Onode{})), full)
		if len(rest) == 0 && els.List.Len() != l.Len() {
			// those after the one removed have other indexes
			leads = slices.DeleteFunc(leads, func(l lead) bool { return l.list.hasPrefix(lp) })
		}
		h.renaming = &leads
		defer func() { h.renaming = nil }()
	}
	return h.writeElems(at, lp[len(at):], els, false, held)
}

// Replace replaces the overlay of a die at at, notifying observers of the
// change there.
func (h *Holder) Replace(at Path, ov *Onode) (*Holder, error) {
	if err := One(at); err != nil {
		return nil, err
	}
	at = Flat(at)
	return h.replace(at, at, ov)
}

// inlined returns the struct a value inlines, of an inline step, or its
// zero value, as of an embedded pointer that's nil.
func inlined(v reflect.Value, s Step) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.New(s.inline).Elem()
		}
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() != reflect.Struct {
		return reflect.New(s.inline).Elem()
	}
	f, err := v.FieldByIndexErr(s.fieldIndex)
	if err != nil {
		return reflect.New(s.inline).Elem()
	}
	for f.Kind() == reflect.Pointer {
		if f.IsNil() {
			return reflect.New(s.inline).Elem()
		}
		f = f.Elem()
	}
	return f
}

// WriteInline writes the whole of a struct another inlines, at a path whose
// last step is an inline step, as writes of each of its fields: set, of a
// field of v that isn't its zero value, or else cleared, as v hasn't it,
// leaving the fields of the struct inlining it, such as a volume's name,
// as they are. It reports false of another path, for the caller to write.
func (h *Holder) WriteInline(at Path, o Op, v reflect.Value) (bool, error) {
	q, last := at.flat()
	if last == nil {
		return false, nil
	}
	for v.IsValid() && v.Kind() == reflect.Pointer {
		if v.IsNil() {
			v = reflect.Value{}
			break
		}
		v = v.Elem()
	}
	for _, fd := range Describe(last.inline).Fields {
		var fv reflect.Value
		if o != OpClear && v.IsValid() {
			fv = v.FieldByIndex(fd.index)
		}
		op := SetOp(OpSet, fv)
		if !fv.IsValid() || fv.IsZero() {
			has, err := h.Has(q.child(FieldStep(fd.Wire)))
			if err != nil {
				return true, err
			}
			if !has {
				continue
			}
			op = SetOp(OpClear, reflect.Value{})
		}
		if _, err := h.Write(q, Path{FieldStep(fd.Wire)}, op, false); err != nil {
			return true, err
		}
	}
	return true, nil
}

// replace replaces the overlay of a die at at, notifying observers of a
// change at written.
func (h *Holder) replace(at, written Path, ov *Onode) (*Holder, error) {
	if len(h.observers) > 0 {
		written = renamedAlong(written, h.Ov, ov)
	}
	if h.View != nil {
		if err := h.View.replay(NodeAt(ov, at), at); err != nil {
			return h, err
		}
		if len(h.leads) > 0 || at.keyed() {
			h.leads = h.leadsAfter(ov, at)
		}
		return h, h.Notify(written.unkeyed())
	}
	if h.Mutable {
		return h, h.Commit(h.Base, ov, h.Wire, written)
	}
	if len(at) > 0 {
		panic(ErrImmutableChild)
	}
	out := &Holder{Base: h.Base, Ov: ov, Wire: h.Wire, Schema: h.Schema}
	out.ObserversOf(h, nil)
	return out, nil
}

// clearUnionSiblings clears the present members of every union the path
// writes into, so setting one member removes the others. In a discriminated
// union, writing into a member also sets the discriminator to the member's
// value, and setting the discriminator clears the members of other values,
// as the server's union normalization did. It returns the shallowest struct
// whose fields it changed, or nil.
func (h *Holder) clearUnionSiblings(ov *Onode, p Path, fn func(*Onode) *Onode) (*Onode, Path, error) {
	t := h.Base.Type()
	var changed Path
	touch := func(i int) {
		if changed == nil || i < len(changed) {
			changed = p[:i:i]
		}
	}
	has := func(sp Path) (bool, error) {
		return (&Holder{Base: h.Base, Ov: ov}).Has(sp)
	}
	clear := func(i int, sib *FieldDesc) error {
		sp := p[:i].child(FieldStep(sib.Wire))
		present, err := has(sp)
		if err != nil {
			return err
		}
		if present {
			ov = with(ov, sp, SetOp(OpClear, reflect.Value{}))
			touch(i)
		}
		return nil
	}
	for i, s := range p {
		t = Deref(t)
		if t.Kind() != reflect.Struct {
			// unions are only declared on structs
			t = TypeAt(t, Path{s})
			continue
		}
		switch s.kind {
		case stepField:
			sd := Describe(t)
			fd := sd.Field(s.name)
			if fd.Union != "" {
				for _, sib := range sd.Fields {
					if sib == fd || sib.Union != fd.Union {
						continue
					}
					if err := clear(i, sib); err != nil {
						return nil, nil, err
					}
				}
				for _, disc := range sd.Fields {
					if disc.Discriminator != fd.Union {
						continue
					}
					dp := p[:i].child(FieldStep(disc.Wire))
					cur, err := (&Holder{Base: h.Base, Ov: ov}).ValueAt(dp)
					if err != nil {
						return nil, nil, err
					}
					if discriminatorOf(cur) != fd.Discriminated {
						ov = with(ov, dp, SetOp(OpSet, discriminatorValue(disc.Typ, fd.Discriminated)))
						touch(i)
					}
				}
			}
			if fd.Discriminator != "" && i == len(p)-1 {
				if n := fn(&Onode{}); n.Op == OpSet {
					v := discriminatorOf(n.Val)
					for _, m := range sd.Fields {
						if m.Union != fd.Discriminator || m.Discriminated == v {
							continue
						}
						if err := clear(i, m); err != nil {
							return nil, nil, err
						}
					}
				}
			}
			t = fd.Typ
		default:
			t = t.Elem()
		}
	}
	return ov, changed, nil
}

// discriminatorOf returns a discriminator's value, a string or a pointer to
// one, or "" if it has none.
func discriminatorOf(v reflect.Value) string {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() != reflect.String {
		return ""
	}
	return v.String()
}

// discriminatorValue returns a discriminator of type t, a string or a
// pointer to one, holding s.
func discriminatorValue(t reflect.Type, s string) reflect.Value {
	v := reflect.New(Deref(t)).Elem()
	v.SetString(s)
	if t.Kind() == reflect.Pointer {
		return v.Addr()
	}
	return v
}

func (h *Holder) Materialize() (reflect.Value, error) {
	return h.ValueAt(nil)
}

func readOp(src reflect.Value, n *Onode) reflect.Value {
	if n == nil {
		return src
	}
	switch n.Op {
	case OpSet:
		if !n.Val.IsValid() {
			return reflect.Zero(src.Type())
		}
		return n.Val
	case OpClear:
		if n.Val.IsValid() {
			return n.Val
		}
		return reflect.Zero(src.Type())
	case OpEmpty:
		if n.Val.IsValid() {
			return n.Val
		}
		return emptyValue(src.Type())
	}
	return src
}

// descend reads one step down without copying. Missing values read as zero,
// and a missing list-map element reads as a zero element with its keys set.
//
// Within an unstructured value, a field step reads an object's key, and a key
// step reads the element of a list with those key fields.
func descend(src reflect.Value, s Step) (reflect.Value, error) {
	for src.Kind() == reflect.Pointer || src.Kind() == reflect.Interface {
		if src.IsNil() {
			if src.Kind() == reflect.Interface {
				return reflect.Zero(anyType), nil
			}
			src = reflect.Zero(src.Type().Elem())
		} else {
			src = src.Elem()
		}
	}
	if s.kind == stepField && src.Kind() == reflect.Map {
		s.kind = stepMapKey
	}
	// within an unstructured value, a step into a value of another kind, such
	// as a field of a string, reads as absent
	if !src.IsValid() || !stepsInto(src.Kind(), s.kind) {
		return reflect.Zero(anyType), nil
	}
	switch s.kind {
	case stepKey:
		i, err := FindElem(src, s)
		if err != nil {
			return reflect.Value{}, err
		}
		if i >= 0 {
			return src.Index(i), nil
		}
		return newElem(src.Type().Elem(), s), nil
	case stepMapKey:
		if !src.IsNil() {
			if v := src.MapIndex(reflect.ValueOf(s.name).Convert(src.Type().Key())); v.IsValid() {
				return v, nil
			}
		}
		return reflect.Zero(src.Type().Elem()), nil
	}
	return src.FieldByIndex(Describe(src.Type()).Field(s.name).index), nil
}

// stepsInto reports whether a step can step into a value of a kind: a field
// into a struct or an object, a key into a map, and a list element into a
// list.
func stepsInto(k reflect.Kind, s stepKind) bool {
	switch s {
	case stepField:
		return k == reflect.Struct || k == reflect.Map
	case stepMapKey:
		return k == reflect.Map
	case stepKey, stepIndex:
		return k == reflect.Slice
	}
	return false
}

// checkShape panics if a write at a path within an unstructured value would
// step into a value of another kind, such as a field of a string, which the
// value can't hold. A caller traversing unstructured content checks first,
// with Writable, as reflect's callers check a Kind.
func (h *Holder) checkShape(full Path) { Check(h.shapeError(full)) }

// shapeError returns the error checkShape panics with, or nil.
func (h *Holder) shapeError(full Path) error {
	src, n := h.Base, h.Ov
	for i, s := range full {
		src = readOp(src, n)
		for src.Kind() == reflect.Pointer && !src.IsNil() || src.Kind() == reflect.Interface && !src.IsNil() {
			src = src.Elem()
		}
		switch {
		case src.Kind() == reflect.Pointer:
			src = reflect.Zero(src.Type().Elem())
		case !src.IsValid() || src.Kind() == reflect.Interface:
			// a missing value is of the kind the intent within it creates, or
			// else the write; its elements by index are the write's to refuse
			if s.kind == stepIndex {
				return nil
			}
			switch {
			case i > 0 && full[i-1].kind == stepKey:
				// an element has its key, whether it's new or removed
				src = emptyFor(FieldStep(""))
			case n != nil && n.created().IsValid():
				src = n.created()
			default:
				src = emptyFor(s)
			}
		}
		if src.Kind() != reflect.Struct && !stepsInto(src.Kind(), s.kind) {
			return Errorf("die: %s is %s, which %s can't step into", full[:i], aKind(src), s)
		}
		if s.kind == stepIndex {
			// the element, as the intent of its key has it, or that it's past
			// the end, is a write's to check, by its index
			return nil
		}
		var err error
		if src, err = n.down(src, s); err != nil {
			return err
		}
		n = n.kid(s)
	}
	return nil
}

// CheckIntent returns an error if the holder's intent can't be over its value:
// if it is within an unstructured value of another kind, such as a field of
// what is now a string, or of a key that more than one element of a list now
// has. Only a value the intent wasn't written over, as one it's rebased onto,
// can refuse it.
func (h *Holder) CheckIntent() error { return checkIntent(h.Base, h.Ov, nil) }

func checkIntent(src reflect.Value, n *Onode, at Path) error {
	if n == nil || len(n.Order) == 0 {
		return nil
	}
	src = readOp(src, n)
	for src.Kind() == reflect.Pointer || src.Kind() == reflect.Interface {
		if src.IsNil() {
			return nil
		}
		src = src.Elem()
	}
	if !src.IsValid() {
		return nil
	}
	for _, id := range n.Order {
		s := n.keyStep(id)
		p := ChildPath(at, s)
		if src.Kind() != reflect.Struct && !stepsInto(src.Kind(), s.kind) {
			if s.kind == stepKey && n.Kids[id].removes() {
				// what isn't a list has no element to remove
				continue
			}
			return Errorf("die: the intent at %s doesn't fit the value: %s is of kind %s", p, at, unstructuredKind(src))
		}
		if err := checkRenamed(src, n, id, p); err != nil {
			return err
		}
		v, err := n.down(src, s)
		if err != nil {
			return err
		}
		if err := checkIntent(v, n.Kids[id], p); err != nil {
			return err
		}
	}
	return nil
}

// checkRenamed returns an error if the element with an id was renamed to a key
// that another element of the list now has.
func checkRenamed(src reflect.Value, n *Onode, id string, p Path) error {
	now := n.Kids[id].Key
	if now == nil || src.Kind() != reflect.Slice || n.Kids[now.id()] != nil {
		return nil
	}
	is, err := FindElem(src, *now)
	if err != nil || is < 0 {
		return err
	}
	was, err := FindElem(src, n.Steps[id])
	if err != nil || was < 0 {
		return err
	}
	return Errorf("die: the intent renames %s to %s, which the value has too", n.Steps[id], p)
}

// Writable returns the error a write at p would panic with for what is at
// p, or nil: a step into a value of another kind, such as a field of a
// string, a key more than one element of a list has, or an element past the
// end of its list. It writes nothing. A value a write can't convert, which
// isn't the location's, isn't checked.
func (h *Holder) Writable(p Path) error {
	if err := One(p); err != nil {
		return err
	}
	full := h.Led(p)
	if err := h.shapeError(full); err != nil {
		return err
	}
	for k, s := range full {
		if s.kind != stepIndex {
			continue
		}
		l, err := h.list(full[:k])
		if err != nil {
			return err
		}
		if !l.IsValid() || s.index >= l.Len() {
			return Errorf("die: writing %s: the list has %d elements", full[:k+1], lenOf(l))
		}
		// the rest is a write to the element, as writeElement makes it
		return (&Holder{Base: l.Index(s.index), Mutable: true}).Writable(full[k+1:])
	}
	return nil
}

// aKind names the kind of an unstructured value, with its article.
func aKind(v reflect.Value) string {
	if k := unstructuredKind(v); k != "object" {
		return "a " + k
	}
	return "an object"
}

// unstructuredKind names the kind of an unstructured value.
func unstructuredKind(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Map:
		return "object"
	case reflect.Slice:
		return "list"
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	}
	return "number"
}

func apply(dst reflect.Value, n *Onode) error {
	switch {
	case (n.Op == OpSet || n.Op == OpClear) && n.Val.IsValid():
		dst.Set(DeepCopy(n.Val))
	case n.Op == OpSet, n.Op == OpClear:
		dst.SetZero()
	case n.Op == OpEmpty && n.Val.IsValid():
		// an unstructured empty value says whether it is an object or a list
		dst.Set(DeepCopy(n.Val))
	case n.Op == OpEmpty:
		dst.Set(emptyValue(dst.Type()))
	}
	return applyKids(dst, n)
}

// applyKids applies the overlay below n onto dst, which must be a private,
// settable value.
func applyKids(dst reflect.Value, n *Onode) error {
	if n.bare() {
		return nil
	}
	if dst.Kind() == reflect.Interface {
		// an unstructured value: an object or a list, created when missing
		cur := dst.Elem()
		if !cur.IsValid() {
			if !creates(n) {
				return nil
			}
			cur = n.created()
		}
		tmp := reflect.New(cur.Type()).Elem()
		tmp.Set(cur)
		if err := applyKids(tmp, n); err != nil {
			return err
		}
		dst.Set(tmp)
		return nil
	}
	if dst.Kind() == reflect.Pointer {
		if dst.IsNil() {
			if !creates(n) {
				return nil
			}
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		dst = dst.Elem()
	}
	if k := dst.Kind(); n.Present && (k == reflect.Map || k == reflect.Slice) && dst.IsNil() {
		dst.Set(emptyValue(dst.Type()))
	}
	if n.Moved != nil && dst.Kind() == reflect.Slice {
		return applyRenamed(dst, n)
	}
	for _, id := range n.Order {
		k, s := n.Kids[id], n.Steps[id]
		if s.kind == stepField && dst.Kind() == reflect.Map {
			s.kind = stepMapKey
		}
		switch s.kind {
		case stepField:
			if err := apply(dst.FieldByIndex(Describe(dst.Type()).Field(s.name).index), k); err != nil {
				return err
			}
		case stepKey:
			i, last, count, err := findElems(dst, s)
			if err != nil {
				return err
			}
			if count > 1 {
				// a key the list has more than once: what is written to it
				// is written to the last, as it reads, and leaves it alone,
				// where the first was, as the server's apply does
				if k.idle() {
					continue
				}
				dst.Index(i).Set(dst.Index(last))
				if err := keepElem(dst, s, i); err != nil {
					return err
				}
			}
			if k.removes() {
				if i >= 0 {
					dst.Set(reflect.AppendSlice(dst.Slice(0, i), dst.Slice(i+1, dst.Len())))
				}
				continue
			}
			if i < 0 {
				dst.Set(reflect.Append(dst, newElem(dst.Type().Elem(), s)))
				i = dst.Len() - 1
			}
			if err := apply(dst.Index(i), k); err != nil {
				return err
			}
		case stepMapKey:
			key := reflect.ValueOf(s.name).Convert(dst.Type().Key())
			if k.removes() {
				if !dst.IsNil() {
					dst.SetMapIndex(key, reflect.Value{})
				}
				continue
			}
			if dst.IsNil() {
				dst.Set(reflect.MakeMap(dst.Type()))
			}
			v := reflect.New(dst.Type().Elem()).Elem()
			if cur := dst.MapIndex(key); cur.IsValid() {
				v.Set(cur)
			}
			if err := apply(v, k); err != nil {
				return err
			}
			dst.SetMapIndex(key, v)
		}
	}
	return nil
}

// created returns the empty unstructured value that intent within a missing one
// creates: a list, of an element's, or an object, of a field's. It is invalid
// if there is none but to remove elements, which a value of any kind takes.
func (n *Onode) created() reflect.Value {
	for _, id := range n.Order {
		if s := n.Steps[id]; s.kind != stepKey || !n.Kids[id].removes() {
			return emptyFor(s)
		}
	}
	if n.Present {
		return reflect.ValueOf(map[string]any{})
	}
	return reflect.Value{}
}

// emptyFor returns an empty unstructured value that a step can step into.
func emptyFor(s Step) reflect.Value {
	if s.kind == stepKey {
		return reflect.ValueOf([]any{})
	}
	return reflect.ValueOf(map[string]any{})
}

func creates(n *Onode) bool {
	if n.Present || len(n.Extra) > 0 {
		return true
	}
	for id, k := range n.Kids {
		if s := n.Steps[id]; s.kind != stepField {
			// an element, or a map's entry, is made by any write within it
			if !k.removes() {
				return true
			}
			continue
		}
		if k.Op == OpSet || k.Op == OpEmpty || creates(k) {
			return true
		}
	}
	return false
}

// FindElem finds the element of a list with a key, or -1: the last of them, if
// the list has the key more than once, as a map decoded of them would have.
//
// In an unstructured list whose elements' type isn't known, what a step
// matches may not be the list's key, so matching more than one is ambiguous.
func FindElem(list reflect.Value, s Step) (int, error) {
	_, last, _, err := findElems(list, s)
	return last, err
}

// findElems finds the elements of a list with a key: the first, the last, and
// how many there are.
func findElems(list reflect.Value, s Step) (first, last, count int, err error) {
	for list.Kind() == reflect.Interface && !list.IsNil() {
		list = list.Elem()
	}
	first, last = -1, -1
	if list.Kind() != reflect.Slice || s.fresh {
		return first, last, 0, nil
	}
	sd := elemDesc(list)
	dynamic := sd == nil
	for i := range list.Len() {
		match, err := s.matches(sd, list.Index(i))
		if err != nil {
			return -1, -1, 0, err
		}
		if !match {
			continue
		}
		if count++; count == 1 {
			first = i
		} else if dynamic && s.elem == nil {
			return -1, -1, 0, Errorf("die: %s is ambiguous: the list has it more than once", s)
		}
		last = i
	}
	return first, last, count, nil
}

// matches reports whether a list element, of a described type or
// unstructured if sd is nil, has a step's key.
func (s Step) matches(sd *structDesc, e reflect.Value) (bool, error) {
	if sd == nil {
		return matchesDynamic(e.Interface(), s)
	}
	for j, k := range s.keys {
		fd := sd.Field(k)
		if fd.keyValue(e.FieldByIndex(fd.index)).Interface() != s.vals[j] {
			return false, nil
		}
	}
	return true, nil
}

// elemDesc returns the description of the elements of a list, or nil if they are
// unstructured.
func elemDesc(list reflect.Value) *structDesc {
	if list.Type().Elem().Kind() == reflect.Interface {
		return nil
	}
	return Describe(list.Type().Elem())
}

// keepElem removes the elements of a list with a key, but that at an index
// before the others.
func keepElem(list reflect.Value, s Step, keep int) error {
	sd := elemDesc(list)
	n := keep + 1
	for i := n; i < list.Len(); i++ {
		match, err := s.matches(sd, list.Index(i))
		if err != nil {
			return err
		}
		if !match {
			list.Index(n).Set(list.Index(i))
			n++
		}
	}
	list.Set(list.Slice(0, n))
	return nil
}

// withKeyDefaults returns a copy of a list-map element with unset key fields
// defaulted.
func WithKeyDefaults(e reflect.Value, keys []string) reflect.Value {
	out := DeepCopy(e)
	sd := Describe(e.Type())
	for _, k := range keys {
		fd := sd.Field(k)
		f := out.FieldByIndex(fd.index)
		f.Set(fd.keyValue(f))
	}
	return out
}

// matchesDynamic reports whether an unstructured list element has a key.
// With the element type of a view, unset key fields match their defaults.
func matchesDynamic(el any, s Step) (bool, error) {
	if s.elem != nil && Deref(s.elem).Kind() == reflect.Struct {
		return matchesUnstructured(el, s)
	}
	m, ok := el.(map[string]any)
	if !ok {
		return false, nil
	}
	for j, k := range s.keys {
		u, err := ToUnstructured(reflect.ValueOf(s.vals[j]))
		if err != nil {
			return false, err
		}
		if !reflect.DeepEqual(m[k], u) {
			return false, nil
		}
	}
	return true, nil
}

func newElem(t reflect.Type, s Step) reflect.Value {
	if t.Kind() == reflect.Interface {
		e := reflect.New(t).Elem()
		e.Set(reflect.ValueOf(keyedElement(s)))
		return e
	}
	e := reflect.New(t).Elem()
	sd := Describe(t)
	for j, k := range s.keys {
		e.FieldByIndex(sd.Field(k).index).Set(reflect.ValueOf(s.vals[j]))
	}
	return e
}

func emptyValue(t reflect.Type) reflect.Value {
	switch t.Kind() {
	case reflect.Slice:
		return reflect.MakeSlice(t, 0, 0)
	case reflect.Map:
		return reflect.MakeMap(t)
	case reflect.Pointer:
		return reflect.New(t.Elem())
	}
	return reflect.Zero(t)
}

// deepCopy returns a settable copy of v that shares no mutable state.
func DeepCopy(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	copyInto(out, v)
	return out
}

func copyInto(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Pointer:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		p := reflect.New(src.Type().Elem())
		copyInto(p.Elem(), src.Elem())
		dst.Set(p)
	case reflect.Slice:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		s := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		for i := range src.Len() {
			copyInto(s.Index(i), src.Index(i))
		}
		dst.Set(s)
	case reflect.Map:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		m := reflect.MakeMapWithSize(src.Type(), src.Len())
		for it := src.MapRange(); it.Next(); {
			m.SetMapIndex(it.Key(), DeepCopy(it.Value()))
		}
		dst.Set(m)
	case reflect.Struct:
		// copies unexported state too, then deepens the exported fields
		dst.Set(src)
		for i := range src.NumField() {
			if dst.Field(i).CanSet() {
				copyInto(dst.Field(i), src.Field(i))
			}
		}
	case reflect.Interface:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		dst.Set(DeepCopy(src.Elem()))
	default:
		dst.Set(src)
	}
}

// lenOf returns a list's length, 0 when it is absent.
func lenOf(l reflect.Value) int {
	if !l.IsValid() {
		return 0
	}
	return l.Len()
}
