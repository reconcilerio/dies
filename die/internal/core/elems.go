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
)

// Elems are the elements of a list to be written whole, each with its
// presence, so that what its Go type doesn't have is kept as it is moved.
type Elems struct {
	// List is a slice of the list's type
	List reflect.Value
	// wires is the presence of each, or nil if none has any
	wires []*pnode
}

// ElemsAt returns the elements of the list at p, or none, as a list of type t.
func (h *Holder) ElemsAt(p Path, t reflect.Type) (Elems, error) {
	e := Elems{List: reflect.MakeSlice(t, 0, 0)}
	l, err := h.list(p)
	if err != nil || !l.IsValid() {
		return e, err
	}
	e.List, e.wires = reflect.AppendSlice(e.List, l.Convert(t)), h.wiresOf(p, l)
	return e, nil
}

// Append appends a value of the elements' type that nothing else holds.
func (e *Elems) Append(v reflect.Value) { e.append(v, nil) }

// AppendLocated appends a copy of src's value, a die or a handle, or the zero
// value if it's absent, with its presence.
func (e *Elems) AppendLocated(src Located) error {
	t := e.List.Type().Elem()
	ok, v, err := ReadLocated(src, t)
	if err != nil {
		return err
	}
	if !ok {
		v = reflect.Zero(t)
		e.append(v, nil)
		return nil
	}
	h, p, _ := stateOf(src)
	e.append(v, h.presence(p))
	return nil
}

// CopyList sets the elements to copies of those of src, a handle of a list of
// any slice type of them, with their presence, and reports whether it's
// present.
func (e *Elems) CopyList(src Located) (bool, error) {
	ok, l, err := ReadLocated(src, e.List.Type())
	if err != nil || !ok {
		return false, err
	}
	h, p, _ := stateOf(src)
	e.List, e.wires = reflect.AppendSlice(e.List, l), h.wiresOf(p, l)
	return true, nil
}

func (e *Elems) append(v reflect.Value, w *pnode) {
	if w != nil && e.wires == nil {
		e.wires = make([]*pnode, e.List.Len())
	}
	if e.wires != nil {
		e.wires = append(e.wires, w)
	}
	e.List = reflect.Append(e.List, v)
}

// WriteElems sets the list at at whole, in order, as intent, unless it's the
// same. What is only known of the wire of the elements it had is kept, of
// those it still has. held, its elements are other dies' too, whose list maps are kept as
// they are. A list map may not repeat a key that it didn't.
func WriteElems(h *Holder, at Path, e Elems, held bool) error {
	has, err := h.Has(at)
	if err != nil {
		return err
	}
	if has {
		before, err := h.ValueAt(at)
		if err != nil {
			return err
		}
		if before.Type() == e.List.Type() {
			w := h.presence(at)
			fd := listFieldAt(h.Base.Type(), at)
			if reflect.DeepEqual(before.Interface(), e.List.Interface()) && w.covers(listWire(fd, e.List, e.wires)) {
				return nil
			}
			if e.wires, err = keepWires(fd, before, e.List, w, e.wires, Given); err != nil {
				return err
			}
		}
	}
	// as a value of its own, it's the member of its union, if it wasn't
	_, err = h.writeElems(at, nil, e, !has, held)
	return err
}

func (h *Holder) writeElems(at, rel Path, e Elems, union, held bool) (*Holder, error) {
	full := at.join(rel)
	if held {
		if err := h.checkList(full, e.List); err != nil {
			return nil, err
		}
	}
	w := listWire(listFieldAt(h.Base.Type(), full), e.List, e.wires)
	return h.write(at, rel, SetOpWire(OpSet, e.List, w), union, held)
}

// listWire returns the presence of a list, of that of its elements, or nil if
// they have none.
func listWire(fd *FieldDesc, l reflect.Value, wires []*pnode) *pnode {
	if !slices.ContainsFunc(wires, func(w *pnode) bool { return w != nil }) {
		return nil
	}
	n := &pnode{loose: true}
	for i, w := range wires {
		if fd != nil && fd.Kind == KindListMap {
			n.addElem(elemStep(fd, l.Index(i)), w)
		} else if w != nil {
			n.setKid(IndexStep(i), w)
		}
	}
	return n
}
