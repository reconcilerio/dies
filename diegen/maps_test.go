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

// mapGen is leafGen, of a package that has declared no map handles.
func mapGen(t *testing.T, src string, others map[string]map[string]bool) (*pkgGen, func(string) types.Type) {
	t.Helper()
	pg, named := leafGen(t, src, others)
	pg.maps = map[string]*mapType{}
	return pg, named
}

// A map's handle type is named by its element, and by its key unless that is a
// string, and is the die API's for a map of strings to strings.
func TestMapTypeNames(t *testing.T) {
	pg, named := mapGen(t, "type Call string\n", nil)
	str := types.Typ[types.String]
	quantity := namedType("k8s.io/apimachinery/pkg/api/resource", "Quantity")
	pg.g.leaves["k8s.io/apimachinery/pkg/api/resource"] = map[string]bool{}
	for _, c := range []struct {
		key, elem types.Type
		want      string
	}{
		{str, str, "die.StringMap"},
		{str, quantity, "QuantityDieMap"},
		{str, quantity, "QuantityDieMap"},
		{named("Call"), quantity, "QuantityDieMapByCall"},
		{named("Call"), str, "StringDieMapByCall"},
		{str, types.NewSlice(types.Typ[types.Uint8]), "ByteSliceDieMap"},
	} {
		if got := pg.mapType(c.key, c.elem); got != c.want {
			t.Errorf("a map of %s to %s is %s, want %s", c.key, c.elem, got, c.want)
		}
	}
	if pg.err != nil {
		t.Error(pg.err)
	}
}

// The die package of a map's element or key declares its handle, where its own
// dies have such a map.
func TestMapTypeNamesOfOwner(t *testing.T) {
	pg, _ := mapGen(t, "", map[string]map[string]bool{"example.dev/pond/v1": {"Int64DieMapByDepth": true, "DepthDieMap": true}})
	str, depth := types.Typ[types.String], namedType("example.dev/pond/v1", "Depth")
	if got := pg.mapType(depth, types.Typ[types.Int64]); !strings.HasSuffix(got, ".Int64DieMapByDepth") {
		t.Errorf("got %s, want the pond's Int64DieMapByDepth", got)
	}
	if got := pg.mapType(str, depth); !strings.HasSuffix(got, ".DepthDieMap") {
		t.Errorf("got %s, want the pond's DepthDieMap", got)
	}
	if got := pg.mapType(depth, types.Typ[types.Int32]); got != "Int32DieMapByDepth" {
		t.Errorf("got %s, want Int32DieMapByDepth, which the pond doesn't declare", got)
	}
}

// A name the package declares by hand, or has given another map, isn't used.
func TestMapTypeNamesAvoidDeclarations(t *testing.T) {
	str, depth := types.Typ[types.String], namedType("example.dev/pond/v1", "Depth")
	pg, _ := mapGen(t, "type DepthDieMapMut struct{}\n", nil)
	if got := pg.mapType(str, depth); got != "V1DepthDieMap" {
		t.Errorf("got %s, want V1DepthDieMap", got)
	}
	pg, named := mapGen(t, "type Depth int\n", nil)
	first, second := pg.mapType(str, named("Depth")), pg.mapType(str, depth)
	if first != "DepthDieMap" || second != "V1DepthDieMap" {
		t.Errorf("got %s and %s, want DepthDieMap and V1DepthDieMap", first, second)
	}
	if pg.err != nil {
		t.Error(pg.err)
	}
	pg, _ = mapGen(t, "type DepthDieMap struct{}\ntype V1DepthDieMap struct{}\n", nil)
	pg.mapType(str, depth)
	if pg.err == nil || !strings.Contains(pg.err.Error(), "DepthDieMap, V1DepthDieMap") {
		t.Errorf("error %v doesn't have the names tried", pg.err)
	}
}
