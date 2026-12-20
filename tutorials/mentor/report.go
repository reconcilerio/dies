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
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// report is a test run of a lesson, or of one of its tasks, as the web
// view shows it.
type report struct {
	// Kind is what happened: "tested", when its tests ran; "build", when the
	// learner's code doesn't compile; "unmarked", when a lesson that
	// generates dies has no markers yet; "diegen", when diegen failed; or
	// "outside", when the tests failed outside of the tasks.
	Kind string `json:"kind"`
	// Task is the task run, or 0 for the whole lesson.
	Task int `json:"task,omitempty"`
	// Tasks is each task's result.
	Tasks []taskReport `json:"tasks,omitempty"`
	// BuildErrors is the compiler's errors, of a build that failed.
	BuildErrors []buildError `json:"buildErrors,omitempty"`
	// Hints explain what went wrong, of a build or diegen.
	Hints []string `json:"hints,omitempty"`
	// Output is diegen's output, or the tests' outside the tasks.
	Output []string `json:"output,omitempty"`
	// Done is whether the whole lesson passed, and Next the lesson after
	// it, if any.
	Done bool   `json:"done,omitempty"`
	Next string `json:"next,omitempty"`
	// Trace is what the tests' calls of the learner's functions did, step
	// by step, of a run traced: see traceTest.
	Trace *gaugeRun `json:"trace,omitempty"`
	// Traces are each task's trace, by its number, of every task's run
	// traced: see traceTasks.
	Traces map[int]*gaugeRun `json:"traces,omitempty"`
}

// taskReport is one task's result.
type taskReport struct {
	Task     int       `json:"task"`
	Title    string    `json:"title"`
	Result   string    `json:"result"`
	Failures []failure `json:"failures,omitempty"`
}

// failure is one of the check package's reports: what should be true,
// details such as what it got and wanted, and hints of how to get there.
type failure struct {
	Message string   `json:"message"`
	Details []string `json:"details,omitempty"`
	Hints   []string `json:"hints,omitempty"`
	Panic   bool     `json:"panic,omitempty"`
}

// buildError is a compiler error, at a file relative to the tutorials
// module.
type buildError struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Message string `json:"message"`
}

var (
	taskNumber    = regexp.MustCompile(`^task (\d+):`)
	compilerError = regexp.MustCompile(`^(.+?\.go):(\d+)(?::(\d+))?: (.*)$`)
)

// testLesson runs a lesson's tests, or a task's, and reports them as the
// web view shows them. It doesn't mark a lesson done: its caller does.
//
// Traced, the tests run with the learner's exercise.go instrumented, and the
// report has the task's trace, or of every task's run, each task's: see
// traceTest and traceTasks.
//
// Of every task's run traced, a task, first, if it isn't 0, runs first, of
// the same build, and early gets its report, with its trace, before the
// other tasks run.
func (c *course) testLesson(l lesson, taskN int, traced bool, first int, early func(*report)) (*report, error) {
	r := &report{Task: taskN}
	if l.Generate {
		marked, err := hasMarkers(l)
		if err != nil {
			return nil, err
		}
		if !marked {
			r.Kind = "unmarked"
			r.Hints = []string{"None of your types are marked for dies yet: mark one +die, as the lesson shows."}
			return r, nil
		}
		if out, err := diegen(l); err != nil {
			r.Kind = "diegen"
			r.Output = strings.Split(strings.TrimSpace(string(out)), "\n")
			return r, nil
		}
	}
	args := []string{"./" + l.Lesson()}
	if taskN > 0 {
		args = append([]string{fmt.Sprintf("-run=/^task_%d:", taskN)}, args...)
	}
	var run *testRun
	var err error
	switch {
	case traced && taskN == 0:
		var onFirst func(*testRun, *gaugeRun)
		if early != nil {
			onFirst = func(run *testRun, trace *gaugeRun) {
				er, err := c.report(l, &report{Task: first, Trace: trace}, run, first)
				if err == nil {
					early(er)
				}
			}
		}
		run, r.Traces, err = traceTasks(context.Background(), l.Lesson(), l.Package(), "", args[0], first, onFirst)
	case traced:
		run, r.Trace, err = traceTest(context.Background(), l.Lesson(), "", args...)
	default:
		run, err = goTest(nil, args...)
	}
	if err != nil {
		return nil, err
	}
	return c.report(l, r, run, taskN)
}

// report fills in r, of a lesson's tests, or a task's, taskN, from what go
// test reported of their run.
func (c *course) report(l lesson, r *report, run *testRun, taskN int) (*report, error) {
	p := run.Packages[l.Package()]
	if p == nil {
		return nil, fmt.Errorf("go test reported nothing of %s", l.Package())
	}
	if p.BuildFailed {
		r.Kind = "build"
		r.BuildErrors = parseBuildErrors(p.BuildOutput)
		r.Hints = explainBuild(p.BuildOutput)
		return r, nil
	}
	r.Kind = "tested"
	done, total := 0, 0
	for _, t := range p.Tests {
		if !t.Task() {
			continue
		}
		m := taskNumber.FindStringSubmatch(t.Title())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		tr := taskReport{Task: n, Title: strings.TrimSpace(strings.TrimPrefix(t.Title(), m[0])), Result: t.Result}
		if t.Result != "pass" {
			tr.Failures = parseFailures(feedback(t.Output))
		}
		total++
		if t.Result == "pass" {
			done++
		}
		r.Tasks = append(r.Tasks, tr)
	}
	if p.Result == "fail" && done == total {
		r.Kind = "outside"
		r.Output = feedback(p.Output)
		return r, nil
	}
	if taskN == 0 && p.Result == "pass" {
		r.Done = true
		if n, ok := c.next(l); ok {
			r.Next = n.Dir
		}
	}
	return r, nil
}

// parseFailures structures the lines a test logged, as feedback returns
// them: each of the check package's reports starts "✗ ", and its details
// and hints follow it, indented.
func parseFailures(lines []string) []failure {
	var fs []failure
	var cur *failure
	for _, line := range lines {
		if what, ok := strings.CutPrefix(line, "✗ "); ok {
			fs = append(fs, failure{Message: what, Panic: what == "Your code panicked."})
			cur = &fs[len(fs)-1]
			continue
		}
		if cur == nil {
			// output that isn't the check package's, such as a panic
			// outside of it
			fs = append(fs, failure{Panic: strings.HasPrefix(line, "panic: ")})
			cur = &fs[len(fs)-1]
		}
		detail, indented := strings.CutPrefix(line, "    ")
		if hint, ok := strings.CutPrefix(detail, "Hint: "); ok && indented {
			cur.Hints = append(cur.Hints, hint)
			continue
		}
		if cur.Message == "" && !indented && len(cur.Details) == 0 {
			cur.Message = line
			continue
		}
		cur.Details = append(cur.Details, detail)
	}
	return fs
}

// parseBuildErrors parses the compiler's errors, with its paths relative
// to the tutorials module.
func parseBuildErrors(output []string) []buildError {
	var errs []buildError
	for _, line := range output {
		if strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(relative(line), "./")
		m := compilerError.FindStringSubmatch(line)
		if m == nil {
			if len(errs) > 0 && strings.HasPrefix(line, "\t") {
				errs[len(errs)-1].Message += "\n" + strings.TrimSpace(line)
				continue
			}
			errs = append(errs, buildError{Message: line})
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		errs = append(errs, buildError{File: m[1], Line: ln, Col: col, Message: m[4]})
	}
	return errs
}
