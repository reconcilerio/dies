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

// Package gauge runs a gauge: a function of the learner's that makes dies,
// from blanks, of resources it reads, and changes them. mentor runs
// the gauge with each statement of the learner's code followed by a call to
// [Step], which records each die the gauge shows, in each form it can be
// released as, so that the web view can step through what each statement
// did.
//
// A gauge is a directory of the tutorials, package main, of:
//
//   - gauge.go: the learner's Gauge function
//   - the values Gauge reads, such as input.yaml: each .yaml, .yml or .json
//     file, which the web view edits
//   - Go files of the gauge's own types, if any, which the web view edits:
//     marked for dies, mentor generates their dies before each run
//   - main.go: func main() { gauge.Run(Gauge) }
//   - README.md: what the gauge shows, its title the first heading
//
// mentor gauge new <name> [--from <gauge>] makes one.
//
// Gauge makes its dies as any code does, and reads what it feeds them as any
// program does: embedded, or by a path relative to gauge.go, as a gauge runs
// in its directory:
//
//	//go:embed input.yaml
//	var input []byte
//
//	func Gauge() {
//		blank := dieappsv1.DeploymentDieBlank
//		m := blank.DieMutable()
//		if err := die.FeedYAML(m, input); err != nil {
//			panic(err)
//		}
//		// …
//	}
//
// mentor shows each variable of Gauge's that holds a die, by its name, from
// the statement that assigns it: see [Show].
//
// A die's observers are shown with it: what each observes, and where that is
// in the die's YAML, and the steps that called it. The statements of an
// observer the learner wrote are steps of their own, shown as within it.
//
// Run outside mentor, a gauge runs as any program does, and records nothing.
package gauge

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/base"
	"sigs.k8s.io/yaml"
)

// OutEnv names the file mentor reads a run's steps from.
const OutEnv = "GAUGE_OUT"

// maxSteps keeps a loop from recording without end.
const maxSteps = 1000

// Form is a die released in one form, or the error releasing it returned.
type Form struct {
	Text  string `json:"text"`
	Error string `json:"error,omitempty"`
}

// Shown is a die as a step left it, each form by name, such as "value",
// "intent" or "apply@status": see [forms].
type Shown struct {
	Name  string          `json:"name"`
	Type  string          `json:"type"`
	Forms map[string]Form `json:"forms"`
	// ID is the identity of the die's root, and At where the die is
	// within it; Source is the identity of the root the die's root was made
	// from, and SourceAt where in it, so that the web view can follow a
	// die back through the dies it was made from: see [base.Lineage].
	ID       uint64 `json:"id,omitempty"`
	At       string `json:"at,omitempty"`
	Source   uint64 `json:"source,omitempty"`
	SourceAt string `json:"sourceAt,omitempty"`
	// Observers are the die's observers: see [Observer].
	Observers []Observer `json:"observers,omitempty"`
}

// Snapshot is the dies the gauge shows after a statement of the learner's
// code ran.
type Snapshot struct {
	Line    int     `json:"line"`
	EndLine int     `json:"endLine"`
	Source  string  `json:"source"`
	Dies    []Shown `json:"dies"`
	// Calling marks the step of a statement as it calls statements of
	// gauge.go, the steps that follow, before its own step, after: see
	// [Enter].
	Calling bool `json:"calling,omitempty"`
	// Output is how much the gauge had written, in bytes of its stdout
	// and stderr together, when the statement finished, or -1 if that
	// isn't known: mentor gives both as one file, to know.
	Output int64 `json:"output"`
	// Values are the values of gauge.go's expressions the statement
	// evaluated: see [V].
	Values []Value `json:"values,omitempty"`
	// Call is the number of the call the step is of, from 1, of a lesson's
	// trace, whose test calls its functions: see [Func].
	Call int `json:"call,omitempty"`
	// Panic is, of a step of a statement that panicked, the panic: see
	// [Returned].
	Panic string `json:"panic,omitempty"`
}

// Value is the value of an expression of gauge.go, by the id mentor gave
// it, as a step last evaluated it.
type Value struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
	// Type is the value's dynamic type.
	Type string `json:"type,omitempty"`
	// Count is how many times the step evaluated it.
	Count int `json:"count"`
}

// Result is what a run recorded.
type Result struct {
	Steps     []Snapshot `json:"steps"`
	Truncated bool       `json:"truncated,omitempty"`
	// Calls are the calls a lesson's test made of its functions, in order,
	// each a step's Call: see [Func].
	Calls []CallInfo `json:"calls,omitempty"`
	// Panic is a panic that stopped the run, after its last step.
	Panic string `json:"panic,omitempty"`
	Stack string `json:"stack,omitempty"`
}

