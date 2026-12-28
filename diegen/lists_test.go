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
	"strings"
	"testing"
)

// listGen returns the generator of a package of ducks, with src's
// declarations written by hand.
func listGen(t *testing.T, src string) (*pkgGen, func(string) types.Type) {
	t.Helper()
	pg := sharedGen(t, src)
	pg.lists = map[string]*listType{}
	return pg, func(name string) types.Type { return pg.p.Types.Scope().Lookup(name).Type() }
}

// A list's handle type is named by its element, and lists of the same element
// have the same one.
func TestListTypeNames(t *testing.T) {
	pg, named := listGen(t, "type Call string\n")
	for _, c := range []struct {
		elem types.Type
		want string
	}{
		{named("Duck"), "DuckDieItems"},
		{named("Duck"), "DuckDieItems"},
		{named("Call"), "CallDieItems"},
		{types.Typ[types.Int64], "Int64DieItems"},
		{types.NewSlice(types.Typ[types.Int64]), "Int64SliceDieItems"},
		{types.NewMap(types.Typ[types.String], types.Typ[types.Int64]), "Int64MapDieItems"},
		{types.Typ[types.String], "die.StringItems"},
	} {
		if got := pg.listType(c.elem, nil); got != c.want {
			t.Errorf("a list of %s is %s, want %s", c.elem, got, c.want)
		}
	}
	if pg.err != nil {
		t.Error(pg.err)
	}
	if _, ok := pg.lists["StringItems"]; ok {
		t.Error("lists of strings are declared, though the library has them")
	}
}

// A name the package declares by hand, or its mutable handle's, isn't used.
func TestListTypeNamesAvoidDeclarations(t *testing.T) {
	for _, taken := range []string{"DuckDieItems", "DuckDieItemsMut"} {
		pg, named := listGen(t, "type "+taken+" struct{}\n")
		if got := pg.listType(named("Duck"), nil); got != "V1DuckDieItems" {
			t.Errorf("with %s declared, a list of ducks is %s, want V1DuckDieItems", taken, got)
		}
		if pg.err != nil {
			t.Error(pg.err)
		}
	}
}

// So of a list map, a name whose elements' type is declared by hand, or the
// die that type embeds.
func TestListMapTypeNamesAvoidDeclarations(t *testing.T) {
	for _, taken := range []string{"DuckDieListMap", "DuckDieListMapMut", "DuckDieElemMut", "duckDieElem"} {
		pg, _ := listGen(t, "type "+taken+" struct{}\n")
		got := pg.handleName("a list of ducks", []string{"DuckDieListMap", "DuckDieListMapByName"}, func(string) bool { return true })
		if got != "DuckDieListMapByName" {
			t.Errorf("with %s declared, a list map of ducks is %s, want DuckDieListMapByName", taken, got)
		}
		if pg.err != nil {
			t.Error(pg.err)
		}
	}
	for list, want := range map[string]string{"DuckDieListMap": "DuckDieElemMut", "DuckDieListMapByName": "DuckDieElemByNameMut"} {
		if got := elemType(list); got != want {
			t.Errorf("the elements of %s are %s, want %s", list, got, want)
		}
	}
}

// Generation fails, saying which names are taken, when all of them are.
func TestListTypeNamesAllDeclared(t *testing.T) {
	pg, named := listGen(t, "type DuckDieItems struct{}\ntype V1DuckDieItems struct{}\n")
	pg.listType(named("Duck"), nil)
	if pg.err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"example.dev/duck/v1", "DuckDieItems, V1DuckDieItems"} {
		if !strings.Contains(pg.err.Error(), want) {
			t.Errorf("error %q doesn't have %q", pg.err, want)
		}
	}
}
