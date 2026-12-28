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
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// generatedName is a name of the scheme that names.go says, or that of a list's
// constructor.
var generatedName = regexp.MustCompile(`^\w+` + dieSuffix + `(` + strings.Join([]string{roleBlank, roleFields, roleValue, roleOptional, roleItems, roleMap, roleListMap, roleElem, roleKey}, "|") + `)?(By\w+)?(` + mutSuffix + `)?$`)

// upstreamNames are the names of generated dies that upstream API packages have
// too.
var upstreamNames = []string{"SchemeGroupVersion", "SchemeBuilder", "AddToScheme", "addKnownTypes"}

// Every name that generated dies declare says that it's generated, or is one that
// upstream API packages have too.
func TestGeneratedNames(t *testing.T) {
	files := 0
	for _, dir := range []string{"apis", "examples"} {
		err := filepath.WalkDir(filepath.Join("..", dir), func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.Name() != diesFile {
				return err
			}
			files++
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, name := range declaredNames(f) {
				if name != "_" && name != annotatedName && !slices.Contains(upstreamNames, name) && !generatedName.MatchString(name) {
					t.Errorf("%s declares %s, which doesn't say it's generated", path, name)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files == 0 {
		t.Error("no generated dies")
	}
}

// declaredNames returns the names a file declares, but for its methods'.
func declaredNames(f *ast.File) []string {
	var names []string
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				names = append(names, d.Name.Name)
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					names = append(names, s.Name.Name)
				case *ast.ValueSpec:
					for _, n := range s.Names {
						names = append(names, n.Name)
					}
				}
			}
		}
	}
	return names
}

// A handle of a type isn't named as the die of another type is.
func TestNamesAreOfOneType(t *testing.T) {
	if got := roleName("Extra", roleValue); got != "ExtraDieValue" || got == dieTypeName("ExtraValue") {
		t.Errorf("a leaf of Extra is %s", got)
	}
	for name, want := range map[string]string{
		blankName("Pod"):                         "PodDieBlank",
		fieldsName("PodSpec"):                    "podSpecDieFields",
		newName(mutName(dieTypeName("PodList"))): "NewPodListDieMut",
	} {
		if name != want {
			t.Errorf("got %s, want %s", name, want)
		}
	}
}