// CallInfo is a call a lesson's test made of one of its functions: the dies
// it was passed, as it started, and those it returned, or the panic that
// ended it.
type CallInfo struct {
	Func    string `json:"func"`
	Args    []Arg  `json:"args"`
	Results []Arg  `json:"results"`
	// Returned is whether it returned, and Panic the panic that ended it,
	// if it didn't.
	Returned bool   `json:"returned"`
	Panic    string `json:"panic,omitempty"`
}

// Arg is a die a call was passed or returned, as it was then: its text, as
// a hover shows it, and each form it releases as, as a step shows it.
type Arg struct {
	// Name is the parameter's or result's name, or empty of a result
	// without one.
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	Text string `json:"text"`
	// Die is the value's forms, if it's a die.
	Die *Shown `json:"die,omitempty"`
}

// maxCalls keeps a test that calls without end from recording without end.
const maxCalls = 200

// args are the dies of a call's values, by name, as they are: a value that
// isn't a die isn't one. A nil die, as a function returns with its error,
// is, without forms.
func args(names []string, vals []any) []Arg {
	out := []Arg{}
	for i, v := range vals {
		d, ok := v.(die.Die)
		if !ok {
			continue
		}
		a := Arg{}
		if i < len(names) {
			a.Name = names[i]
		}
		a.Text, a.Type = describe(v)
		if rv := reflect.ValueOf(d); rv.Kind() != reflect.Pointer || !rv.IsNil() {
			a.Die = &Shown{Name: a.Name, Type: typeName(d), Forms: forms(d)}
		}
		out = append(out, a)
	}
	return out
}

type watched struct {
	name string
	d    func() die.Die
	// depth is, of a local, how many functions of gauge.go were running as
	// it was shown, its own included: it's shown until its function
	// returns. It's 0 of a die shown for the rest of the run.
	depth int
}

var (
	result Result
	dies   []watched
	// values are those of the step being run, recorded by its Step
	values []Value
	// recording is whether mentor reads what the run records
	recording = os.Getenv(OutEnv) != ""
)

// maxValues keeps a step that evaluates many expressions from recording
// without end.
const maxValues = 200

// maxText keeps a value's text to what a hover can show.
const maxText = 4000

// Run runs Gauge, recording a step after each statement of gauge.go.
func Run(gauge func()) {
	defer finish()
	gauge()
}

// Test runs a lesson's tests, recording a step after each statement of its
// exercise.go, as mentor traces a task: mentor gives the test a TestMain of
//
//	func TestMain(m *testing.M) { os.Exit(gauge.Test(m)) }
func Test(m interface{ Run() int }) int {
	defer finish()
	return m.Run()
}

// Local shows a variable, or a parameter, of a function of a lesson's
// exercise.go, by its name, if it holds a die, until its function returns:
// mentor calls it after each statement that assigns or declares one, and of
// each parameter as the function starts. Its name is qualified by its
// function's, such as Update.m, as each function's variables are shown.
//
// A variable that holds no die, nil, as a function that returns none
// leaves it, isn't shown, nor is the die it held before, as of a loop's
// turn before.
func Local(name string, v any) {
	d, ok := v.(die.Die)
	if v != nil && !ok {
		return
	}
	if rv := reflect.ValueOf(d); v == nil || (rv.Kind() == reflect.Pointer && rv.IsNil()) {
		dies = slices.DeleteFunc(dies, func(w watched) bool { return w.name == name && w.depth == depth })
		return
	}
	for i := range dies {
		if dies[i].name == name && dies[i].depth == depth {
			dies[i].d = func() die.Die { return d }
			return
		}
	}
	dies = append(dies, watched{name: name, d: func() die.Die { return d }, depth: depth})
}

// Show shows a variable of Gauge's in each step after this one, by its name,
// if it holds a die: mentor calls it after each statement of Gauge that
// assigns or declares one, before its Step.
func Show(name string, v any) {
	d, ok := v.(die.Die)
	if !ok {
		return
	}
	if rv := reflect.ValueOf(d); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return
	}
	Watch(name, d)
}

// Watch shows a die in each step after this one, by name, as it is then,
// such as one Gauge doesn't assign to a variable of its own. Watching a name
// again replaces the die shown by it, as after a stamp returns a new one:
//
//	gauge.Watch("status", m.Status())
func Watch(name string, d die.Die) {
	for i := range dies {
		if dies[i].name == name {
			dies[i].d = func() die.Die { return d }
			return
		}
	}
	dies = append(dies, watched{name: name, d: func() die.Die { return d }})
}

