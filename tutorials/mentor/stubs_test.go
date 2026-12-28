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
	"strings"
	"testing"
)

func TestSplitSolution(t *testing.T) {
	src := `package p

import (
	"fmt"
	"strings"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// Kind returns a kind.
func Kind() string {
	/*mentor:stub
	// TODO(1): read the kind.
	_ = dieappsv1.DeploymentDieBlank
	return ""
	*/
	return fmt.Sprint(dieappsv1.DeploymentDieBlank.Kind().Get())
	/*mentor:end*/
}

/*mentor:solution*/

// Wrapper is the solution's alone, as its markers can be.
type Wrapper struct {
	D die.Die
	B strings.Builder
}

/*mentor:end*/
`
	wantStub := `package p

import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
)

// Kind returns a kind.
func Kind() string {
	// TODO(1): read the kind.
	_ = dieappsv1.DeploymentDieBlank
	return ""
}
`
	wantSolution := `package p

import (
	"fmt"
	"strings"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// Kind returns a kind.
func Kind() string {
	return fmt.Sprint(dieappsv1.DeploymentDieBlank.Kind().Get())
}

// Wrapper is the solution's alone, as its markers can be.
type Wrapper struct {
	D die.Die
	B strings.Builder
}
`
	stub, solution, err := splitSolution("p.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if string(stub) != wantStub {
		t.Errorf("stub:\n%s\nwant:\n%s", stub, wantStub)
	}
	if string(solution) != wantSolution {
		t.Errorf("solution:\n%s\nwant:\n%s", solution, wantSolution)
	}
}

func TestSplitSolutionKeepsAnEmptyImportBlock(t *testing.T) {
	src := `package p

import (
	"strings"
)

func Upper(s string) string {
	/*mentor:stub
	// TODO(1): upper case it.
	return ""
	*/
	return strings.ToUpper(s)
	/*mentor:end*/
}
`
	// the learner's place to import what their code needs
	wantStub := `package p

import ()

func Upper(s string) string {
	// TODO(1): upper case it.
	return ""
}
`
	stub, _, err := splitSolution("p.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if string(stub) != wantStub {
		t.Errorf("stub:\n%s\nwant:\n%s", stub, wantStub)
	}
}

func TestSplitSolutionOfAFileTheStubHasNot(t *testing.T) {
	stub, solution, err := splitSolution("p.go", []byte("/*mentor:solution*/\npackage p\n\nvar X = 1\n/*mentor:end*/\n"))
	if err != nil {
		t.Fatal(err)
	}
	if stub != nil {
		t.Errorf("stub: %q, want none", stub)
	}
	if want := "package p\n\nvar X = 1\n"; string(solution) != want {
		t.Errorf("solution: %q, want %q", solution, want)
	}
}

func TestSplitSolutionMistakes(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"unended", "package p\n\n/*mentor:solution*/\nvar X = 1\n", "has no /*mentor:end*/"},
		{"unended before another", "package p\n\n/*mentor:solution*/\nvar X = 1\n/*mentor:solution*/\n/*mentor:end*/\n", "ends with /*mentor:end*/ before another"},
		{"not alone", "package p\n\nvar X = 1 /*mentor:solution*/\n", "on a line of its own"},
		{"in a type's doc", "package p\n\n// T is.\n/*mentor:solution*/\n// +die\n/*mentor:end*/\ntype T struct{}\n", "within T's doc"},
		{"in a field's doc", "package p\n\ntype T struct {\n\t/*mentor:solution*/\n\t// +required\n\t/*mentor:end*/\n\tX int\n}\n", "within T.X's doc"},
		{"in a type's markers", "package p\n\n/*mentor:solution*/\n// +die\n/*mentor:end*/\n\n// T is.\ntype T struct{}\n", "within T's markers"},
		{"a helper in a task's solution", "package p\n\nfunc F() int {\n\t/*mentor:stub\n\treturn 0\n\t*/\n\treturn f()\n}\n\nfunc f() int {\n\treturn 1\n\t/*mentor:end*/\n}\n", "declares f, which the stub doesn't"},
		{"a helper of the solution alone", "package p\n\nfunc F() int { return 0 }\n\n/*mentor:solution*/\n\nfunc (T) m() {}\n\ntype T struct{}\n\n/*mentor:end*/\n", "declares T.m, which the stub doesn't"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := splitSolution("p.go", []byte(tt.src))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error: %v, want one of %q", err, tt.want)
			}
		})
	}
}

func TestImportName(t *testing.T) {
	for path, want := range map[string]string{
		"fmt":                          "fmt",
		"reconciler.io/dies/client/v2": "client",
		"reconciler.io/dies/v2/die":    "die",
		"github.com/x/go-yaml":         "yaml",
	} {
		if got := importName(path); got != want {
			t.Errorf("importName(%q) = %q, want %q", path, got, want)
		}
	}
}
