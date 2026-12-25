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
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// A die package declares the list maps of its element types, named by the
// element, for its own dies and those of other packages that list it:
//
//	type ConditionListMap fields.ListMapBase
//	type ConditionListMapMut fields.ListMapMutBase
//
// The names depend on the keys a list is keyed by, which are the list
// field's, not the element type's. They are given for an element type that
// a list-map field of the package lists, and for one marked with the keys it
// is listed by elsewhere, as a metav1.Condition is listed by its type:
//
//	// +die:listMap:keys=type
//	type _ = Condition
//
// The list maps of an element type that the package lists by more than one set
// of keys are each named by their keys too, such as PortListMapByName, as which
// keys the element's name means would depend on the order of the fields. A
// marker's name is used instead of the element's, and has no keys added:
//
//	// +die:listMap:keys={number,protocol},name=Endpoint
//	type _ = Port
//
// names EndpointListMap, its elements EndpointElemMut, and its key EndpointKey.
//
// A list-map field of an element type of another package uses that package's
// names when the list is keyed by one field; a list keyed by several has a key
// struct of its own package's, so it doesn't, and nor does one that the field's
// own package has a marker for.

// listMapNames is the sets of keys that a package lists an element type by.
type listMapNames struct {
	elem types.Type
	sets []*listMapSet
}

// listMapSet is a set of keys, in order.
type listMapSet struct {
	keys []string
	// marked is set when a marker of the package names the list maps, and
	// name is the name it gives, if any
	marked bool
	name   string
	// refused is set once the name is reported as taken
	refused bool
}

// set returns the set of the keys, adding it if it's new.
func (n *listMapNames) set(keys []string) *listMapSet {
	for _, s := range n.sets {
		if slices.Equal(s.keys, keys) {
			return s
		}
	}
	s := &listMapSet{keys: keys}
	n.sets = append(n.sets, s)
	return s
}

// listMapNames returns the list maps of the package's fields and markers, by the
// qualified name of the type of their elements, as another load of the package
// has another type.
func (pg *pkgGen) listMapNames() map[string]*listMapNames {
	out := map[string]*listMapNames{}
	of := func(elem types.Type) *listMapNames {
		n, _, _ := structOf(elem)
		q := qualified(n)
		if out[q] == nil {
			out[q] = &listMapNames{elem: elem}
		}
		return out[q]
	}
	mark := func(named *types.Named, lines []string) {
		for _, m := range dieMarkers(lines) {
			if m.name != "die:listMap" {
				continue
			}
			if err := pg.checkListMapMarker(named, m); err != nil {
				pg.err = errors.Join(pg.err, err)
				continue
			}
			s := of(named).set(m.args["keys"])
			if name := m.arg("name"); name != "" {
				if s.name != "" && s.name != name {
					pg.err = errors.Join(pg.err, fmt.Errorf("%s: +die:listMap names the list maps of %s keyed by %s both %s and %s", pg.p.PkgPath, named.Obj().Name(), strings.Join(s.keys, ", "), s.name, name))
				}
				s.name = name
			}
			s.marked = true
		}
	}
	for _, tg := range pg.targets {
		mark(tg.named, tg.markers)
		if _, ok := pg.listItem(tg); ok {
			continue
		}
		for _, wf := range pg.flatten(tg.named, tg.st) {
			if pg.kind(wf) == fListMap {
				of(types.Unalias(wf.v.Type()).Underlying().(*types.Slice).Elem()).set(wf.spec.listMapKey)
			}
		}
	}
	for _, e := range pg.elems {
		mark(e.named, e.markers)
	}
	return out
}

// checkListMapMarker checks a +die:listMap marker of an element type.
func (pg *pkgGen) checkListMapMarker(named *types.Named, m dieMarker) error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("%s: +die:listMap of %s: %s", pg.p.PkgPath, named.Obj().Name(), fmt.Sprintf(format, args...))
	}
	en, est, ok := structOf(named)
	if !ok || !pg.hasDie(named) {
		return fail("the type has no die")
	}
	keys := m.args["keys"]
	if len(keys) == 0 {
		return fail("it needs the keys, as keys=name, or keys={name,protocol}")
	}
	for _, k := range keys {
		if !slices.ContainsFunc(pg.flatten(en, est), func(wf wfield) bool { return wf.wire == k }) {
			return fail("the type has no field %q", k)
		}
	}
	if _, given := m.args["name"]; given && (!token.IsIdentifier(m.arg("name")) || !token.IsExported(m.arg("name"))) {
		return fail("the name %q is not an exported Go name", m.arg("name"))
	}
	return nil
}