// Step records the dies the gauge shows after the statement of gauge.go at
// lines line to endLine, whose source is source. mentor calls it after each
// statement.
func Step(line, endLine int, source string) {
	if !recording {
		return
	}
	// the statement is done: its frame, and those of statements within it
	// that didn't finish, as a return within an if
	for k := len(frames) - 1; k >= 0 && frames[k].depth == depth; k-- {
		if frames[k].line == line && frames[k].endLine == endLine {
			frames = frames[:k]
			break
		}
	}
	snapshot(Snapshot{Line: line, EndLine: endLine, Source: source}, nil)
}

// snapshot records a step, of the dies as they are, and the values
// evaluated since the last step. A calling step shows the observers running
// as they were as its statement started, from running, and none called.
func snapshot(s Snapshot, running map[string]map[int]bool) {
	if len(result.Steps) >= maxSteps {
		result.Truncated = true
		return
	}
	s.Output, s.Values = written(), values
	s.Call = len(result.Calls)
	values = nil
	// a step that shows no die shows an empty list, not null
	s.Dies = []Shown{}
	for i, w := range dies {
		// a local of a call shadows one of the same name of a call
		// running it, as a function's of itself
		if slices.ContainsFunc(dies[i+1:], func(o watched) bool { return o.name == w.name }) {
			continue
		}
		d := w.d()
		fs := forms(d)
		var obs []Observer
		if s.Calling {
			obs = observersAsCalled(d, fs, running[w.name])
		} else {
			obs = observers(w.name, d, fs)
		}
		l := base.LineageOf(d)
		s.Dies = append(s.Dies, Shown{Name: w.name, Type: typeName(d), Forms: fs, Observers: obs,
			ID: l.ID, At: pathText(l.At), Source: l.Source, SourceAt: pathText(l.SourceAt)})
	}
	result.Steps = append(result.Steps, s)
}

// frame is a statement of gauge.go that's started and not finished.
type frame struct {
	line, endLine int
	source        string
	// depth is how many functions of gauge.go were running, its own
	// included, as it started
	depth int
	// calling marks a frame shown as calling: see [Enter]
	calling bool
	// running are the observers of each watched die running as it started,
	// by their index
	running map[string]map[int]bool
}

var (
	frames []frame
	depth  int
	// entered is the statement started last, where a panic started
	entered *frame
	// unwinding is whether a panic's step is recorded, as its functions
	// return: a statement started after it was recovered
	unwinding bool
)

// Enter starts a statement of gauge.go at lines line to endLine, whose
// source is source: mentor calls it before each statement, and Step after.
//
// A statement whose call runs statements of gauge.go, as one whose write
// calls an observer, or that calls a function of the gauge, is shown as
// calling, as their first starts: a step of its own, before theirs, so
// that the timeline reads as the gauge ran. Its step, after, is as it
// returned. A statement within another of the same function, as an if's,
// isn't the other's call: an if isn't shown as calling its body.
func Enter(line, endLine int, source string) {
	if !recording {
		return
	}
	// the statement that called this function, the innermost of each
	// function running, outermost first, each once
	for i := range frames {
		if frames[i].depth >= depth || frames[i].calling {
			continue
		}
		if i+1 < len(frames) && frames[i+1].depth == frames[i].depth {
			continue
		}
		frames[i].calling = true
		f := frames[i]
		snapshot(Snapshot{Line: f.line, EndLine: f.endLine, Source: f.source, Calling: true}, f.running)
	}
	f := frame{line: line, endLine: endLine, source: source, depth: depth, running: map[string]map[int]bool{}}
	for _, w := range dies {
		for i, o := range die.Observers(w.d()) {
			if o.Running {
				if f.running[w.name] == nil {
					f.running[w.name] = map[int]bool{}
				}
				f.running[w.name][i] = true
			}
		}
	}
	frames = append(frames, f)
	entered = &f
	unwinding = false
}

// Frames is the statements started as a function of gauge.go was called:
// see [Call].
type Frames struct {
	n, depth int
	// call is the number of the trace's call it started, from 1, or 0
	call int
}

// Call starts a function of gauge.go, for Return to end: mentor starts each
// function, its closures' included, with
//
//	defer gauge.Return(gauge.Call())
func Call() Frames {
	m := Frames{n: len(frames), depth: depth}
	depth++
	return m
}

