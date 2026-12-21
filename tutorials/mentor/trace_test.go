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
	"context"
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInstrumentLesson(t *testing.T) {
	src := `package lesson

func Update(d int, _ string) int {
	n := d + 1
	f := func(m int) int {
		k := m
		return k
	}
	return f(n)
}
`
	fset, f, info := typeCheck(t, src)
	got, _ := instrumentFile(fset, f, []byte(src), info, true)
	g := string(got)
	for _, want := range []string{
		// a function starts a call, with what it was passed, and ends it,
		// with what it returned, its results named to read them: a lone
		// result in parentheses
		"func Update(d int, _ string) (__r0 int) { " +
			`__f := __gauge.Func("Update", []string{"d"}, d); ` +
			`defer func() { __gauge.Returned(__f, recover(), []string{""}, __r0) }(); __gauge.V(`,
		// and shows its parameters
		`__gauge.Local("Update.d", d);`,
		// then a step of the call as it began, at its signature, of its
		// parameters as passed
		`__gauge.Local("Update.d", d); __gauge.Began(__f, 3, 3, "func Update(d int, _ string) int");`,
		// a closure's are named by its function
		"f := func(m int) (__r0 int) { " + `__f := __gauge.Func("Update.func", []string{"m"}, m); `,
		`__gauge.Local("Update.m", m);`,
		// each variable, a closure's included
		`__gauge.Local("Update.n", n); __gauge.Step(4, 4, "n := d + 1")`,
		`__gauge.Local("Update.k", k); __gauge.Step(6, 6, "k := m")`,
	} {
		if !strings.Contains(g, want) {
			t.Errorf("instrumented lacks %q:\n%s", want, g)
		}
	}
	if strings.Contains(g, "__gauge.Show(") || strings.Contains(g, `"Update._"`) {
		t.Errorf("a lesson shows its variables by Local, and not _:\n%s", g)
	}
	if a, b := strings.Count(g, "\n"), strings.Count(src, "\n")+2; a != b {
		t.Errorf("instrumented has %d lines, want %d:\n%s", a, b, g)
	}
}

func TestInstrumentRange(t *testing.T) {
	src := `package lesson

func Sum(ds []int) int {
	n := 0
	for i, d := range ds {
		n += d + i
	}
	for _, d := range ds {
		n -= d
	}
	return n
}
`
	fset, f, info := typeCheck(t, src)
	got, _ := instrumentFile(fset, f, []byte(src), info, true)
	g := string(got)
	// a range's variables are shown as each turn starts, but not _
	for _, want := range []string{
		`__gauge.V(1, i); __gauge.V(2, d);  __gauge.Local("Sum.i", i); __gauge.Local("Sum.d", d);`,
		`__gauge.V(3, d);  __gauge.Local("Sum.d", d);`,
	} {
		if !strings.Contains(g, want) {
			t.Errorf("instrumented lacks %q:\n%s", want, g)
		}
	}
	if strings.Contains(g, `"Sum._"`) {
		t.Errorf("_ shouldn't be shown:\n%s", g)
	}
}

