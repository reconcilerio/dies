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

// Package check has the assertions of the lessons' tests. Each failure says
// what should be true, what was found instead, and how to get there, so a
// learner reads what to do rather than a bare got and want:
//
//	✗ The Deployment should have 3 replicas.
//	    got:  1
//	    want: 3
//	    Hint: set them on the mutable die, inside DieStamp.
//
// mentor verify, which checks that every lesson's stub fails through these
// assertions rather than with a panic or a typo, runs the tests with
// MENTOR_VERIFY=1, which marks each failure for it to find.
package check

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"reconciler.io/dies/v2/die"
	diecmp "reconciler.io/dies/v2/die/cmp"
)

// The markers mentor verify finds in a failure's output: a failure through
// an assertion, and a panic of the learner's code, which a stub must never
// have.
const (
	Marker      = "«check»"
	PanicMarker = "«panic»"
)

func marked(marker string) string {
	if os.Getenv("MENTOR_VERIFY") == "1" {
		return marker + " "
	}
	return ""
}

// report fails the test with a message: what should be true, the details
// beneath it, and the hints.
func report(t testing.TB, marker, what string, details []string, hints []string) {
	t.Helper()
	var b strings.Builder
	b.WriteString(marked(marker))
	b.WriteString("✗ ")
	b.WriteString(what)
	for _, d := range details {
		for _, line := range strings.Split(d, "\n") {
			b.WriteString("\n    ")
			b.WriteString(line)
		}
	}
	for _, h := range hints {
		b.WriteString("\n    Hint: ")
		b.WriteString(h)
	}
	t.Error(b.String())
}

// Todo fails the test, and stops it, when a task isn't done yet, as a stub's
// zero value shows: done is whether the learner's code returned anything at
// all, such as a die that isn't nil.
func Todo(t testing.TB, task int, done bool) {
	t.Helper()
	if !done {
		report(t, Marker, fmt.Sprintf("Task %d isn't done yet.", task),
			[]string{fmt.Sprintf("Find TODO(%d) in exercise.go, and the task in the lesson's README.", task)}, nil)
		t.FailNow()
	}
}

// True fails the test when ok isn't, saying what should be true.
func True(t testing.TB, what string, ok bool, hints ...string) bool {
	t.Helper()
	if !ok {
		report(t, Marker, what, nil, hints)
	}
	return ok
}

// Equal fails the test when got isn't want, saying what should be true.
func Equal[V comparable](t testing.TB, what string, got, want V, hints ...string) bool {
	t.Helper()
	if got != want {
		report(t, Marker, what, []string{
			fmt.Sprintf("got:  %s", show(got)),
			fmt.Sprintf("want: %s", show(want)),
		}, hints)
		return false
	}
	return true
}

// DeepEqual is [Equal] for values that aren't comparable, such as slices.
func DeepEqual(t testing.TB, what string, got, want any, hints ...string) bool {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		report(t, Marker, what, []string{
			fmt.Sprintf("got:  %s", show(got)),
			fmt.Sprintf("want: %s", show(want)),
		}, hints)
		return false
	}
	return true
}

// Die fails the test when two dies' content, their values and intent,
// differ, with a diff of their fields: - is what the learner's die is
// missing, + what it has extra.
func Die(t testing.TB, what string, got, want any, hints ...string) bool {
	t.Helper()
	if diff := diecmp.Diff(want, got); diff != "" {
		report(t, Marker, what, []string{"diff (-want +got):", diff}, hints)
		return false
	}
	return true
}

// NoError fails the test when err is an error, saying what failed.
func NoError(t testing.TB, what string, err error, hints ...string) bool {
	t.Helper()
	if err != nil {
		report(t, Marker, what, []string{fmt.Sprintf("error: %v", err)}, append(errorHints(err), hints...))
		return false
	}
	return true
}

// Call calls the learner's function, and reports a panic of it as a
// failure, with what the panic means, rather than ending the test run.
func Call[R any](t testing.TB, fn func() R) (r R) {
	t.Helper()
	defer recovered(t)
	return fn()
}

// Call2 is [Call] for a function of two results, such as a die and an
// error, as a function that feeds a die or calls a client returns.
func Call2[A, B any](t testing.TB, fn func() (A, B)) (a A, b B) {
	t.Helper()
	defer recovered(t)
	return fn()
}

// Call3 is [Call] for a function of three results.
func Call3[A, B, C any](t testing.TB, fn func() (A, B, C)) (a A, b B, c C) {
	t.Helper()
	defer recovered(t)
	return fn()
}

// Do is [Call] for a function that returns nothing but an error.
func Do(t testing.TB, fn func() error) (err error) {
	t.Helper()
	defer recovered(t)
	return fn()
}

// Run is [Call] for a function that returns nothing.
func Run(t testing.TB, fn func()) {
	t.Helper()
	defer recovered(t)
	fn()
}

func recovered(t testing.TB) {
	t.Helper()
	r := recover()
	if r == nil {
		return
	}
	var details []string
	var hints []string
	if err, ok := r.(error); ok {
		details = []string{fmt.Sprintf("panic: %v", err)}
		hints = errorHints(err)
	} else {
		details = []string{fmt.Sprintf("panic: %v", r)}
	}
	report(t, PanicMarker, "Your code panicked.", details, hints)
	t.FailNow()
}

// errorHints explains the errors of dies a learner is likely to meet.
func errorHints(err error) []string {
	switch {
	case errors.Is(err, die.ErrImmutableChild):
		return []string{"you wrote through a child of an immutable die. Write inside DieStamp, to the mutable die it passes your function."}
	case errors.Is(err, die.ErrImmutable):
		return []string{"you wrote to an immutable die. Write inside DieStamp, or to a DieMutable() copy."}
	case errors.Is(err, die.ErrReadOnlyJig):
		return []string{"you wrote through a jig of an immutable die. Hold a mutable die with HoldMut to write through it."}
	case strings.Contains(err.Error(), "the list has"):
		return []string{"you wrote past the end of a list. Check its Len() first, or Append to grow it."}
	case strings.Contains(err.Error(), "has more than one element"):
		return []string{"two items of the list have the same key. Write to the item that has it, through At(key), rather than adding another."}
	case strings.Contains(err.Error(), "is not bound in this jig"):
		return []string{"the jig has no binding of that location for the die's kind: bind it where the jig is clamped to the kind."}
	}
	return nil
}

func show(v any) string {
	switch v := v.(type) {
	case string:
		return fmt.Sprintf("%q", v)
	case nil:
		return "nil"
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return "nil"
	}
	return fmt.Sprintf("%v", v)
}
