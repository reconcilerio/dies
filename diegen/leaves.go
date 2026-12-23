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
	"go/token"
	"go/types"
	"maps"
	"path"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// leafType is a handle type the package declares for its leaf fields: of a
// pointer's leaf if it is optional.
type leafType struct {
	typ      types.Type
	optional bool
}

// libraryLeaf is a type whose handles the die API declares, and their name.
type libraryLeaf struct {
	name string
	typ  types.Type
}

// libraryLeaves are the types whose handles the die API declares, as many
// packages' dies have them.
var libraryLeaves = []libraryLeaf{
	{"Bool", types.Typ[types.Bool]},
	{"ByteSlice", types.NewSlice(types.Universe.Lookup("byte").Type())},
	{"Int32", types.Typ[types.Int32]},
	{"Int64", types.Typ[types.Int64]},
	{"IntOrString", namedType("k8s.io/apimachinery/pkg/util/intstr", "IntOrString")},
	{"Quantity", namedType("k8s.io/apimachinery/pkg/api/resource", "Quantity")},
	{"RawExtension", namedType("k8s.io/apimachinery/pkg/runtime", "RawExtension")},
	{"String", types.Typ[types.String]},
	{"StringMap", types.NewMap(types.Typ[types.String], types.Typ[types.String])},
	{"UID", namedType("k8s.io/apimachinery/pkg/types", "UID")},
}

// namedType stands for a type of a package that isn't loaded, by its name.
func namedType(pkgPath, name string) types.Type {
	pkg := types.NewPackage(pkgPath, path.Base(pkgPath))
	return types.NewNamed(types.NewTypeName(token.NoPos, pkg, name, nil), types.NewStruct(nil, nil), nil)
}

// libraryLeafName returns the name of a type the die API declares handles for.
func libraryLeafName(t types.Type) (string, bool) {
	is := func(l libraryLeaf) bool {
		// a named type here stands for the package's, so is known by its name
		return types.Identical(l.typ, t) || types.TypeString(l.typ, nil) == types.TypeString(t, nil)
	}
	if i := slices.IndexFunc(libraryLeaves, is); i >= 0 {
		return libraryLeaves[i].name, true
	}
	return "", false
}

// libraryHandles returns the file of the handle types the die API declares:
// those of libraryLeaves, and of a list and a map of strings.
// TestLibraryHandles writes it.
func libraryHandles() *file {
	f := newFile(path.Base(diePackage))
	f.self = diePackage
	pg := &pkgGen{pkgMeta: &pkgMeta{p: &packages.Package{PkgPath: diePackage}}, f: f}
	pg.emitListType("StringItems", &listType{elem: types.Typ[types.String]})
	pg.emitMapType("StringMap", &mapType{key: types.Typ[types.String], elem: types.Typ[types.String]})
	for _, l := range libraryLeaves {
		pg.emitLeafType(l.name+leafSuffix(false), &leafType{typ: l.typ})
		pg.emitLeafType(l.name+leafSuffix(true), &leafType{typ: l.typ, optional: true})
	}
	return f
}

// leafType returns the name of the immutable handle type of a leaf of type t,
// or of a pointer to it if it is optional, qualified if it is another
// package's: its mutable handle's is the name with Mut. It is the die API's for
// a common type, that of the die package the type belongs to where that has
// one, and is otherwise declared by this package.
func (pg *pkgGen) leafType(t types.Type, optional bool) string {
	suffix := leafSuffix(optional)
	if name, ok := libraryLeafName(t); ok {
		return pg.f.use(diePackage) + "." + name + suffix
	}
	name := elemName(t)
	owner := pg.ownerOf(t)
	if owner != "" && owner != pg.p.PkgPath && pg.g.leavesOf(owner)[name+suffix] {
		return pg.f.use(owner) + "." + name + suffix
	}
	candidates := []string{name + suffix}
	if owner != pg.p.PkgPath && pg.p.Types.Scope().Lookup(name) != nil {
		// the short name is that of the package's own type
		candidates = nil
	}
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil {
		p := n.Obj().Pkg().Name()
		candidates = append(candidates, strings.ToUpper(p[:1])+p[1:]+name+suffix)
	} else {
		candidates = append(candidates, name+"Leaf"+suffix)
	}
	return pg.handleName("a field of type "+types.TypeString(t, nil), candidates, func(c string) bool {
		l, ok := pg.leaves[c]
		if !ok {
			pg.leaves[c] = &leafType{typ: t, optional: optional}
			return true
		}
		return types.Identical(l.typ, t) && l.optional == optional
	})
}

func leafSuffix(optional bool) string {
	if optional {
		return "Optional"
	}
	return "Value"
}

// ownerOf returns the package that dies refer to a named type in, or "".
func (pg *pkgGen) ownerOf(t types.Type) string {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return ""
	}
	if pg.byNamed[n] != nil {
		return pg.p.PkgPath
	}
	upstream := n.Obj().Pkg().Path()
	if out, ok := pg.mapping(upstream); ok {
		return out
	}
	return upstream
}

