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
	"reflect"
	"strings"
	"testing"
)

func TestFragmentsOfEveryLesson(t *testing.T) {
	c, err := openCourse()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range c.Lessons {
		files := committed(t, l)
		frags, err := fragments(l, files, nil)
		if err != nil {
			t.Errorf("%s: %v", l.Dir, err)
			continue
		}
		ts, err := tasks(l)
		if err != nil {
			t.Fatal(err)
		}
		if len(ts) == 0 {
			t.Errorf("%s: no tasks", l.Dir)
		}
		for _, tk := range ts {
			if f := frags[tk.Number]; f == nil || len(f.Spans) == 0 {
				t.Errorf("%s: task %d has no fragment", l.Dir, tk.Number)
			}
		}
	}
}

// committed returns a lesson's files as they are, or, if a learner working
// through the course has them mid-edit, as they're committed.
func committed(t *testing.T, l lesson) map[string][]byte {
	t.Helper()
	names, err := learnerFiles(l)
	if err != nil {
		t.Fatal(err)
	}
	files, err := readFiles(l.Lesson(), names)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := allRegions(files); err == nil {
		return files
	}
	return pristineFiles(l, "HEAD", names)
}

func names(f *fragment) []string {
	var ns []string
	for _, s := range f.Spans {
		ns = append(ns, s.File+":"+strings.Join(s.Names, ","))
	}
	return ns
}

func TestFragmentEdgeCases(t *testing.T) {
	c, err := openCourse()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		lesson string
		task   int
		want   []string
	}{
		// lesson.json names the types of the task, whose TODO is on one
		{"owntypes", 1, []string{"exercise.go:Recipe,RecipeSpec,Ingredient,RecipeStatus"}},
		// a TODO in a file's doc
		{"foreign", 1, []string{"doc.go:package"}},
		// a TODO above a declaration, which asks for one of its own
		{"foreign", 3, []string{"exercise.go:Preheat"}},
		// several tasks in one declaration
		{"markers", 1, []string{"exercise.go:BookingSpec"}},
		{"markers", 5, []string{"exercise.go:BookingSpec"}},
		{"logic", 3, []string{"exercise.go:OrderItemDie.DieValidate"}},
		// one task's TODOs twice in one declaration
		{"conversion", 2, []string{"exercise.go:Tags"}},
		{"conversion", 4, []string{"exercise.go:bindings"}},
	}
	for _, tt := range tests {
		l, err := c.find(tt.lesson)
		if err != nil {
			t.Fatal(err)
		}
		frags, err := fragments(l, committed(t, l), nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := names(frags[tt.task]); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s task %d: got %v, want %v", tt.lesson, tt.task, got, tt.want)
		}
	}
}

func TestFragmentFollowsNewDeclaration(t *testing.T) {
	src := `package p

// TODO(1): declare a marker here.

// F does something.
func F() {
	// TODO(2): do it.
}
`
	regions, err := fileRegions("x.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	r := regionAt(regions, 3)
	if r == nil || !r.todos[1] || !r.floating[1] || !r.todos[2] || r.floating[2] {
		t.Fatalf("got %+v", r)
	}
	// once the learner declares something under the TODO, the TODO is its
	added := strings.Replace(src, "here.\n", "here.\n// +marker\ntype _ = int\n", 1)
	regions, err = fileRegions("x.go", []byte(added))
	if err != nil {
		t.Fatal(err)
	}
	r = regionAt(regions, 3)
	if r == nil || !reflect.DeepEqual(r.Names, []string{"_"}) || r.todos[2] {
		t.Fatalf("got %+v", r)
	}
}

func TestParseFailures(t *testing.T) {
	lines := []string{
		"✗ The Deployment Named returns should be named \"web\".",
		"    got:  \"\"",
		"    want: \"web\"",
		"    Hint: set the name on it.",
		"✗ Your code panicked.",
		"    panic: boom",
	}
	got := parseFailures(lines)
	want := []failure{
		{Message: "The Deployment Named returns should be named \"web\".", Details: []string{"got:  \"\"", "want: \"web\""}, Hints: []string{"set the name on it."}},
		{Message: "Your code panicked.", Details: []string{"panic: boom"}, Panic: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got, want)
	}
}

func TestParseBuildErrors(t *testing.T) {
	got := parseBuildErrors([]string{
		"# reconciler.io/dies/tutorials/lessons/02-stamping",
		"lessons/02-stamping/exercise.go:26:2: declared and not used: x",
	})
	want := []buildError{{File: "lessons/02-stamping/exercise.go", Line: 26, Col: 2, Message: "declared and not used: x"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v", got)
	}
}

func TestFragmentKeepsDeclarationsWithoutTheTODO(t *testing.T) {
	pristine := map[string][]byte{"x.go": []byte("package p\n\nfunc F() {\n\t// TODO(1): do it.\n}\n\nfunc G() {\n\t// TODO(2): do it.\n}\n")}
	solved := map[string][]byte{"x.go": []byte("package p\n\nimport \"fmt\"\n\nfunc F() {\n\tfmt.Println()\n}\n\nfunc G() {\n\t// TODO(2): do it.\n}\n")}
	frags, err := fragments(lesson{}, solved, pristine)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := frags[1].Spans, []span{{File: "x.go", Start: 5, End: 7, Names: []string{"F"}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestImportSpans(t *testing.T) {
	files := map[string][]byte{
		"a.go": []byte("package p\n\nimport (\n\t\"fmt\"\n)\n\nimport \"os\"\n\nfunc F() { fmt.Println(os.Args) }\n"),
		"b.go": []byte("package p\n"),
	}
	got := importSpans(files)
	want := []span{{File: "a.go", Start: 3, End: 7, Names: []string{"import"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
