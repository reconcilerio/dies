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
	"fmt"
	"reflect"
	"strings"
)

// A list map's elements are found by their keys, which should be unique, but
// not all content has them so: a Go client sends what it's given, and a
// server may take it, as it takes a container's env. So a die is liberal in
// what it holds, and conservative in what it writes:
//
//   - content that is fed, or that another die holds, is held as it is, and
//     is encoded as it was where it isn't written
//   - a key reads as the last element with it, and a write to it leaves only
//     the one written: see [FindElem] and applyKids
//   - a write may not repeat a key that wasn't repeated, which is a mistake
//     in the code
//   - an apply may not repeat a key at all, as the server refuses it

// repeats counts, for each key that a list map has more than once, at any
// depth of a value, the elements that repeat it. Two elements within which
// a list repeats a key, of lists that repeat theirs, are counted together.
type repeats struct {
	count map[string]int
	// first is what repeats it, of each, in the order they're found
	first []repeated
}

type repeated struct {
	at   Path
	step Step
}

func (r repeated) id() string { return pathID(r.at.child(r.step)) }

func (r repeated) err() error { return Errorf("die: %s has more than one element %s", r.at, r.step) }

func (r *repeats) add(at Path, s Step) {
	d := repeated{at: at, step: s}
	id := d.id()
	if r.count == nil {
		r.count = map[string]int{}
	}
	if r.count[id]++; r.count[id] == 1 {
		r.first = append(r.first, d)
	}
}

// more returns an error for a key repeated more than it was before, if any.
func (r *repeats) more(before *repeats) error {
	for _, d := range r.first {
		if id := d.id(); r.count[id] > before.count[id] {
			return d.err()
		}
	}
	return nil
}

func pathID(p Path) string {
	var sb strings.Builder
	for _, s := range p {
		sb.WriteString(s.id())
		sb.WriteByte(0)
	}
	return sb.String()
}

// find finds the keys repeated within a value of a die's type.
func (r *repeats) find(v reflect.Value, p Path) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct || customJSON(v.Type()) {
		return
	}
	for _, fd := range Describe(v.Type()).Fields {
		f := v.FieldByIndex(fd.index)
		switch fd.Kind {
		case KindStruct:
			r.find(f, p.child(FieldStep(fd.Wire)))
		case KindListMap:
			r.list(fd, f, p.child(FieldStep(fd.Wire)), true)
		case KindMap:
			if f.IsNil() || Deref(f.Type().Elem()).Kind() != reflect.Struct {
				continue
			}
			for _, k := range sortedKeys(f) {
				r.find(f.MapIndex(k), p.child(MapKeyStep(k.String())))
			}
		}
	}
}

// list finds the keys a list map repeats and, if deep, those repeated within
// its elements.
func (r *repeats) list(fd *FieldDesc, l reflect.Value, p Path, deep bool) {
	for l.Kind() == reflect.Pointer && !l.IsNil() {
		l = l.Elem()
	}
	if l.Kind() != reflect.Slice || l.Len() == 0 {
		return
	}
	last := LastElems(l, fd.Keys)
	for i := range l.Len() {
		if last != nil && last[i] != i {
			r.add(p, elemStep(fd, l.Index(i)))
		}
		if deep {
			r.find(l.Index(i), p.child(elemStep(fd, l.Index(i))))
		}
	}
}

// at finds the keys repeated within a value at a path of a root's type: of
// a list map, its own too.
func (r *repeats) at(root reflect.Type, p Path, v reflect.Value) {
	if !v.IsValid() {
		return
	}
	if fd := listFieldAt(root, p); fd != nil && fd.Kind == KindListMap {
		if listRepeatsKey(fd, v) {
			r.list(fd, v, p, true)
		}
		return
	}
	if repeatsKey(v) {
		r.find(v, p)
	}
}

// repeatsKey reports whether a value has a list map, at any depth, that
// repeats a key, as few do: finding which, and where, is only done of those.
func repeatsKey(v reflect.Value) bool {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return false
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct || customJSON(v.Type()) {
		return false
	}
	for _, fd := range Describe(v.Type()).Fields {
		switch fd.Kind {
		case KindStruct:
			if repeatsKey(v.FieldByIndex(fd.index)) {
				return true
			}
		case KindListMap:
			if listRepeatsKey(fd, v.FieldByIndex(fd.index)) {
				return true
			}
		case KindMap:
			f := v.FieldByIndex(fd.index)
			if f.Kind() != reflect.Map || Deref(f.Type().Elem()).Kind() != reflect.Struct {
				continue
			}
			for it := f.MapRange(); it.Next(); {
				if repeatsKey(it.Value()) {
					return true
				}
			}
		}
	}
	return false
}

func listRepeatsKey(fd *FieldDesc, l reflect.Value) bool {
	for l.Kind() == reflect.Pointer && !l.IsNil() {
		l = l.Elem()
	}
	if l.Kind() != reflect.Slice {
		return false
	}
	if LastElems(l, fd.Keys) != nil {
		return true
	}
	for i := range l.Len() {
		if repeatsKey(l.Index(i)) {
			return true
		}
	}
	return false
}