// leavesOf returns the names of the handle types another die package declares
// for leaves of its own types, which its dies have, and for maps of them.
func (g *generator) leavesOf(pkgPath string) map[string]bool {
	if out, ok := g.leaves[pkgPath]; ok {
		return out
	}
	out := map[string]bool{}
	g.leaves[pkgPath] = out
	m, err := g.metaFor(pkgPath)
	if err != nil {
		return out
	}
	other := &pkgGen{pkgMeta: m, g: g, f: newFile(m.p.Name), keys: map[string][]wfield{}, specs: map[*types.Named]*typeSpec{}, dies: map[string]bool{}}
	add := func(t types.Type, optional bool) {
		name := elemName(t) + leafSuffix(optional)
		if other.ownerOf(t) == pkgPath && !declared(m.p, name) && !declared(m.p, name+"Mut") {
			out[name] = true
		}
	}
	for _, tg := range other.targets {
		if _, ok := other.listItem(tg); ok {
			continue
		}
		for _, wf := range other.flatten(tg.named, tg.st) {
			ft := types.Unalias(wf.v.Type())
			switch other.kind(wf) {
			case fChild, fListMap:
			case fMap:
				m := ft.Underlying().(*types.Map)
				add(m.Elem(), false)
				if name := mapName(m.Key(), m.Elem()); (other.ownerOf(m.Key()) == pkgPath || other.ownerOf(m.Elem()) == pkgPath) && !declared(other.p, name) && !declared(other.p, name+"Mut") {
					out[name] = true
				}
			case fList:
				if elem := ft.Underlying().(*types.Slice).Elem(); !other.hasDie(elem) {
					add(elem, false)
				}
			case fOptional:
				add(deref(ft), true)
			default:
				add(ft, false)
			}
		}
	}
	return out
}

// emitLeaves writes the package's leaf handle types.
func (pg *pkgGen) emitLeaves() {
	for _, name := range slices.Sorted(maps.Keys(pg.leaves)) {
		pg.emitLeafType(name, pg.leaves[name])
	}
}

func (pg *pkgGen) emitLeafType(name string, l *leafType) {
	f, e, mut := pg.f, pg.typeExpr(l.typ), name+"Mut"
	kind, leaf, field, base, set := "Value", "a leaf", e, "ValueMutBase", "SetValue"
	if l.optional {
		kind, leaf, field, base, set = "Optional", "a pointer leaf", "*"+e, "OptionalMutBase", "SetOptional"
	}
	reads := func(on string) {
		read := readBase("v", "ValueBase", base, on == mut)
		f.p("")
		f.p("// DieValue marks the handle as a location of its value. It does nothing.")
		f.p("func (*%s) DieValue(*%s) {}", on, field)
		f.p("")
		if l.optional {
			f.p("// Get returns the current value, or the zero value when absent.")
			f.p("func (v *%s) Get() (x %s) {", on, e)
			f.p("	if p := v.Ptr(); p != nil {")
			f.p("		x = *p")
			f.p("	}")
			f.p("	return x")
			f.p("}")
			f.p("")
			f.p("// Ptr returns a copy of the current value, or nil when absent.")
			f.p("func (v *%s) Ptr() *%s { return die.ReadValue(%s).(*%s) }", on, e, read, e)
		} else {
			f.p("// Get returns a copy of the current value.")
			f.p("func (v *%s) Get() %s { return die.ReadValue(%s).(%s) }", on, e, read, e)
		}
		f.p("")
		f.p("// Lookup returns the current value, and whether the leaf is present.")
		f.p("func (v *%s) Lookup() (%s, bool) { return v.Get(), v.Has() }", on, e)
	}
	f.noDeepCopy()
	f.p("// %s is the handle of %s of type %s of an immutable die: see", name, leaf, e)
	f.p("// [%s.%s].", f.use(diePackage), kind)
	f.p("type %s die.ValueBase", name)
	reads(name)
	f.p("")
	f.noDeepCopy()
	f.p("// %s is the handle of %s of type %s of a mutable die: see", mut, leaf, e)
	f.p("// [%s.%sMut].", f.use(diePackage), kind)
	f.p("type %s die.%s", mut, base)
	reads(mut)
	f.p("")
	f.p("// DieReadOnly returns the immutable handle that shares this one's state.")
	f.p("func (v *%s) DieReadOnly() *%s { return (*%s)(%s) }", mut, name, name, readBase("v", "ValueBase", base, true))
	f.p("")
	f.p("// DieObserve observes the value: after each mutation that changes it, fn is")
	f.p("// called with it and the change.")
	f.p("func (v *%s) DieObserve[T struct{}](fn die.ObserveFunc[*%s, *%s, T]) { die.ObserveLocation(v, fn) }", mut, mut, name)
	f.p("")
	f.p("// Set records the value as intent, even when it is the zero value.")
	f.p("func (v *%s) Set(x %s) { die.%s((*die.%s)(v), &x) }", mut, e, set, base)
	f.p("")
	f.p("// Replace records src's value, or that the leaf is absent, as intent.")
	optional := "(*die.OptionalMutBase)(v)"
	if !l.optional {
		optional = "die.OptionalOfMut((*die.ValueMutBase)(v))"
	}
	f.p("func (v *%s) Replace(src die.LocatedAs[%s]) { die.ReplaceValue(%s, src) }", mut, field, optional)
	f.p("")
}