func TestTraceLesson(t *testing.T) {
	if testing.Short() {
		t.Skip("runs a lesson's tests")
	}
	root, err := findRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "lessons", "10-intent", "solution")
	run, trace, err := traceTest(context.Background(), dir, "solution", "-tags=solution", "-run=/^task_5:", dir)
	if err != nil {
		t.Fatal(err)
	}
	p := run.Packages[module+"/lessons/10-intent/solution"]
	if p == nil || p.Result != "pass" {
		t.Fatalf("the solution's tests should pass traced: %+v", p)
	}
	if trace == nil || trace.Error != "" {
		t.Fatalf("no trace: %+v", trace)
	}
	var res struct {
		Calls []struct {
			Func     string `json:"func"`
			Args     []arg  `json:"args"`
			Results  []arg  `json:"results"`
			Returned bool   `json:"returned"`
			Panic    string `json:"panic"`
		} `json:"calls"`
		Steps []struct {
			Line   int    `json:"line"`
			Source string `json:"source"`
			Call   int    `json:"call"`
			Dies   []struct {
				Name  string                           `json:"name"`
				Forms map[string]struct{ Text string } `json:"forms"`
			} `json:"dies"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(trace.Result, &res); err != nil {
		t.Fatal(err)
	}
	// task 5 calls Scale three times: with a conflict, with conflicts only,
	// and with a send that fails
	var funcs []string
	for _, c := range res.Calls {
		funcs = append(funcs, c.Func)
	}
	if want := []string{"Scale", "Scale", "Scale"}; !slices.Equal(funcs, want) {
		t.Fatalf("calls %q, want %q", funcs, want)
	}
	// each call's dies alone: Scale is passed none, the server's Deployment
	// isn't one, and returns one, and an error, which isn't
	for i, c := range res.Calls {
		if !c.Returned || c.Panic != "" {
			t.Errorf("call %d should have returned, not panicked: %q", i+1, c.Panic)
		}
		if len(c.Args) != 0 {
			t.Errorf("call %d's arguments should be its dies, none: %+v", i+1, c.Args)
		}
		if len(c.Results) != 1 {
			t.Fatalf("call %d's results should be its die alone: %+v", i+1, c.Results)
		}
	}
	// the first returns the update, settled: a die, without intent
	if ok := res.Calls[0].Results[0]; ok.Die == nil || ok.Name != "" || ok.Die.Forms["intent"].Text != "" || !strings.Contains(ok.Die.Forms["value"].Text, "replicas: 3") {
		t.Errorf("the first call should return the update, settled, with 3 replicas: %+v", ok)
	}
	// the second gives up, with a nil die
	if gaveUp := res.Calls[1].Results[0]; gaveUp.Text != "nil" || gaveUp.Die != nil {
		t.Errorf("the second call should return a nil die: %+v", gaveUp)
	}
	intents := map[string]bool{}
	var names []string
	var raw struct {
		Steps []map[string]json.RawMessage `json:"steps"`
	}
	if err := json.Unmarshal(trace.Result, &raw); err != nil {
		t.Fatal(err)
	}
	for i, s := range raw.Steps {
		// Scale's first step, before it holds a die, shows none
		if string(s["dies"]) == "null" {
			t.Errorf("step %d's dies are null, not a list", i)
		}
	}
	for _, s := range res.Steps {
		if s.Call < 1 || s.Call > len(res.Calls) {
			t.Errorf("step at line %d is of call %d", s.Line, s.Call)
		}
		for _, d := range s.Dies {
			if !slices.Contains(names, d.Name) {
				names = append(names, d.Name)
			}
			intents[d.Name+": "+d.Forms["intent"].Text] = true
		}
	}
	// Update's mutable die, within its stamp, shows the intent as it's
	// written; Scale's update holds it, after Update returns
	for _, want := range []string{"Update.m: set .spec.replicas = 3", "Scale.update: set .spec.replicas = 3"} {
		if !intents[want] {
			t.Errorf("no step shows %q; dies shown: %q", want, names)
		}
	}
	// a function's dies aren't shown after it returns
	for _, s := range res.Steps {
		if strings.HasPrefix(s.Source, "update, err := Update(") {
			for _, d := range s.Dies {
				if strings.HasPrefix(d.Name, "Update.") {
					t.Errorf("Update's %s is shown after it returned", d.Name)
				}
			}
		}
	}
}

// arg is a value a call of a trace was passed or returned.
type arg struct {
	Name string `json:"name"`
	Text string `json:"text"`
	Die  *struct {
		Forms map[string]struct{ Text string } `json:"forms"`
	} `json:"die"`
}

func TestTraceLessonBuildError(t *testing.T) {
	if testing.Short() {
		t.Skip("runs a lesson's tests")
	}
	// the stub doesn't type-check until its dies are generated: it runs
	// untraced, so the compiler reports what the learner wrote
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.24\n")
	write(t, dir, "exercise.go", "package x\n\nfunc F() { n := 1 }\n")
	write(t, dir, "exercise_test.go", "package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { F() }\n")
	_, trace, _ := traceTest(context.Background(), dir, "", dir)
	if trace != nil {
		t.Errorf("a package that doesn't type-check should run untraced, not %+v", trace)
	}
}

// typeCheck parses and type-checks a file of package lesson, as gaugeTypes
// does.
func typeCheck(t *testing.T, src string) (*token.FileSet, *ast.File, *types.Info) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "exercise.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	if _, err := (&types.Config{Importer: importer.Default()}).Check("lesson", fset, []*ast.File{f}, info); err != nil {
		t.Fatal(err)
	}
	return fset, f, info
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTraceTasks(t *testing.T) {
	if testing.Short() {
		t.Skip("runs a lesson's tests")
	}
	root, err := findRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "lessons", "10-intent", "solution")
	pkg := module + "/lessons/10-intent/solution"
	// task 5 runs first, alone, before the others
	var firstRun *testRun
	var firstTrace *gaugeRun
	run, traces, err := traceTasks(context.Background(), dir, pkg, "solution", dir, 5, func(run *testRun, trace *gaugeRun) {
		firstRun, firstTrace = run, trace
	})
	if err != nil {
		t.Fatal(err)
	}
	if firstRun == nil || firstTrace == nil || traces[5] != firstTrace {
		t.Fatalf("task 5 should run first, and its trace be kept: %+v, %+v", firstRun, firstTrace)
	}
	if fp := firstRun.Packages[pkg]; fp == nil || fp.Result != "pass" || slices.ContainsFunc(fp.Tests, func(r *testResult) bool {
		return r.Task() && !strings.HasPrefix(r.Title(), "task 5:")
	}) {
		t.Fatalf("the first run should be of task 5 alone: %+v", fp)
	}
	p := run.Packages[pkg]
	if p == nil || p.Result != "pass" {
		t.Fatalf("the solution's tests should pass traced: %+v", p)
	}
	tasks := 0
	for _, r := range p.Tests {
		if r.Task() {
			tasks++
		}
	}
	if tasks == 0 || len(traces) != tasks {
		t.Fatalf("%d traces of %d tasks", len(traces), tasks)
	}
	// each task's trace is of its own calls alone
	funcs := func(n int) []string {
		trace := traces[n]
		if trace == nil || trace.Error != "" {
			t.Fatalf("task %d: no trace: %+v", n, trace)
		}
		var res struct {
			Calls []struct {
				Func string `json:"func"`
			} `json:"calls"`
		}
		if err := json.Unmarshal(trace.Result, &res); err != nil {
			t.Fatal(err)
		}
		var fs []string
		for _, c := range res.Calls {
			fs = append(fs, c.Func)
		}
		return fs
	}
	if got, want := funcs(5), []string{"Scale", "Scale", "Scale"}; !slices.Equal(got, want) {
		t.Errorf("task 5 calls %q, want %q", got, want)
	}
	if got := funcs(1); len(got) == 0 || slices.ContainsFunc(got, func(f string) bool { return f != "Describe" }) {
		t.Errorf("task 1 calls %q, want Describe alone", got)
	}
}
