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
	"go/types"
	"maps"
	"slices"
	"strings"
)

// mapType is a handle type the package declares for its map fields.
type mapType struct{ key, elem types.Type }

// mapName returns the first choice of name for the handle type of a map: of its
// element, and of its key unless that is a string.
func mapName(key, elem types.Type) string {
	name := elemName(elem) + "Map"
	if !isString(key) {
		name += "By" + elemName(key)
	}
	return name
}

func isString(t types.Type) bool {
	b, ok := types.Unalias(t).(*types.Basic)
	return ok && b.Kind() == types.String
}

// mapType returns the name of the immutable handle type of a map, as leafType
// does a leaf's: its mutable handle's is the name with Mut. The die package
// that its element or key belongs to declares it where its own dies have one.
func (pg *pkgGen) mapType(key, elem types.Type) string {
	if isString(key) && isString(elem) {
		return pg.f.use(diePackage) + ".StringMap"
	}
	name := mapName(key, elem)
	for _, t := range []types.Type{elem, key} {
		if owner := pg.ownerOf(t); owner != "" && owner != pg.p.PkgPath && pg.g.leavesOf(owner)[name] {
			return pg.f.use(owner) + "." + name
		}
	}
	candidates := []string{name, "Fields" + name}
	for _, t := range []types.Type{elem, key} {
		if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil {
			candidates[1] = upperFirst(n.Obj().Pkg().Name()) + name
			break
		}
	}
	return pg.handleName("a map of "+types.TypeString(elem, nil)+" by "+types.TypeString(key, nil), candidates, func(c string) bool {
		m, ok := pg.maps[c]
		if !ok {
			pg.maps[c] = &mapType{key: key, elem: elem}
			return true
		}
		return types.Identical(m.key, key) && types.Identical(m.elem, elem)
	})
}

// emitMaps writes the package's map handle types.
func (pg *pkgGen) emitMaps() {
	for _, name := range slices.Sorted(maps.Keys(pg.maps)) {
		pg.emitMapType(name, pg.maps[name])
	}
}

func (pg *pkgGen) emitMapType(name string, m *mapType) {
	f, iter, mut := pg.f, pg.f.use("iter"), name+"Mut"
	k, e, entry := pg.typeExpr(m.key), pg.typeExpr(m.elem), pg.leafType(m.elem, false)
	str := "string(k)"
	if isString(m.key) {
		str = "k"
	}
	each := func(on, entry string) {
		mut := strings.HasSuffix(on, "Mut")
		read, value := readBase("m", "MapBase", "MapMutBase", mut), readBase("v", "ValueBase", "ValueMutBase", mut)
		f.p("")
		f.p("// DieValue marks the map as a location of its value. It does nothing.")
		f.p("func (*%s) DieValue(*map[%s]%s) {}", on, k, e)
		f.p("")
		f.p("// Get returns a copy of the map, or nil when it is absent.")
		f.p("func (m *%s) Get() (out map[%s]%s) {", on, k, e)
		f.p("	die.ReadMap(%s, &out)", read)
		f.p("	return out")
		f.p("}")
		f.p("")
		f.p("// At returns the value for key k, or the zero value.")
		f.p("func (m *%s) At(k %s) %s { return die.ReadEntry(%s, %s).(%s) }", on, k, e, read, str, e)
		f.p("")
		f.p("// Entry returns the handle of the value for key k, whether or not the map")
		f.p("// has it.")
		f.p("func (m *%s) Entry(k %s) *%s {", on, k, entry)
		f.p("	v := new(%s)", entry)
		f.p("	die.LocateEntry(%s, %s, %s)", value, read, str)
		f.p("	return v")
		f.p("}")
		f.p("")
		f.p("// AtEach returns the handle of every entry's value, as a location, such as")
		f.p("// to observe: see [%s.ListMap].", f.use(diePackage))
		f.p("func (m *%s) AtEach() *%s {", on, entry)
		f.p("	v := new(%s)", entry)
		f.p("	die.EachEntry(%s, %s)", value, read)
		f.p("	return v")
		f.p("}")
		f.p("")
		f.p("// Has reports whether the map has key k.")
		f.p("func (m *%s) Has(k %s) bool { return die.HasEntry(%s, %s) }", on, k, read, str)
		f.p("")
		f.p("// Lookup returns the value for key k, and whether the map has it.")
		f.p("func (m *%s) Lookup(k %s) (%s, bool) { return m.At(k), m.Has(k) }", on, k, e)
		f.p("")
		f.p("// Keys returns the keys, in sorted order.")
		if isString(m.key) {
			f.p("func (m *%s) Keys() []string { return die.MapKeys(%s) }", on, read)
		} else {
			f.p("func (m *%s) Keys() []%s {", on, k)
			f.p("	names := die.MapKeys(%s)", read)
			f.p("	keys := make([]%s, len(names))", k)
			f.p("	for i, name := range names {")
			f.p("		keys[i] = %s(name)", k)
			f.p("	}")
			f.p("	return keys")
			f.p("}")
		}
		f.p("")
		f.p("// All yields each entry, in sorted key order.")
		f.p("func (m *%s) All() %s.Seq2[%s, %s] {", on, iter, k, e)
		f.p("	return func(yield func(%s, %s) bool) {", k, e)
		f.p("		values := m.Get()")
		f.p("		for _, k := range m.Keys() {")
		f.p("			if !yield(k, values[k]) {")
		f.p("				return")
		f.p("			}")
		f.p("		}")
		f.p("	}")
		f.p("}")
		pg.emitFuncs("m", on, k, e, false)
	}
	f.noDeepCopy()
	f.p("// %s is the handle of a map of %s to %s of an immutable die: see", name, k, e)
	f.p("// [%s.Map].", f.use(diePackage))
	f.p("type %s die.MapBase", name)
	each(name, entry)
	f.p("")
	f.noDeepCopy()
	f.p("// %s is the handle of a map of %s to %s of a mutable die: see", mut, k, e)
	f.p("// [%s.MapMut].", f.use(diePackage))
	f.p("type %s die.MapMutBase", mut)
	each(mut, entry+"Mut")
	f.p("")
	f.p("// DieReadOnly returns the immutable map that shares this one's state.")
	f.p("func (m *%s) DieReadOnly() *%s { return (*%s)(%s) }", mut, name, name, readBase("m", "MapBase", "MapMutBase", true))
	f.p("")
	f.p("// DieObserve observes the map: after each mutation that changes it, fn is")
	f.p("// called with it and the change.")
	f.p("func (m *%s) DieObserve[T struct{}](fn die.ObserveFunc[*%s, *%s, T]) { die.ObserveLocation(m, fn) }", mut, mut, name)
	f.p("")
	f.p("// Set sets the value for key k.")
	f.p("func (m *%s) Set(k %s, v %s) { die.SetEntry((*die.MapMutBase)(m), %s, &v) }", mut, k, e, str)
	f.p("")
	f.p("// Remove removes key k.")
	f.p("func (m *%s) Remove(k %s) { die.RemoveEntry((*die.MapMutBase)(m), %s) }", mut, k, str)
	f.p("")
	f.p("// Replace replaces the map with a copy of src's, or removes it when src is")
	f.p("// absent, as intent.")
	f.p("func (m *%s) Replace(src die.LocatedAs[map[%s]%s]) { die.ReplaceMap((*die.MapMutBase)(m), src) }", mut, k, e)
	f.p("")
}
