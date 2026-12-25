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

package main

import (
	"errors"
	"fmt"
	"go/types"
	"maps"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// listType is a handle type the package declares for its list fields: a list
// map if it has keys.
type listType struct {
	elem types.Type
	keys []string
}

// listType returns the name of the immutable handle type of a list of elem,
// keyed by keys if it is a list map, qualified if it is another package's: its
// mutable handle's is the name with Mut. A type that no package has yet is
// declared by this one.
func (pg *pkgGen) listType(elem types.Type, keys []string) string {
	if len(keys) > 0 {
		return pg.listMapType(elem, keys)
	}
	if b, ok := types.Unalias(elem).(*types.Basic); ok && b.Kind() == types.String {
		return pg.f.use(diePackage) + ".StringItems"
	}
	name := elemName(elem) + "Items"
	candidates := []string{name}
	if n, ok := types.Unalias(elem).(*types.Named); ok && n.Obj().Pkg() != nil {
		candidates = append(candidates, upperFirst(n.Obj().Pkg().Name())+name)
	}
	return pg.handleName("a list of "+types.TypeString(elem, nil), candidates, func(c string) bool {
		l, ok := pg.lists[c]
		if !ok {
			pg.lists[c] = &listType{elem: elem}
			return true
		}
		return types.Identical(l.elem, elem) && len(l.keys) == 0
	})
}

// handleName returns the first of the names a handle type could have that the
// package doesn't declare by hand, and that take declares as the type, or has
// already. It is an error if there is none.
func (pg *pkgGen) handleName(of string, candidates []string, take func(name string) bool) string {
	for _, c := range candidates {
		if !declaredHandle(pg.p, c) && take(c) {
			return c
		}
	}
	pg.err = errors.Join(pg.err, fmt.Errorf("%s: %s needs a handle type, and the package already declares each name it could have, or that name with Mut: %s; rename one", pg.p.PkgPath, of, strings.Join(candidates, ", ")))
	return candidates[0]
}

// elemType returns the name of the type of a mutable list map's elements, given
// the immutable list map's: ContainerElemMut, of ContainerListMap.
func elemType(listMap string) string {
	i := strings.LastIndex(listMap, "ListMap")
	return listMap[:i] + "Elem" + listMap[i+len("ListMap"):] + "Mut"
}

// keyType returns the name of the key struct of a list map of several keys, given
// the immutable list map's: ContainerPortKey, of ContainerPortListMap, or
// PortNameProtocolKey, of PortListMapByNameProtocol.
func keyType(listMap string) string {
	i := strings.LastIndex(listMap, "ListMap")
	return listMap[:i] + strings.TrimPrefix(listMap[i+len("ListMap"):], "By") + "Key"
}

// elemDie returns the name of the field of such a type that is its die.
func elemDie(elem string) string {
	return strings.ToLower(elem[:1]) + strings.TrimSuffix(elem[1:], "Mut") + "Die"
}

// declaredElem reports whether a package declares by hand a name that the
// elements of a list map need, if the handle type is a list map.
func declaredElem(p *packages.Package, handle string) bool {
	if !strings.Contains(handle, "ListMap") {
		return false
	}
	e := elemType(handle)
	return declared(p, e) || declared(p, elemDie(e))
}

func upperFirst(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// elemName names a list's element type, a map's key or element type, or a
// leaf's type. Identical types have the same name.
func elemName(t types.Type) string {
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		return t.Obj().Name()
	case *types.Basic:
		// by its kind, as byte and rune are other names of uint8 and int32
		return upperFirst(types.Typ[t.Kind()].Name())
	case *types.Pointer:
		return elemName(t.Elem())
	case *types.Slice:
		if types.Identical(t.Elem(), types.Typ[types.Uint8]) {
			return "ByteSlice"
		}
		return elemName(t.Elem()) + "Slice"
	case *types.Map:
		return elemName(t.Elem()) + "Map"
	}
	return "Any"
}

// emitLists writes the package's list handle types.
func (pg *pkgGen) emitLists() {
	for _, name := range slices.Sorted(maps.Keys(pg.lists)) {
		if l := pg.lists[name]; len(l.keys) > 0 {
			pg.emitListMapType(name, l)
		} else {
			pg.emitListType(name, l)
		}
	}
}

func (pg *pkgGen) emitListType(name string, l *listType) {
	f, iter := pg.f, pg.f.use("iter")
	e, die := pg.typeExpr(l.elem), pg.hasDie(l.elem)
	each := func(on, handle string) {
		read := readBase("l", "ListBase", "ListMutBase", strings.HasSuffix(handle, "Mut"))
		f.p("")
		f.p("// DieValue marks the list as a location of its value. It does nothing.")
		f.p("func (*%s) DieValue(*[]%s) {}", on, e)
		f.p("")
		f.p("// Get returns a copy of the list, or nil when it is absent.")
		f.p("func (l *%s) Get() []%s { return die.ListValue(%s).([]%s) }", on, e, read, e)
		f.p("")
		f.p("// Lookup returns a copy of the list, and whether it is present.")
		f.p("func (l *%s) Lookup() ([]%s, bool) { return l.Get(), l.Has() }", on, e)
		f.p("")
		f.p("// At returns the handle of the element at index i.")
		switch {
		case die:
			f.p("func (l *%s) At(i int) %s {", on, handle)
			f.p("	d := new(%s)", handle[1:])
			f.p("	die.ElemAt(%s, d, i)", read)
			f.p("	return d")
			f.p("}")
		default:
			f.p("func (l *%s) At(i int) %s {", on, handle)
			f.p("	v := new(%s)", handle[1:])
			f.p("	die.LocateElem(%s, %s, i)", readBase("v", "ValueBase", "ValueMutBase", strings.HasSuffix(handle, "Mut")), read)
			f.p("	return v")
			f.p("}")
		}
		f.p("")
		f.p("// All returns the index and handle of each element, in order.")
		f.p("func (l *%s) All() %s.Seq2[int, %s] {", on, iter, handle)
		f.p("	return func(yield func(int, %s) bool) {", handle)
		f.p("		for i := range l.Len() {")
		f.p("			if !yield(i, l.At(i)) {")
		f.p("				return")
		f.p("			}")
		f.p("		}")
		f.p("	}")
		f.p("}")
		pg.emitFuncs("l", on, "int", handle, false)
	}
	var ed, edm string
	if die {
		ed, edm = pg.dieExpr(l.elem), pg.dieMutExpr(l.elem)
	} else {
		ed = "*" + pg.leafType(l.elem, false)
		edm = ed + "Mut"
	}
	f.noDeepCopy()
	f.p("// %s is the handle of a list of %s elements of an immutable die: see", name, e)
	f.p("// [%s.List].", f.use(diePackage))
	f.p("type %s die.ListBase", name)
	each(name, ed)
	f.p("")
	mut := name + "Mut"
	f.noDeepCopy()
	f.p("// %s is the handle of a list of %s elements of a mutable die: see", mut, e)
	f.p("// [%s.ListMut].", f.use(diePackage))
	f.p("type %s die.ListMutBase", mut)
	each(mut, edm)
	f.p("")
	f.p("// DieReadOnly returns the immutable list that shares this one's state.")
	f.p("func (l *%s) DieReadOnly() *%s { return (*%s)(%s) }", mut, name, name, readBase("l", "ListBase", "ListMutBase", true))
	f.p("")
	f.p("// DieObserve observes the list: after each mutation that changes it, fn is")
	f.p("// called with it and the change.")
	f.p("func (l *%s) DieObserve[T struct{}](fn die.ObserveFunc[*%s, *%s, T]) { die.ObserveLocation(l, fn) }", mut, mut, name)
	f.p("")
	f.p("// Set sets the list to copies of the items, dies or handles of any root.")
	f.p("func (l *%s) Set(items ...die.LocatedAs[%s]) { die.SetElems((*die.ListMutBase)(l), items) }", mut, e)
	f.p("")
	f.p("// SetValue sets the list to copies of the values.")
	f.p("func (l *%s) SetValue(items ...%s) { die.SetElemValues((*die.ListMutBase)(l), items) }", mut, e)
	f.p("")
	f.p("// Append appends copies of the items, dies or handles of any root.")
	f.p("func (l *%s) Append(items ...die.LocatedAs[%s]) { die.AppendElems((*die.ListMutBase)(l), items) }", mut, e)
	f.p("")
	f.p("// AppendValue appends copies of the values.")
	f.p("func (l *%s) AppendValue(items ...%s) { die.AppendElemValues((*die.ListMutBase)(l), items) }", mut, e)
	f.p("")
	f.p("// Replace replaces the list with a copy of src's, or removes it when src is")
	f.p("// absent, as intent.")
	f.p("func (l *%s) Replace(src die.LocatedAs[[]%s]) { die.ReplaceList((*die.ListMutBase)(l), src) }", mut, e)
	f.p("")
}

func (pg *pkgGen) emitListMapType(name string, l *listType) {
	f, iter := pg.f, pg.f.use("iter")
	k, vals, keyOf := pg.listMapKey(name, l.elem, l.keys)
	e, d, m := pg.typeExpr(l.elem), pg.dieExpr(l.elem), pg.dieMutExpr(l.elem)
	elem := elemType(name)
	dieOf := func(handle string) string {
		if handle[1:] == elem {
			return "&d." + elemDie(elem)
		}
		return "d"
	}
	each := func(on, handle string) {
		read := readBase("l", "ListMapBase", "ListMapMutBase", strings.HasSuffix(handle, "Mut"))
		f.p("")
		f.p("// DieValue marks the list as a location of its value. It does nothing.")
		f.p("func (*%s) DieValue(*[]%s) {}", on, e)
		f.p("")
		f.p("// Get returns a copy of the list, or nil when it is absent.")
		f.p("func (l *%s) Get() []%s { return die.ListMapValue(%s).([]%s) }", on, e, read, e)
		f.p("")
		f.p("// At returns the element with key k, which its die's first write creates.")
		f.p("func (l *%s) At(k %s) %s {", on, k, handle)
		f.p("	d := new(%s)", handle[1:])
		f.p("	die.ElemByKey(%s, %s, %s)", read, dieOf(handle), vals)
		f.p("	return d")
		f.p("}")
		f.p("")
		f.p("// Has reports whether an element with key k exists.")
		f.p("func (l *%s) Has(k %s) bool { return die.HasKey(%s, %s) }", on, k, read, vals)
		f.p("")
		f.p("// Lookup returns the element with key k, and whether it exists.")
		f.p("func (l *%s) Lookup(k %s) (%s, bool) { return l.At(k), l.Has(k) }", on, k, handle)
		f.p("")
		f.p("// Keys returns the element keys, in list order.")
		f.p("func (l *%s) Keys() []%s {", on, k)
		f.p("	elems := die.ListMapKeyed(%s).([]%s)", read, e)
		f.p("	keys := make([]%s, len(elems))", k)
		f.p("	for i := range elems {")
		f.p("		keys[i] = %s", keyOf)
		f.p("	}")
		f.p("	return keys")
		f.p("}")
		f.p("")
		f.p("// All yields each element's key and die, in list order.")
		f.p("func (l *%s) All() %s.Seq2[%s, %s] {", on, iter, k, handle)
		f.p("	return func(yield func(%s, %s) bool) {", k, handle)
		f.p("		for _, k := range l.Keys() {")
		f.p("			if !yield(k, l.At(k)) {")
		f.p("				return")
		f.p("			}")
		f.p("		}")
		f.p("	}")
		f.p("}")
		f.p("")
		f.p("// AtEach returns the die of every element, as a location, such as to observe:")
		f.p("// see [%s.ListMap].", f.use(diePackage))
		f.p("func (l *%s) AtEach() %s {", on, handle)
		f.p("	d := new(%s)", handle[1:])
		f.p("	die.EachElem(%s, %s)", read, dieOf(handle))
		f.p("	return d")
		f.p("}")
		pg.emitFuncs("l", on, k, handle, true)
	}
	keys := strings.Join(l.keys, ", ")
	f.noDeepCopy()
	f.p("// %s is the list map of an immutable die's %s elements, keyed", name, e)
	f.p("// by %s: see [%s.ListMap].", keys, f.use(diePackage))
	f.p("type %s die.ListMapBase", name)
	each(name, d)
	f.p("")
	mut := name + "Mut"
	f.noDeepCopy()
	f.p("// %s is the list map of a mutable die's %s elements, keyed", mut, e)
	f.p("// by %s: see [%s.ListMapMut].", keys, f.use(diePackage))
	f.p("type %s die.ListMapMutBase", mut)
	each(mut, "*"+elem)
	f.p("")
	f.p("// DieReadOnly returns the immutable list map that shares this one's state.")
	f.p("func (l *%s) DieReadOnly() *%s { return (*%s)(%s) }", mut, name, name, readBase("l", "ListMapBase", "ListMapMutBase", true))
	f.p("")
	f.p("// DieObserve observes the list map: after each mutation that changes it, fn is")
	f.p("// called with it and the change.")
	f.p("func (l *%s) DieObserve[T struct{}](fn die.ObserveFunc[*%s, *%s, T]) { die.ObserveLocation(l, fn) }", mut, mut, name)
	f.p("")
	f.p("// Remove removes the element with key k, and returns it, a die of its own")
	f.p("// whose key can be written, or nil if there was none.")
	f.p("func (l *%s) Remove(k %s) %s {", mut, k, m)
	f.p("	d := new(%s)", m[1:])
	f.p("	if !die.TakeByKey((*die.ListMapMutBase)(l), d, %s) {", vals)
	f.p("		return nil")
	f.p("	}")
	f.p("	return d")
	f.p("}")
	f.p("")
	f.p("// Set sets the element with d's key to a copy of d, of any root, as intent.")
	f.p("func (l *%s) Set(d die.LocatedAs[%s]) { die.PutElem((*die.ListMapMutBase)(l), d) }", mut, e)
	f.p("")
	f.p("// SetValue sets the element with c's key to a copy of c, as intent.")
	f.p("func (l *%s) SetValue(c %s) { die.SetByKey((*die.ListMapMutBase)(l), &c) }", mut, e)
	f.p("")
	f.p("// Replace replaces the list with a copy of src's, or removes it when src is")
	f.p("// absent, as intent.")
	f.p("func (l *%s) Replace(src die.LocatedAs[[]%s]) { die.ReplaceListMap((*die.ListMapMutBase)(l), src) }", mut, e)
	f.p("")
	pg.emitElemType(elem, l, d, m)
}

// emitElemType writes the type of the elements of a mutable list map: the die
// of the element, m, with d its immutable die, whose keys only read, as a write
// through a die can't change the key that finds it.
func (pg *pkgGen) emitElemType(elem string, l *listType, d, m string) {
	f, field := pg.f, elemDie(elem)
	keys := "key, " + l.keys[0] + ", only reads"
	if len(l.keys) > 1 {
		keys = "keys, " + strings.Join(l.keys, ", ") + ", only read"
	}
	f.p("// %s is [%s], embedded by an unexported name.", field, m[1:])
	f.p("type %s = %s", field, m[1:])
	f.p("")
	f.noDeepCopy()
	f.p("// %s is the die of an element of a mutable die's list map:", elem)
	f.p("// a [%s] whose %s, as the element", m[1:], keys)
	f.p("// is found by it. To change a key, remove the element from the list, change it,")
	f.p("// and set it.")
	f.p("type %s struct{ %s }", elem, field)
	f.p("")
	f.p("// DieMut returns the element as a [%s], such as for a", m[1:])
	f.p("// function that takes one. Changing its key through it panics.")
	f.p("func (d *%s) DieMut() %s { return &d.%s }", elem, m, field)
	f.p("")
	en, est, _ := structOf(l.elem)
	for _, wf := range pg.flatten(en, est) {
		if !slices.Contains(l.keys, wf.wire) {
			continue
		}
		leaf := pg.leafType(deref(types.Unalias(wf.v.Type())), pg.kind(wf) == fOptional)
		f.p("// %s is a key that the element is found by, so it only reads.", wf.accessor)
		f.p("func (d *%s) %s() *%s { return d.%s.%s().DieReadOnly() }", elem, wf.accessor, leaf, field, wf.accessor)
		f.p("")
	}
	f.p("// Equal reports whether two elements have the same value and intent.")
	f.p("func (d *%s) Equal(o *%s) bool { return die.Equal(d, o) }", elem, elem)
	f.p("")
	f.p("// DieStamp passes the element itself to fn, and returns it, as fn left it.")
	f.p("func (d *%s) DieStamp(fn func(m *%s)) *%s {", elem, elem, elem)
	f.p("	s := die.StampMut(d)")
	f.p("	fn(d)")
	f.p("	s.Done()")
	f.p("	return d")
	f.p("}")
	f.p("")
	f.p("// DieStampE is DieStamp for a fn that can fail, such as a client reading into")
	f.p("// the element: it returns the element as fn left it, with fn's error.")
	f.p("func (d *%s) DieStampE[T struct{}](fn die.StampFunc[*%s, T]) (*%s, error) { return die.StampMutE(d, fn) }", elem, elem, elem)
	f.p("")
	f.p("// DieStampAtomic is DieStamp of several fns, with each fn's writes one change to")
	f.p("// observers. If a fn returns an error, or panics, the die is rolled back to what")
	f.p("// it was before the stamp.")
	f.p("func (d *%s) DieStampAtomic[T struct{}](fns ...die.StampFunc[*%s, T]) (*%s, error) { return die.StampMutAtomic(d, die.StampFuncs(fns)...) }", elem, elem, elem)
	f.p("")
	f.p("// DieObserve observes the element: after each mutation that changes it, fn is")
	f.p("// called with it and the change.")
	f.p("func (d *%s) DieObserve[T struct{}](fn die.ObserveFunc[*%s, %s, T]) { die.ObserveMut(d, fn) }", elem, elem, d)
	f.p("")
}