// LastElems returns, for each element of a list map, the index of the last with
// its key, or nil if the list repeats none.
func LastElems(l reflect.Value, keys []string) []int {
	n := l.Len()
	if n < 2 {
		return nil
	}
	sd := Describe(l.Type().Elem())
	fds := make([]*FieldDesc, len(keys))
	for i, k := range keys {
		fds[i] = sd.Field(k)
	}
	var out []int
	repeat := func(i, j int) {
		if out == nil {
			out = make([]int, n)
			for k := range out {
				out[k] = k
			}
		}
		for k := range j {
			if out[k] == i {
				out[k] = j
			}
		}
	}
	if n <= 8 {
		// few are compared faster than they are hashed
		for j := 1; j < n; j++ {
			for i := j - 1; i >= 0; i-- {
				if sameKey(fds, l.Index(i), l.Index(j)) {
					repeat(i, j)
					break
				}
			}
		}
		return out
	}
	if len(fds) == 1 && fds[0].Typ.Kind() == reflect.String {
		seen := make(map[string]int, n)
		for j := range n {
			id := fds[0].keyValue(l.Index(j).FieldByIndex(fds[0].index)).String()
			if i, ok := seen[id]; ok {
				repeat(i, j)
			}
			seen[id] = j
		}
		return out
	}
	seen := make(map[any]int, n)
	for j := range n {
		var id any
		if len(fds) == 1 {
			id = fds[0].keyValue(l.Index(j).FieldByIndex(fds[0].index)).Interface()
		} else {
			vals := make([]any, len(fds))
			for i, fd := range fds {
				vals[i] = fd.keyValue(l.Index(j).FieldByIndex(fd.index)).Interface()
			}
			id = fmt.Sprintf("%#v", vals)
		}
		if i, ok := seen[id]; ok {
			repeat(i, j)
		}
		seen[id] = j
	}
	return out
}

func sameKey(fds []*FieldDesc, a, b reflect.Value) bool {
	for _, fd := range fds {
		if !fd.keyValue(a.FieldByIndex(fd.index)).Equal(fd.keyValue(b.FieldByIndex(fd.index))) {
			return false
		}
	}
	return true
}

// UniqueElems returns the indexes of the elements that a list map's keys
// read, one of each key, in the order of the first with each, or nil if they
// are all of them.
func UniqueElems(l reflect.Value, keys []string) []int {
	last := LastElems(l, keys)
	if last == nil {
		return nil
	}
	seen := make([]bool, len(last))
	out := make([]int, 0, len(last))
	for _, j := range last {
		if !seen[j] {
			seen[j] = true
			out = append(out, j)
		}
	}
	return out
}

// CheckRepeats returns an error if a value at a path within a root of a type
// repeats a key more than the value before it did.
func CheckRepeats(root reflect.Type, at Path, before, after reflect.Value) error {
	var was, is repeats
	if is.at(root, at, after); len(is.first) == 0 {
		return nil
	}
	was.at(root, at, before)
	return is.more(&was)
}

// checkWritten returns an error if a value to be written at a path repeats a
// key more than the value there does.
func (h *Holder) checkWritten(at Path, v reflect.Value) error {
	var was, is repeats
	if is.at(h.Base.Type(), at, v); len(is.first) == 0 {
		return nil
	}
	before, err := h.ValueAt(at)
	if err != nil {
		return err
	}
	was.at(h.Base.Type(), at, before)
	return is.more(&was)
}

// checkList returns an error if a list to be written at a path, a list map,
// repeats a key of its own more than the list there does.
func (h *Holder) checkList(at Path, l reflect.Value) error {
	fd := listFieldAt(h.Base.Type(), at)
	if fd == nil || fd.Kind != KindListMap {
		return nil
	}
	var was, is repeats
	if is.list(fd, l, at, false); len(is.first) == 0 {
		return nil
	}
	before, err := h.ValueAt(at)
	if err != nil {
		return err
	}
	was.list(fd, before, at, false)
	return is.more(&was)
}

// listFieldAt returns the field a path ends at, or nil if it ends elsewhere,
// such as at a list element.
func listFieldAt(root reflect.Type, at Path) *FieldDesc {
	if len(at) == 0 || at[len(at)-1].kind != stepField {
		return nil
	}
	parent := Deref(TypeAt(root, at[:len(at)-1]))
	if parent.Kind() != reflect.Struct {
		return nil
	}
	fd, ok := Describe(parent).byWire[at[len(at)-1].name]
	if !ok {
		return nil
	}
	return fd
}

// CheckRekeyed checks the lists that a write within their elements, which
// makes a holder's intent ov, could have repeated a key of: a write to an
// element whole, or to one of its key fields, can make its key another's.
func (h *Holder) CheckRekeyed(ov *Onode, full Path) error {
	if !full.keyed() {
		return nil
	}
	for j, s := range full {
		if s.kind != stepKey || j+1 < len(full) && !s.hasKey(full[j+1]) {
			continue
		}
		l, err := (&Holder{Base: h.Base, Ov: ov}).ValueAt(full[:j])
		if err != nil {
			return err
		}
		if err := h.checkList(full[:j], l); err != nil {
			return err
		}
	}
	return nil
}

// hasKey reports whether a step names one of a list-map step's key fields.
func (s Step) hasKey(next Step) bool {
	if next.kind != stepField {
		return false
	}
	for _, k := range s.keys {
		if k == next.name {
			return true
		}
	}
	return false
}
