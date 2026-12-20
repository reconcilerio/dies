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
	"fmt"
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

func TestInstrument(t *testing.T) {
	src := `package main

import "fmt"

func main() { fmt.Println("not stepped") }

func Gauge(n int) (err error) {
	x := 1 // a comment
	for i := range n {
		if i == 2 {
			continue
		}
		x += i
	}
	f := func() int {
		return x
	}
	switch x {
	case 1:
		fallthrough
	default:
		_ = f()
	}
	return nil
}
`
	got, err := instrument([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	g := string(got)
	// lines are kept, so the compiler's lines are the learner's
	if a, b := strings.Count(g, "\n"), strings.Count(src, "\n")+2; a != b {
		t.Errorf("instrumented has %d lines, want %d:\n%s", a, b, g)
	}
	for _, want := range []string{
		`package main; import __gauge "reconciler.io/dies/tutorials/internal/gauge"`,
		"}\n\nvar _ = __gauge.Step\n",
		`x := 1; __gauge.Show("x", x); __gauge.Step(8, 8, "x := 1") // a comment`,
		`x += i; __gauge.Show("x", x); __gauge.Step(13, 13, "x += i")`,
		`__gauge.Enter(16, 16, "return x"); defer __gauge.Step(16, 16, "return x"); return x`,
		// each function, its closures' included, ends what started within it
		"func Gauge(n int) (err error) { defer __gauge.Return(__gauge.Call());\n",
		"f := func() int { defer __gauge.Return(__gauge.Call());\n",
		// each statement starts before it
		`__gauge.Enter(8, 8, "x := 1"); x := 1; `,
		`}; __gauge.Show("f", f); __gauge.Step(15, 17, "f := func() int { …")`,
		"\t\tfallthrough\n",
		`_ = f(); __gauge.Step(22, 22, "_ = f()")`,
	} {
		if !strings.Contains(g, want) {
			t.Errorf("instrumented doesn't have %q:\n%s", want, g)
		}
	}
	for _, unwanted := range []string{`"continue"`, `"fallthrough"`, `"case 1: …"`, `"not stepped"); __gauge`} {
		if strings.Contains(g, unwanted) {
			t.Errorf("instrumented has %q:\n%s", unwanted, g)
		}
	}
}

// Only Gauge's own variables are shown: not a closure's, nor another
// function's.
func TestInstrumentShows(t *testing.T) {
	src := `package main

func Gauge(input []byte) {
	var a, _ = 1, 2
	b, c := a, a
	_ = func() { d := b; _ = d }
	if true {
		e := c
		_ = e
	}
}

func helper() { g := 1; _ = g }
`
	got, err := instrument([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	g := string(got)
	for _, want := range []string{
		`var a, _ = 1, 2; __gauge.Show("a", a); __gauge.Step(`,
		`b, c := a, a; __gauge.Show("b", b); __gauge.Show("c", c); __gauge.Step(`,
		`e := c; __gauge.Show("e", e); __gauge.Step(`,
	} {
		if !strings.Contains(g, want) {
			t.Errorf("instrumented doesn't have %q:\n%s", want, g)
		}
	}
	for _, unwanted := range []string{`Show("_"`, `Show("d"`, `Show("g"`} {
		if strings.Contains(g, unwanted) {
			t.Errorf("instrumented has %q:\n%s", unwanted, g)
		}
	}
}

func TestRunGauge(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a gauge")
	}
	r, err := runGauge(context.Background(), gaugePath(t, "patches"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Build != "" || r.Error != "" {
		t.Fatalf("build %q, error %q, output %q", r.Build, r.Error, r.Output)
	}
	type shown struct {
		Name  string                                  `json:"name"`
		Forms map[string]struct{ Text, Error string } `json:"forms"`
	}
	var res struct {
		Steps []struct {
			Line int     `json:"line"`
			Dies []shown `json:"dies"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Steps) != 8 {
		t.Fatalf("%d steps, want 8: the blank, its mutable copy, the feed, and 5 statements", len(res.Steps))
	}
	// the dies a step shows, by name
	at := func(step int) string {
		var names []string
		for _, d := range res.Steps[step].Dies {
			names = append(names, d.Name)
		}
		return strings.Join(names, " ")
	}
	die := func(step int, name string) shown {
		for _, d := range res.Steps[step].Dies {
			if d.Name == name {
				return d
			}
		}
		t.Fatalf("step %d shows %s, not %s", step, at(step), name)
		return shown{}
	}
	// Gauge's variables are shown from the statements that assign them
	if at(0) != "blank" || at(1) != "blank m" {
		t.Errorf("steps 0 and 1 show %q and %q, want blank, then blank m", at(0), at(1))
	}
	// the gauge makes a mutable copy of the blank, and feeds it; the blank
	// never changes
	blank := die(0, "blank").Forms["value"].Text
	if strings.Contains(blank, "name: web") {
		t.Errorf("blank value %q", blank)
	}
	if v := die(1, "m").Forms["value"].Text; v != blank {
		t.Errorf("copy value %q, want the blank's %q", v, blank)
	}
	if v := die(2, "m").Forms["value"].Text; !strings.Contains(v, "name: web") {
		t.Errorf("fed value %q", v)
	}
	if v := die(7, "blank").Forms["value"].Text; v != blank {
		t.Errorf("blank changed to %q", v)
	}
	// setting a value it has is intent, which an apply sends and a merge
	// patch doesn't
	forms := die(3, "m").Forms
	if !strings.Contains(forms["intent"].Text, "set .spec.replicas = 3") {
		t.Errorf("intent %q", forms["intent"].Text)
	}
	if strings.TrimSpace(forms["merge"].Text) != "{}" {
		t.Errorf("merge patch %q, want {}", forms["merge"].Text)
	}
	if !strings.Contains(forms["apply"].Text, `"replicas": 3`) {
		t.Errorf("apply %q", forms["apply"].Text)
	}
	last := die(7, "m").Forms
	if !strings.Contains(last["apply@status"].Text, `"observedGeneration": 4`) || strings.Contains(last["apply@main"].Text, "observedGeneration") {
		t.Errorf("status apply %q, main apply %q", last["apply@status"].Text, last["apply@main"].Text)
	}
	if !strings.Contains(last["base"].Text, "replicas: 3") {
		t.Errorf("base %q, error %q", last["base"].Text, last["base"].Error)
	}
}

func TestRunGaugeFails(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a gauge")
	}
	gauge := func(t *testing.T, edit func(dir string)) *gaugeRun {
		dir := gaugePath(t, "zz-test-"+strings.ToLower(t.Name()[len("TestRunGaugeFails/"):]))
		if err := os.CopyFS(dir, os.DirFS(gaugePath(t, "patches"))); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		edit(dir)
		r, err := runGauge(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	t.Run("build", func(t *testing.T) {
		r := gauge(t, func(dir string) {
			b, _ := os.ReadFile(filepath.Join(dir, "gauge.go"))
			b = []byte(strings.Replace(string(b), "Replicas().Set(5)", `Replicas().Set("5")`, 1))
			os.WriteFile(filepath.Join(dir, "gauge.go"), b, 0o644)
		})
		if !strings.HasPrefix(r.Build, "gauge.go:48:") {
			t.Errorf("build %q, want an error of gauge.go:48", r.Build)
		}
	})
	t.Run("yaml", func(t *testing.T) {
		r := gauge(t, func(dir string) {
			os.WriteFile(filepath.Join(dir, "input.yaml"), []byte("a: [\n"), 0o644)
		})
		// Gauge reads it, and panics, as it can't feed it
		var res struct{ Panic string }
		if err := json.Unmarshal(r.Result, &res); err != nil {
			t.Fatal(err, r.Error)
		}
		if !strings.Contains(res.Panic, "yaml") {
			t.Errorf("panic %q", res.Panic)
		}
	})
	t.Run("panic", func(t *testing.T) {
		r := gauge(t, func(dir string) {
			b, _ := os.ReadFile(filepath.Join(dir, "gauge.go"))
			b = []byte(strings.Replace(string(b), "m.Status().ObservedGeneration().Set(4)", `m.Status().ObservedGeneration().Set(4); panic("stop")`, 1))
			os.WriteFile(filepath.Join(dir, "gauge.go"), b, 0o644)
		})
		var res struct {
			Panic string
			Steps []json.RawMessage
		}
		if err := json.Unmarshal(r.Result, &res); err != nil {
			t.Fatal(err, r.Error)
		}
		if res.Panic != "stop" || len(res.Steps) != 8 {
			t.Errorf("panic %q after %d steps, want stop after 8", res.Panic, len(res.Steps))
		}
	})
}

// gaugePath is a gauge's directory, wherever another test left the working
// directory, as opening the course moves it to the tutorials' root.
func gaugePath(t *testing.T, name string) string {
	t.Helper()
	root, err := findRoot()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, gaugesDir, name)
}

func TestRunGaugeObservers(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a gauge")
	}
	r, err := runGauge(context.Background(), gaugePath(t, "observers"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Build != "" || r.Error != "" {
		t.Fatalf("build %q, error %q, output %q", r.Build, r.Error, r.Output)
	}
	var res struct {
		Steps []struct {
			Line    int    `json:"line"`
			Source  string `json:"source"`
			Calling bool   `json:"calling"`
			Dies    []struct {
				Name      string `json:"name"`
				Observers []struct {
					Target  string            `json:"target"`
					Calls   int               `json:"calls"`
					Called  int               `json:"called"`
					Running bool              `json:"running"`
					New     bool              `json:"new"`
					Lines   map[string][2]int `json:"lines"`
				} `json:"observers"`
			} `json:"dies"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil {
		t.Fatal(err)
	}
	// each step as its line, and each observer as its target's last
	// element: + new, * running, and ×n called
	var got []string
	for _, s := range res.Steps {
		var obs []string
		for _, d := range s.Dies {
			if d.Name != "m" {
				continue
			}
			for _, o := range d.Observers {
				name := o.Target[strings.LastIndex(o.Target, ".")+1:]
				switch {
				case o.New:
					name = "+" + name
				case o.Running:
					name = "*" + name
				case o.Called > 0:
					name = fmt.Sprintf("%s×%d", name, o.Called)
				}
				obs = append(obs, name)
			}
		}
		calling := ""
		if s.Calling {
			calling = "→"
		}
		got = append(got, fmt.Sprintf("%d%s %s", s.Line, calling, strings.Join(obs, " ")))
	}
	// a statement that calls statements of gauge.go, as an observer's, is
	// shown calling (→) before them, and as it returned after
	want := []string{
		// the blank, its mutable copy, and the feed
		"38 ", "42 ", "43 ",
		"48 +spec",
		// the target of ObserveAt, read as it's registered
		"57→ spec", "58 spec",
		"57 spec +image",
		"65 spec image",
		// Replicas().Set(0): the spec's observer pauses, and settles
		"69→ spec image",
		"49 *spec image", "51 *spec image", "50 *spec image", "49 *spec image", "50 *spec image",
		"69 spec×2 image",
		"72 spec image",
		// Image().Set: the spec's observer, as the image is within the
		// spec, then the image's: its target, read for the change, then
		// its label, which calls the spec's observer within it
		"77→ spec image",
		"49 *spec image", "50 *spec image",
		"58 spec *image", "58 spec *image", "58 spec *image", "60 spec *image", "61 spec *image",
		"62→ spec *image",
		"49 *spec *image", "50 *spec *image",
		"62 spec×1 *image",
		"77 spec×1 image×1",
		// observed by neither
		"80 spec image",
		// the atomic stamp: its writes, then its observer, once it returns
		"84→ spec image",
		"85 spec image", "86 spec image", "87 spec image",
		"49 *spec image", "51 *spec image", "50 *spec image", "49 *spec image", "50 *spec image",
		"84 spec×2 image",
	}
	if g, w := strings.Join(got, "\n"), strings.Join(want, "\n"); g != w {
		t.Errorf("steps:\n%s\nwant:\n%s", g, w)
	}
	// where the image's observer's target is, in the value
	last := res.Steps[len(res.Steps)-1].Dies
	image := last[len(last)-1].Observers[1]
	if l := image.Lines["value"]; l[0] == 0 || l[0] != l[1] {
		t.Errorf("image at lines %v, want one line", l)
	}
}

func TestGaugeFiles(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"main.go", "gauge.go", "types.go", "zz_generated.dies.go", "zz_generated.dies_test.go", "gauge_test.go", "service.yaml", "input.yaml", "values.json", "README.md", ".hidden.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := gaugeFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	// gauge.go, the gauge's own types, then the values it reads
	if want := "gauge.go types.go input.yaml service.yaml values.json"; strings.Join(got, " ") != want {
		t.Errorf("files %q, want %q", strings.Join(got, " "), want)
	}
	for _, n := range []string{"../gauge.go", "sub/gauge.go", "", "main.go"} {
		if isGaugeFile(n) {
			t.Errorf("%q is a file to edit", n)
		}
	}
}

func TestRunGaugeOwnTypes(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a gauge")
	}
	// a copy, whose dies mentor generates before it runs
	dir := gaugePath(t, "zz-test-owntypes")
	if err := os.CopyFS(dir, os.DirFS(gaugePath(t, "owntypes"))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	gen, _ := filepath.Glob(filepath.Join(dir, "zz_generated*"))
	for _, f := range gen {
		os.Remove(f)
	}
	// a field of the gauge's own, which gauge.go sets
	types, _ := os.ReadFile(filepath.Join(dir, "types.go"))
	types = []byte(strings.Replace(string(types), "\tServings int32", "\tChef string `json:\"chef,omitempty\"`\n\tServings int32", 1))
	os.WriteFile(filepath.Join(dir, "types.go"), types, 0o644)
	src, _ := os.ReadFile(filepath.Join(dir, "gauge.go"))
	src = []byte(strings.Replace(string(src), "m.Spec().Servings().Set(8)", `m.Spec().Servings().Set(8); m.Spec().Chef().Set("ada")`, 1))
	os.WriteFile(filepath.Join(dir, "gauge.go"), src, 0o644)

	r, err := runGauge(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Build != "" || r.Error != "" {
		t.Fatalf("build %q, error %q, output %q", r.Build, r.Error, r.Output)
	}
	var res struct {
		Steps []struct {
			Dies []struct {
				Name  string                                  `json:"name"`
				Type  string                                  `json:"type"`
				Forms map[string]struct{ Text, Error string } `json:"forms"`
			} `json:"dies"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil {
		t.Fatal(err)
	}
	last := res.Steps[len(res.Steps)-1].Dies
	var value, status string
	for _, d := range last {
		if d.Name == "m" {
			value, status = d.Forms["value"].Text, d.Forms["merge@status"].Text
		}
	}
	for _, want := range []string{"chef: ada", "servings: 8", "amount: 600ml", "rating: 5"} {
		if !strings.Contains(value, want) {
			t.Errorf("value %q, want %q", value, want)
		}
	}
	if !strings.Contains(status, `"rating": 5`) {
		t.Errorf("status merge patch %q", status)
	}

	// marked types diegen can't generate are the build's errors
	os.WriteFile(filepath.Join(dir, "types.go"), append(types, "\n// +die\ntype Broken struct { X Missing }\n"...), 0o644)
	r, err = runGauge(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Build == "" {
		t.Errorf("built, with a type of an undeclared field's")
	}
}

func TestNewGauge(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a gauge")
	}
	root, err := findRoot()
	if err != nil {
		t.Fatal(err)
	}
	c := &course{Root: root}
	for _, from := range []string{"", "owntypes"} {
		name := "zz-test-new-" + from
		if from == "" {
			name += "template"
		}
		dir := gaugePath(t, name)
		t.Cleanup(func() { os.RemoveAll(dir) })
		args := []string{name}
		if from != "" {
			args = append(args, "--from", from)
		}
		if err := c.newGauge(args); err != nil {
			t.Fatal(err)
		}
		if err := c.newGauge(args); err == nil {
			t.Errorf("made %s twice", name)
		}
		if title, _ := gaugeTitle(dir); title != name {
			t.Errorf("title %q, want %q", title, name)
		}
		r, err := runGauge(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		if r.Build != "" || r.Error != "" || len(r.Result) == 0 {
			t.Errorf("%s: build %q, error %q, output %q", name, r.Build, r.Error, r.Output)
		}
	}
	if err := c.newGauge([]string{"Bad_Name"}); err == nil {
		t.Error("made a gauge of a bad name")
	}
}

// With its types, a gauge records the value of each call that returns one,
// and of each variable a statement assigns.
func TestInstrumentValues(t *testing.T) {
	src := `package main

import "strings"

const n = len("abc")

func Gauge() {
	s := strings.ToUpper(strings.TrimSpace(" a "))
	a, b := strings.CutPrefix(s, "x")
	defer strings.ToLower(s)
	println(s)
	_ = []byte(s)
	_ = len("abc")
	for i, r := range s {
		_, _ = i, r
	}
	_, _ = a, b
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "gauge.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	if _, err := (&types.Config{Importer: importer.Default()}).Check("main", fset, []*ast.File{f}, info); err != nil {
		t.Fatal(err)
	}
	got, exprs := instrumentFile(fset, f, []byte(src), info, false)
	g := string(got)
	if a, b := strings.Count(g, "\n"), strings.Count(src, "\n")+2; a != b {
		t.Errorf("instrumented has %d lines, want %d:\n%s", a, b, g)
	}
	id := func(kind, source string) int {
		for _, x := range exprs {
			if x.Kind == kind && x.Source == source {
				return x.ID
			}
		}
		t.Fatalf("no %s %q in %+v", kind, source, exprs)
		return 0
	}
	upper, trim := id("call", `strings.ToUpper(strings.TrimSpace(" a "))`), id("call", `strings.TrimSpace(" a ")`)
	vs, va, vi := id("var", "s"), id("var", "a"), id("var", "i")
	for _, want := range []string{
		// nested calls, each wrapped, the outer first
		fmt.Sprintf(`s := __gauge.V(%d, strings.ToUpper(__gauge.V(%d, strings.TrimSpace(" a ")))); __gauge.V(%d, s); __gauge.Show("s", s); __gauge.Step(`, upper, trim, vs),
		// a call of two values isn't wrapped; its variables are recorded
		fmt.Sprintf(`a, b := strings.CutPrefix(s, "x"); __gauge.V(%d, a); `, va),
		// a deferred call runs later
		"defer strings.ToLower(s); __gauge.Step(",
		// nor one without a value, a conversion, or a constant
		"; println(s); __gauge.Step(",
		"_ = []byte(s); __gauge.Step(",
		`_ = len("abc"); __gauge.Step(`,
		// a range's variables, as each turn starts
		fmt.Sprintf("for i, r := range s { __gauge.V(%d, i); __gauge.V(", vi),
	} {
		if !strings.Contains(g, want) {
			t.Errorf("instrumented doesn't have %q:\n%s", want, g)
		}
	}
	// a variable's ranges are its each mention, in the editor's columns
	for _, x := range exprs {
		if x.Kind == "var" && x.Source == "s" && len(x.Ranges) != 6 {
			t.Errorf("s is mentioned at %v, want 6 places", x.Ranges)
		}
		if x.ID == upper && x.Ranges[0] != [4]int{8, 7, 8, 48} {
			t.Errorf("ToUpper's call is at %v, want 8:7 to 8:48", x.Ranges[0])
		}
	}
}

func TestRunGaugeValues(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a gauge")
	}
	r, err := runGauge(context.Background(), gaugePath(t, "intent"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Build != "" || r.Error != "" {
		t.Fatalf("build %q, error %q, output %q", r.Build, r.Error, r.Output)
	}
	var res struct {
		Steps []struct {
			Source string `json:"source"`
			Values []struct {
				ID   int    `json:"id"`
				Text string `json:"text"`
			} `json:"values"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range res.Steps {
		for _, v := range s.Values {
			got[s.Source+" | "+r.Exprs[v.ID].Source] = v.Text
		}
	}
	for k, want := range map[string]string{
		// a die's field, by its value
		"m.Spec().Replicas().Set(5) | m.Spec().Replicas()":           "3",
		"m.Spec().Paused().Set(true) | m.Spec().Paused()":            "(absent)",
		`patch, err := die.ReleaseMergePatch(sent) | err`:            "nil",
		"latest.Spec.Replicas = ptr.To[int32](8) | ptr.To[int32](8)": "&8",
	} {
		if got[k] != want {
			t.Errorf("%s is %q, want %q", k, got[k], want)
		}
	}
	if s := got["m := fed.DieMutable() | m"]; !strings.HasPrefix(s, "apiVersion: apps/v1\nkind: Deployment\n") {
		t.Errorf("m is %q, want its YAML", s)
	}
}

// Each step records how much the gauge had written by its end, for the
// web view to show what each step wrote.
func TestRunGaugeOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a gauge")
	}
	r, err := runGauge(context.Background(), gaugePath(t, "intent"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Build != "" || r.Error != "" {
		t.Fatalf("build %q, error %q, output %q", r.Build, r.Error, r.Output)
	}
	var res struct {
		Steps []struct {
			Source string `json:"source"`
			Output int    `json:"output"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil {
		t.Fatal(err)
	}
	printed := false
	for _, s := range res.Steps {
		if strings.HasPrefix(s.Source, "fmt.Printf") {
			printed = true
			if got := r.Output[:s.Output]; !strings.HasPrefix(got, "sent {") || !strings.HasSuffix(got, "}\n") {
				t.Errorf("by %s, the output is %q, want what it printed", s.Source, got)
			}
		} else if !printed && s.Output != 0 {
			t.Errorf("by %s, before it printed, the output is %q", s.Source, r.Output[:s.Output])
		}
	}
	if !printed {
		t.Error("no step printed")
	}
}

// A new file of values is a YAML file, which the gauge hasn't already.
func TestGaugeCreate(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, gaugesDir, "p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gauge.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &server{c: &course{Root: root}}
	r, err := s.gaugeCreate(gaugeParams{Name: "p", File: "other.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "other.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.(map[string]any)["content"]; got != string(b) || !strings.Contains(string(b), `die.FeedYAMLFile(blank, "other.yaml")`) {
		t.Errorf("made %q, returned %q", b, got)
	}
	for _, name := range []string{"other.yaml", "gauge.go", "x.json", "../x.yaml", ".x.yaml", "zz_generated.yaml", "a b.yaml", ""} {
		if _, err := s.gaugeCreate(gaugeParams{Name: "p", File: name}); err == nil {
			t.Errorf("made %q, want an error", name)
		}
	}
}

// Only files of values are renamed and deleted.
func TestGaugeRenameDelete(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, gaugesDir, "p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"gauge.go", "types.go", "a.yaml", "b.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := &server{c: &course{Root: root}}
	if _, err := s.gaugeRename(gaugeParams{Name: "p", File: "a.yaml", To: "c.json"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "c.json")); err != nil || string(b) != "a.yaml" {
		t.Errorf("c.json is %q, %v, want a.yaml's", b, err)
	}
	for _, p := range []gaugeParams{
		{File: "c.json", To: "b.yaml"}, // there already
		{File: "missing.yaml", To: "d.yaml"},
		{File: "types.go", To: "d.yaml"},
		{File: "c.json", To: "d.go"},
		{File: "c.json", To: "../d.yaml"},
	} {
		p.Name = "p"
		if _, err := s.gaugeRename(p); err == nil {
			t.Errorf("renamed %s to %s, want an error", p.File, p.To)
		}
	}
	if _, err := s.gaugeDelete(gaugeParams{Name: "p", File: "b.yaml"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.yaml")); !os.IsNotExist(err) {
		t.Errorf("b.yaml is there, %v", err)
	}
	for _, f := range []string{"gauge.go", "types.go", "../p/c.json", "b.yaml"} {
		if _, err := s.gaugeDelete(gaugeParams{Name: "p", File: f}); err == nil {
			t.Errorf("deleted %s, want an error", f)
		}
	}
}

// A stamp's fn shows the die it's passed while it runs, and each die its
// lineage, so that the die a stamp returns can be followed back, through
// the die its fn was passed, to the die stamped.
func TestRunGaugeLineage(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a gauge")
	}
	dir := gaugePath(t, "zz-test-lineage")
	if err := os.CopyFS(dir, os.DirFS(gaugePath(t, "patches"))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	src := `package main

import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
)

func Gauge() {
	d := dieappsv1.DeploymentBlank
	x := d.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Spec().Replicas().Set(3)
	})
	_ = x
}
`
	if err := os.WriteFile(filepath.Join(dir, "gauge.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := runGauge(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Build != "" || r.Error != "" {
		t.Fatalf("build %q, error %q, output %q", r.Build, r.Error, r.Output)
	}
	var res struct {
		Steps []struct {
			Line int `json:"line"`
			Dies []struct {
				Name   string `json:"name"`
				ID     uint64 `json:"id"`
				Source uint64 `json:"source"`
			} `json:"dies"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil {
		t.Fatal(err)
	}
	type lineage struct{ id, source uint64 }
	seen := map[string]lineage{}
	for _, s := range res.Steps {
		for _, d := range s.Dies {
			seen[d.Name] = lineage{d.ID, d.Source}
		}
	}
	d, m, x := seen["d"], seen["m"], seen["x"]
	if d.id == 0 || m.id == 0 || x.id == 0 {
		t.Fatalf("d, the stamp's m, and x should each be shown: %+v", seen)
	}
	if m.source != d.id || x.source != m.id {
		t.Errorf("x should be made from m, made from d: d %+v, m %+v, x %+v", d, m, x)
	}
	// m is shown only as the stamp's fn runs
	if last := res.Steps[len(res.Steps)-1]; slices.ContainsFunc(last.Dies, func(d struct {
		Name   string `json:"name"`
		ID     uint64 `json:"id"`
		Source uint64 `json:"source"`
	}) bool {
		return d.Name == "m"
	}) {
		t.Errorf("m should no longer be shown once the stamp returns")
	}
}