// listMapType returns the name of the immutable list map of elem, keyed by keys,
// as [pkgGen.listType] does.
func (pg *pkgGen) listMapType(elem types.Type, keys []string) string {
	named, _, _ := structOf(elem)
	names := pg.listMaps[qualified(named)]
	set := &listMapSet{keys: keys}
	if names != nil {
		set = names.set(keys)
	}
	// a list keyed by several fields has a key struct of its package's own, not
	// the element's package's
	path, name, _ := pg.dieOf(elem)
	if path != pg.p.PkgPath && len(keys) == 1 && !set.marked {
		if l, ok := pg.g.listMapOf(path, name, named, keys); ok {
			return pg.f.use(path) + "." + l
		}
	}
	take := func(c string) bool {
		l, ok := pg.lists[c]
		if !ok {
			pg.lists[c] = &listType{elem: elem, keys: keys}
			return true
		}
		return types.Identical(l.elem, elem) && slices.Equal(l.keys, keys)
	}
	if set.name != "" {
		name := set.name + "ListMap"
		if !set.refused && (declaredHandle(pg.p, name) || !take(name)) {
			set.refused = true
			pg.err = errors.Join(pg.err, fmt.Errorf("%s: +die:listMap of %s: the name %s is taken: the package declares %s, or a name it needs, or it's another list map's", pg.p.PkgPath, named.Obj().Name(), set.name, name))
		}
		return name
	}
	by := listMapBy(keys)
	prefix := ""
	if p := named.Obj().Pkg(); p != nil {
		prefix = upperFirst(p.Name())
	}
	candidates := []string{name + "ListMap", name + "ListMap" + by, prefix + name + "ListMap"}
	if names != nil && len(names.sets) > 1 {
		candidates = []string{name + "ListMap" + by, prefix + name + "ListMap" + by}
	}
	return pg.handleName("a list map of "+types.TypeString(elem, nil), candidates, take)
}

// listMapBy returns what the keys add to the name of a list map.
func listMapBy(keys []string) string {
	by := "By"
	for _, k := range keys {
		by += upperFirst(k)
	}
	return by
}

// listMapOf returns the name of the list map of an element type, keyed by keys,
// that the die package of the type, whose die has the name, declares, or false if it doesn't.
func (g *generator) listMapOf(path, name string, elem *types.Named, keys []string) (string, bool) {
	m, err := g.metaFor(path)
	if err != nil {
		return "", false
	}
	if _, ok := g.listMaps[path]; !ok {
		// its markers' errors are reported when it is generated
		other := &pkgGen{pkgMeta: m, g: g, f: newFile(m.p.Name), keys: map[string][]wfield{}, specs: map[*types.Named]*typeSpec{}, dies: map[string]bool{}}
		g.listMaps[path] = other.listMapNames()
	}
	names := g.listMaps[path][qualified(elem)]
	if names == nil {
		return "", false
	}
	i := slices.IndexFunc(names.sets, func(s *listMapSet) bool { return slices.Equal(s.keys, keys) })
	if i < 0 {
		return "", false
	}
	name += "ListMap"
	if n := names.sets[i].name; n != "" {
		name = n + "ListMap"
	} else if len(names.sets) > 1 {
		name += listMapBy(keys)
	}
	return name, !declaredHandle(m.p, name)
}

// declared reports whether a package declares a name outside its generated
// dies.
func declared(p *packages.Package, name string) bool {
	obj := p.Types.Scope().Lookup(name)
	return obj != nil && filepath.Base(p.Fset.File(obj.Pos()).Name()) != diesFile
}

// declaredHandle reports whether a package declares by hand the name of a
// handle, or of its mutable handle or that one's elements.
func declaredHandle(p *packages.Package, name string) bool {
	return declared(p, name) || declared(p, name+"Mut") || declaredElem(p, name)
}

// nameListMaps declares the list maps of the package's markers, which may be of
// lists only elsewhere: those whose markers name them, or the rest.
func (pg *pkgGen) nameListMaps(named bool) {
	for _, n := range slices.Sorted(maps.Keys(pg.listMaps)) {
		for _, s := range pg.listMaps[n].sets {
			if s.marked && (s.name != "") == named {
				pg.listMapType(pg.listMaps[n].elem, s.keys)
			}
		}
	}
}
