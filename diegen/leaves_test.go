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
	"bytes"
	"flag"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the die API's handle types")

// The die API's handle types are as diegen writes a die package's: go generate
// runs this test with -update to write them.
func TestLibraryHandles(t *testing.T) {
	const name = "zz_generated.handles.go"
	h, err := readHeader(filepath.Join("..", "hack", "boilerplate.go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	old := header
	header = h
	defer func() { header = old }()
	committed, dir := filepath.Join("..", "die"), t.TempDir()
	if *update {
		dir = committed
	}
	if err := libraryHandles().write(dir, name); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(committed, name))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("die/%s isn't as diegen writes it: run go generate in die", name)
	}
}

// leafGen returns the generator of a package of ducks, with src's declarations
// written by hand, where another package has declared the handles in others.
func leafGen(t *testing.T, src string, others map[string]map[string]bool) (*pkgGen, func(string) types.Type) {
	t.Helper()
	pg, named := listGen(t, src)
	pg.leaves = map[string]*leafType{}
	pg.g = newGenerator()
	// no other package is loaded
	pg.g.leaves = map[string]map[string]bool{"example.dev/pond/v1": {}, "time": {}}
	for path, names := range others {
		pg.g.leaves[path] = names
	}
	return pg, named
}

// A leaf's handle type is the die API's for a common type, and is otherwise
// named by the leaf's type.
func TestLeafTypeNames(t *testing.T) {
	pg, named := leafGen(t, "type Call string\n", nil)
	depth := namedType("example.dev/pond/v1", "Depth")
	for _, c := range []struct {
		typ      types.Type
		optional bool
		want     string
	}{
		{types.Typ[types.String], false, "die.StringValue"},
		{types.Typ[types.Int32], true, "die.Int32Optional"},
		{types.NewSlice(types.Typ[types.Uint8]), false, "die.ByteSliceValue"},
		{types.NewMap(types.Typ[types.String], types.Typ[types.String]), false, "die.StringMapValue"},
		{namedType("k8s.io/apimachinery/pkg/api/resource", "Quantity"), true, "die.QuantityOptional"},
		{named("Call"), false, "CallDieValue"},
		{named("Call"), false, "CallDieValue"},
		{named("Call"), true, "CallDieOptional"},
		{types.Typ[types.Float64], false, "Float64DieValue"},
		{types.NewMap(types.Typ[types.String], named("Call")), false, "CallMapDieValue"},
		{depth, false, "DepthDieValue"},
	} {
		if got := pg.leafType(c.typ, c.optional); got != c.want {
			t.Errorf("a leaf of %s, optional %t, is %s, want %s", c.typ, c.optional, got, c.want)
		}
	}
	if pg.err != nil {
		t.Error(pg.err)
	}
}

// A type's own die package's handle is used where it declares that kind.
func TestLeafTypeNamesOfOwner(t *testing.T) {
	pg, _ := leafGen(t, "", map[string]map[string]bool{"example.dev/pond/v1": {"DepthDieValue": true}})
	depth := namedType("example.dev/pond/v1", "Depth")
	if got := pg.leafType(depth, false); !strings.HasSuffix(got, ".DepthDieValue") {
		t.Errorf("got %s, want the pond's DepthDieValue", got)
	}
	if got := pg.leafType(depth, true); got != "DepthDieOptional" {
		t.Errorf("got %s, want DepthDieOptional, which the pond doesn't declare", got)
	}
}

// A name of the package's own type, or that it declares by hand, isn't used
// for another type.
func TestLeafTypeNamesAvoidDeclarations(t *testing.T) {
	depth := namedType("example.dev/pond/v1", "Depth")
	for _, src := range []string{"type Depth int\n", "type DepthDieValue struct{}\n", "type DepthDieValueMut struct{}\n"} {
		pg, _ := leafGen(t, src, nil)
		if got := pg.leafType(depth, false); got != "V1DepthDieValue" {
			t.Errorf("with %q, got %s, want V1DepthDieValue", src, got)
		}
		if pg.err != nil {
			t.Error(pg.err)
		}
	}
	pg, _ := leafGen(t, "type DepthDieValue struct{}\ntype V1DepthDieValue struct{}\n", nil)
	pg.leafType(depth, false)
	if pg.err == nil || !strings.Contains(pg.err.Error(), "DepthDieValue, V1DepthDieValue") {
		t.Errorf("error %v doesn't have the names tried", pg.err)
	}
}