// Func starts a function of a lesson's exercise.go, named name, as [Call]
// does, passed vals, its parameters named names: one its test called, not
// another of exercise.go, starts a call of the trace, each step's
// [Snapshot.Call], which records what it was passed. mentor starts each
// function with
//
//	__f := gauge.Func("Update", []string{"server", "replicas"}, server, replicas)
//	defer func() { gauge.Returned(__f, recover(), []string{"", ""}, __r0, __r1) }()
func Func(name string, names []string, vals ...any) Frames {
	call := 0
	if depth == 0 && recording && len(result.Calls) < maxCalls {
		result.Calls = append(result.Calls, CallInfo{Func: name, Args: args(names, vals), Results: []Arg{}})
		call = len(result.Calls)
	}
	m := Call()
	m.call = call
	return m
}

// Began records, of a call of the trace started by [Func], a step of the
// function as it was called, at its signature, lines line to endLine, whose
// source is source: its parameters as they were passed, before its first
// statement changes any. mentor calls it after showing them. A call of
// another function of exercise.go needs none: the statement that called it
// is shown calling, as it was passed them.
func Began(m Frames, line, endLine int, source string) {
	if m.call == 0 || !recording {
		return
	}
	snapshot(Snapshot{Line: line, EndLine: endLine, Source: source}, nil)
}

// Returned ends a function started by [Func], as [Return] does, with what it
// returned, its results named names, as they are after its deferred calls
// ran, or the panic, p, that ended it, recovered: a call of the trace
// records them. A panic panics again, as it was, once recorded.
func Returned(m Frames, p any, names []string, vals ...any) {
	// the statement that panicked is a step, of the panic, recorded where
	// it started, the function it unwinds first
	if p != nil && recording && !unwinding && entered != nil {
		unwinding = true
		f := *entered
		snapshot(Snapshot{Line: f.line, EndLine: f.endLine, Source: f.source, Panic: fmt.Sprint(p)}, nil)
	}
	Return(m)
	if m.call > 0 {
		c := &result.Calls[m.call-1]
		if p != nil {
			c.Panic = fmt.Sprint(p)
		} else {
			c.Returned = true
			c.Results = args(names, vals)
		}
	}
	if p != nil {
		panic(p)
	}
}

// Return ends a function of gauge.go, as it returns or panics: the
// statements started within it end with it, as one that returned didn't,
// and its locals are no longer shown: see [Local].
func Return(m Frames) {
	frames = frames[:min(m.n, len(frames))]
	depth = m.depth
	dies = slices.DeleteFunc(dies, func(w watched) bool { return w.depth > depth })
}

// written is how much the gauge has written to its stdout, a file mentor
// gives it as its stderr as well, or -1 if it isn't a file. A write to a
// file is in it as the write returns, as a pipe's isn't to its reader.
func written() int64 {
	fi, err := os.Stdout.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return -1
	}
	return fi.Size()
}

// V records the value of an expression of gauge.go, by the id mentor gave
// it, for the step that evaluates it, and returns it: mentor wraps each call
// of gauge.go that returns a value in V, and records a variable's value
// after each statement that assigns it, so that the web view can show what
// each was, as a debugger does. A value is recorded as it is when
// evaluated, so a die's as its YAML then.
func V[T any](id int, v T) T {
	if recording && len(result.Steps) < maxSteps {
		record(id, v)
	}
	return v
}

func record(id int, v any) {
	text, typ := describe(v)
	for i := range values {
		if values[i].ID == id {
			values[i].Text, values[i].Type = text, typ
			values[i].Count++
			return
		}
	}
	if len(values) < maxValues {
		values = append(values, Value{ID: id, Text: text, Type: typ, Count: 1})
	}
}

