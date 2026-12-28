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
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// listMapsOf returns the names of the list maps of a package of ports: one whose
// Port has the markers, and whose Spec has a list of them for each of the keys,
// such as "name" or "number,protocol". src is written in it by hand.
func listMapsOf(t *testing.T, markers []string, lists []string, src string) ([]string, error) {
	t.Helper()
	b := &strings.Builder{}
	b.WriteString("package v1\n\n// +die\n")
	for _, m := range markers {
		b.WriteString("// " + m + "\n")
	}
	b.WriteString("type Port struct {\n\tName string `json:\"name\"`\n\tNumber int32 `json:\"number\"`\n\tProtocol string `json:\"protocol\"`\n}\n\n// +die\ntype Spec struct {\n")
	for _, l := range lists {
		field := listMapBy(strings.Split(l, ","))
		b.WriteString("\t// +listType=map\n")
		for k := range strings.SplitSeq(l, ",") {
			b.WriteString("\t// +listMapKey=" + k + "\n")
		}
		b.WriteString("\t" + field + " []Port `json:\"" + field + "\"`\n")
	}
	b.WriteString("}\n\n" + src)

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "types.go", b.String(), parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	pkg, err := (&types.Config{Importer: importer.Default()}).Check("example.dev/ports/v1", fset, []*ast.File{f}, info)
	if err != nil {
		t.Fatal(err)
	}
	p := &packages.Package{Name: "v1", PkgPath: pkg.Path(), Fset: fset, Syntax: []*ast.File{f}, Types: pkg, TypesInfo: info}
	g := newGenerator()
	g.index(p)
	m, err := g.collect(p)
	if err != nil {
		t.Fatal(err)
	}
	pg := &pkgGen{pkgMeta: m, g: g, f: newFile("v1"), specs: map[*types.Named]*typeSpec{}, dies: map[string]bool{}, lists: map[string]*listType{}}
	if pg.listMaps = pg.listMapNames(); pg.err != nil {
		return nil, pg.err
	}
	// as emit does: the names given, those of the fields, twice, as an accessor
	// of each die asks, and those only marked
	pg.nameListMaps(true)
	port := pkg.Scope().Lookup("Port").Type()
	for range 2 {
		for _, l := range lists {
			pg.listMapType(port, strings.Split(l, ","))
		}
	}
	pg.nameListMaps(false)
	return slices.Sorted(maps.Keys(pg.lists)), pg.err
}

// The list maps of a type are named by it, or by their keys too when it's listed
// by several sets of them, whichever field is first, or as a marker says.
func TestListMapNames(t *testing.T) {
	for _, c := range []struct {
		name           string
		markers, lists []string
		src            string
		want           []string
	}{
		{name: "one set of keys", lists: []string{"name"}, want: []string{"PortDieListMap"}},
		{name: "one set of several keys", lists: []string{"number,protocol"}, want: []string{"PortDieListMap"}},
		{name: "several sets", lists: []string{"name", "number,protocol"}, want: []string{"PortDieListMapByName", "PortDieListMapByNumberProtocol"}},
		{name: "one set in two orders", lists: []string{"number,protocol", "protocol,number"}, want: []string{"PortDieListMapByNumberProtocol", "PortDieListMapByProtocolNumber"}},
		{name: "a set listed only elsewhere", markers: []string{"+die:listMap:keys=number"}, lists: []string{"name"}, want: []string{"PortDieListMapByName", "PortDieListMapByNumber"}},
		{name: "a name", markers: []string{"+die:listMap:keys={number,protocol},name=Endpoint"}, lists: []string{"name", "number,protocol"}, want: []string{"EndpointDieListMap", "PortDieListMapByName"}},
		{name: "a name of the only set", markers: []string{"+die:listMap:keys=name,name=Endpoint"}, lists: []string{"name"}, want: []string{"EndpointDieListMap"}},
		{name: "the plain name", markers: []string{"+die:listMap:keys=name,name=Port"}, lists: []string{"number", "name"}, want: []string{"PortDieListMap", "PortDieListMapByNumber"}},
		{name: "a name declared by hand", lists: []string{"name"}, src: "type PortDieListMap struct{}\n", want: []string{"PortDieListMapByName"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := listMapsOf(t, c.markers, c.lists, c.src)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
			slices.Reverse(c.lists)
			if got, err = listMapsOf(t, c.markers, c.lists, c.src); err != nil || !slices.Equal(got, c.want) {
				t.Errorf("with the fields in the other order, got %v, %v, want %v", got, err, c.want)
			}
		})
	}
}

// Generation fails, once, saying what is wrong with a marker.
func TestListMapNameErrors(t *testing.T) {
	const endpoint = "+die:listMap:keys={number,protocol},name=Endpoint"
	for _, c := range []struct {
		name    string
		markers []string
		src     string
		want    string
	}{
		{"no keys", []string{"+die:listMap:name=Endpoint"}, "", "it needs the keys"},
		{"an unknown key", []string{"+die:listMap:keys={number,proto},name=Endpoint"}, "", `the type has no field "proto"`},
		{"an unexported name", []string{"+die:listMap:keys=name,name=endpoint"}, "", `the name "endpoint" is not an exported Go name`},
		{"no name", []string{"+die:listMap:keys=name,name="}, "", `the name "" is not an exported Go name`},
		{"two names of a set", []string{endpoint, "+die:listMap:keys={number,protocol},name=Socket"}, "", "both Endpoint and Socket"},
		{"a name of two sets", []string{endpoint, "+die:listMap:keys=name,name=Endpoint"}, "", "the name Endpoint is taken"},
		{"a declared list map", []string{endpoint}, "type EndpointDieListMap struct{}\n", "the name Endpoint is taken"},
		{"a declared mutable list map", []string{endpoint}, "type EndpointDieListMapMut struct{}\n", "the name Endpoint is taken"},
		{"a declared element", []string{endpoint}, "type EndpointDieElemMut struct{}\n", "the name Endpoint is taken"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := listMapsOf(t, c.markers, []string{"name", "number,protocol"}, c.src)
			if err == nil {
				t.Fatal("no error")
			}
			if got := err.Error(); strings.Count(got, c.want) != 1 || strings.Contains(got, "\n") || !strings.Contains(got, "+die:listMap") {
				t.Errorf("error %q, want one of the marker, that has %q", got, c.want)
			}
		})
	}
}

// The key of a list map of several keys, and its elements, are named as it is.
func TestListMapElemAndKeyNames(t *testing.T) {
	for _, c := range []struct{ list, elem, key string }{
		{"PortDieListMap", "PortDieElemMut", "PortDieKey"},
		{"PortDieListMapByNumberProtocol", "PortDieElemByNumberProtocolMut", "PortDieKeyByNumberProtocol"},
		{"EndpointDieListMap", "EndpointDieElemMut", "EndpointDieKey"},
	} {
		if elem, key := elemType(c.list), keyType(c.list); elem != c.elem || key != c.key {
			t.Errorf("%s has elements %s and key %s, want %s and %s", c.list, elem, key, c.elem, c.key)
		}
	}
}
