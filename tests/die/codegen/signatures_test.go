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

package codegen_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/unstructured"
)

// Dies and handles have no exported fields, their own or of what they embed,
// as editors suggest those among their methods.
func TestNoExportedFields(t *testing.T) {
	pod := diecorev1.PodSpecDieBlank.DieMutable()
	m := dieappsv1.DeploymentDieBlank.DieMutable()
	for _, v := range []any{
		dieappsv1.DeploymentDieBlank, m, new(unstructured.Object), new(unstructured.ObjectMut),
		pod.Containers(), pod.Containers().DieReadOnly(), pod.Tolerations(), pod.Tolerations().DieReadOnly(),
		pod.NodeSelector(), pod.NodeSelector().DieReadOnly(), pod.HostNetwork(), pod.HostNetwork().DieReadOnly(),
		pod.Priority(), pod.Priority().DieReadOnly(), new(die.AnyValue[string]), new(die.AnyValueMut[string]),
	} {
		typ := reflect.TypeOf(v).Elem()
		for _, f := range reflect.VisibleFields(typ) {
			if f.IsExported() {
				t.Errorf("%s has the field %s", typ, f.Name)
			}
		}
	}
}

// The methods of dies and handles name the types of package die, so that code
// that uses them doesn't have to find and import the packages it is made of.
func TestMethodsNameTypesOfPackageDie(t *testing.T) {
	files, err := filepath.Glob("../../../apis/*/*/zz_generated.dies.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("%d generated files, error %v", len(files), err)
	}
	for _, file := range append(files, "../../../die/zz_generated.handles.go", "../../../die/handles.go", "../../../die/unstructured/unstructured.go") {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !fn.Name.IsExported() {
				continue
			}
			ast.Inspect(fn.Type, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if x, ok := sel.X.(*ast.Ident); ok && slices.Contains([]string{"base", "diebase", "fields", "diefields"}, x.Name) {
						t.Errorf("%s: %s names %s.%s", file, fn.Name.Name, x.Name, sel.Sel.Name)
					}
				}
				return true
			})
		}
	}
}

// The function of a method that is generic only to be compiled where it's
// called is of a type of its own that has the method's type parameter, as gopls
// completes the method's name without type arguments, and a literal of the
// function, only for one: see die.StampFunc.
func TestCallbacksComplete(t *testing.T) {
	stamps, predicates := []string{"DieStampE", "DieStampAtomic", "DieObserve"}, []string{"Filter", "Find", "Any", "Every"}
	for file, want := range map[string][]string{
		"../../../apis/apps/v1/zz_generated.dies.go": slices.Concat(stamps, predicates),
		"../../../die/zz_generated.handles.go":       append(predicates, "DieObserve"),
		"../../../die/handles.go":                    {"DieObserve"},
		"../../../die/unstructured/unstructured.go":  stamps,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]bool{}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !slices.Contains(want, fn.Name.Name) {
				continue
			}
			found[fn.Name.Name] = true
			if fn.Type.TypeParams == nil {
				t.Errorf("%s: %s isn't generic, so it's compiled for every type", file, fn.Name.Name)
				continue
			}
			typ := fn.Type.Params.List[0].Type
			if e, ok := typ.(*ast.Ellipsis); ok {
				typ = e.Elt
			}
			var name, last ast.Expr
			switch typ := typ.(type) {
			case *ast.IndexExpr:
				name, last = typ.X, typ.Index
			case *ast.IndexListExpr:
				name, last = typ.X, typ.Indices[len(typ.Indices)-1]
			}
			if sel, ok := name.(*ast.SelectorExpr); ok {
				name = sel.Sel
			}
			n, ok := name.(*ast.Ident)
			if !ok || !strings.HasSuffix(n.Name, "Func") && !strings.HasSuffix(n.Name, "Predicate") {
				t.Errorf("%s: %s takes a %T, not a declared function type", file, fn.Name.Name, typ)
				continue
			}
			tparam := fn.Type.TypeParams.List[0].Names[0].Name
			if l, ok := last.(*ast.Ident); !ok || l.Name != tparam {
				t.Errorf("%s: the function of %s doesn't have its type parameter, %s", file, fn.Name.Name, tparam)
			}
		}
		for _, name := range want {
			if !found[name] {
				t.Errorf("%s has no %s", file, name)
			}
		}
	}
}