// describe returns a value's text, as the web view shows it, and its
// dynamic type: a die as its YAML, an error as its message, a string
// quoted, a die's field as its value, and a struct, map or slice as
// its YAML.
func describe(v any) (text, typ string) {
	if v != nil {
		typ = fmt.Sprintf("%T", v)
	}
	defer func() {
		if r := recover(); r != nil {
			text = fmt.Sprintf("(it can't be shown: %v)", r)
		}
		if len(text) > maxText {
			text = text[:maxText] + "…"
		}
	}()
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Invalid:
		return "nil", typ
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		if rv.IsNil() {
			return "nil", typ
		}
	}
	switch x := v.(type) {
	case die.Die:
		if b, err := die.ReleaseYAML(x); err == nil {
			return strings.TrimSuffix(string(b), "\n"), typ
		}
	case error:
		return x.Error(), typ
	case string:
		return strconv.Quote(x), typ
	case []byte:
		// such as JSON, as it reads
		if utf8.Valid(x) {
			return string(x), typ
		}
		return strconv.Quote(string(x)), typ
	}
	// a die's field, by its value: Lookup's, to say it's absent, or Get's
	if rv.MethodByName("DiePath").IsValid() {
		if m := rv.MethodByName("Lookup"); m.IsValid() && m.Type().NumIn() == 0 && m.Type().NumOut() == 2 {
			out := m.Call(nil)
			if !out[1].Bool() {
				return "(absent)", typ
			}
			t, _ := describe(out[0].Interface())
			return t, typ
		}
		if m := rv.MethodByName("Get"); m.IsValid() && m.Type().NumIn() == 0 && m.Type().NumOut() == 1 {
			t, _ := describe(m.Call(nil)[0].Interface())
			return t, typ
		}
	}
	switch rv.Kind() {
	case reflect.Pointer:
		if k := rv.Elem().Kind(); k != reflect.Struct && k != reflect.Map && k != reflect.Slice && k != reflect.Array {
			t, _ := describe(rv.Elem().Interface())
			return "&" + t, typ
		}
		return yamlText(v), typ
	case reflect.Struct, reflect.Map, reflect.Slice, reflect.Array:
		return yamlText(v), typ
	case reflect.Func:
		return "func", typ
	}
	return fmt.Sprint(v), typ
}

// yamlText is a value's YAML, by its JSON tags, as the dies' YAML is, or
// else as fmt prints it, as for a struct without exported fields.
func yamlText(v any) string {
	b, err := yaml.Marshal(v)
	if text := strings.TrimSuffix(string(b), "\n"); err == nil && text != "{}" {
		return text
	}
	return fmt.Sprintf("%+v", v)
}

// scopes are the scopes each patch is released with, by the suffix of its
// form's name.
var scopes = []struct {
	suffix string
	scope  []die.Scope
}{
	{"", nil},
	{"@main", []die.Scope{die.MainResource()}},
	{"@status", []die.Scope{die.Subresource("status")}},
}

// forms releases a die in each form the gauge shows.
func forms(d die.Die) map[string]Form {
	fs := map[string]Form{}
	fs["value"] = release(func() ([]byte, error) { return die.ReleaseYAML(d) })
	fs["base"] = release(func() ([]byte, error) { return die.ReleaseYAML(die.Base(d)) })
	fs["intent"] = release(func() ([]byte, error) { return []byte(die.Intent(d)), nil })
	for _, sc := range scopes {
		fs["merge"+sc.suffix] = release(func() ([]byte, error) { return indent(die.ReleaseMergePatch(d, sc.scope...)) })
		fs["strategic"+sc.suffix] = release(func() ([]byte, error) { return indent(die.ReleaseStrategicMergePatch(d, sc.scope...)) })
		fs["apply"+sc.suffix] = release(func() ([]byte, error) { return indent(die.ReleaseApplyPatch(d, sc.scope...)) })
	}
	return fs
}

// release runs a release, recovering a panic, as a release of a die that
// isn't a root panics, as its error.
func release(fn func() ([]byte, error)) (f Form) {
	defer func() {
		if r := recover(); r != nil {
			f = Form{Error: fmt.Sprint(r)}
		}
	}()
	b, err := fn()
	if err != nil {
		return Form{Error: err.Error()}
	}
	return Form{Text: string(b)}
}

func indent(b []byte, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return b, nil
	}
	return json.MarshalIndent(v, "", "  ")
}

func typeName(d die.Die) string {
	return strings.TrimPrefix(reflect.TypeOf(d).String(), "*")
}

// pathText is a location within a die, such as .spec, or "" of the die
// itself.
func pathText(p base.Path) string {
	if len(p) == 0 {
		return ""
	}
	return p.String()
}

// finish writes what the run recorded, and a panic that stopped it, for
// mentor.
func finish() {
	r := recover()
	if r != nil {
		result.Panic = fmt.Sprint(r)
		result.Stack = string(debug.Stack())
	}
	if out := os.Getenv(OutEnv); out != "" {
		b, err := json.Marshal(result)
		if err == nil {
			err = os.WriteFile(out, b, 0o600)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "gauge:", err)
		}
	}
	if r != nil {
		fmt.Fprintln(os.Stderr, "panic:", r)
		os.Exit(2)
	}
}
