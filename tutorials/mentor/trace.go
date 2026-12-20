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
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// A trace is a lesson's tests run as a gauge is: its exercise.go
// instrumented, as a gauge's gauge.go is, so that each statement of the
// learner's functions is a step, as the tests call them. The tests are the
// gauge: they call the learner's functions with values to work on, and the
// web view steps through what each call did to its dies, beside the tests'
// feedback, from the same run.
//
// Each of the learner's functions shows its dies, its parameters and its
// closures' included, named by the function, such as Update.m, until it
// returns, and each call the tests made of it is a call of the trace.

const (
	// traceFile is the file of a lesson traced
	traceFile = "exercise.go"
	// traceMain is the test file a trace adds, of a TestMain that records
	// the run
	traceMain = "zz_gauge_main_test.go"
)

// traceTest runs go test, of args, on the lesson's package in dir, with its
// exercise.go instrumented, and returns what it reported, and the trace it
// recorded. A package that doesn't type-check, or has no exercise.go, runs
// as it is, with no trace, so the compiler reports its errors as the
// learner wrote them. tags are the build tags of the package's tests, if
// any.
func traceTest(ctx context.Context, dir, tags string, args ...string) (*testRun, *gaugeRun, error) {
	b, err := prepareTrace(ctx, dir, tags)
	if err != nil {
		return nil, nil, err
	}
	if b == nil {
		run, err := goTest(nil, args...)
		return run, nil, err
	}
	defer b.close()
	outFile := filepath.Join(b.tmp, "out.json")
	// -count=1, as go test's cache doesn't know the run records to
	// GAUGE_OUT, which the gauge package reads before the tests start
	run, err := goTest([]string{"GAUGE_OUT=" + outFile}, append([]string{"-count=1", "-overlay=" + b.overlay}, args...)...)
	if err != nil {
		return nil, nil, err
	}
	return run, b.trace(outFile), nil
}

// traceTasks runs every test of the lesson's package, pkg, in dir, as go
// test of the package argument, arg, does, and traces each task's apart,
// by its number: what the tests' calls of the learner's functions did, of
// each task. The package builds once, instrumented, and runs once for the
// report and once for each task's trace. A package that doesn't
// type-check, or build instrumented, runs as it is, with no traces. tags
// are the build tags of the package's tests, if any.
//
// A task, first, if it isn't 0, runs and traces first, once the package
// builds, and early gets its run and trace, before the other tasks run: of
// a task just edited, its feedback needn't wait for every task's.
func traceTasks(ctx context.Context, dir, pkg, tags, arg string, first int, early func(*testRun, *gaugeRun)) (*testRun, map[int]*gaugeRun, error) {
	b, err := prepareTrace(ctx, dir, tags)
	if err != nil {
		return nil, nil, err
	}
	build := []string{arg}
	if tags != "" {
		build = []string{"-tags=" + tags, arg}
	}
	plain := func() (*testRun, map[int]*gaugeRun, error) {
		run, err := goTest(nil, build...)
		return run, nil, err
	}
	if b == nil {
		return plain()
	}
	defer b.close()
	bin := filepath.Join(b.tmp, "test.bin")
	if err := exec.CommandContext(ctx, "go", append([]string{"test", "-c", "-o", bin, "-overlay=" + b.overlay}, build...)...).Run(); err != nil {
		// go test reports the build as the learner wrote it
		return plain()
	}
	traces := map[int]*gaugeRun{}
	if first > 0 && early != nil {
		outFile := filepath.Join(b.tmp, fmt.Sprintf("out-%d.json", first))
		run, err := testBinary(b.abs, bin, pkg, []string{"GAUGE_OUT=" + outFile}, fmt.Sprintf("-test.run=/^task_%d:", first))
		if err != nil {
			return nil, nil, err
		}
		traces[first] = b.trace(outFile)
		early(run, traces[first])
	}
	run, err := testBinary(b.abs, bin, pkg, nil)
	if err != nil {
		return nil, nil, err
	}
	if p := run.Packages[pkg]; p != nil {
		for _, t := range p.Tests {
			m := taskNumber.FindStringSubmatch(t.Title())
			if !t.Task() || m == nil {
				continue
			}
			n, _ := strconv.Atoi(m[1])
			if traces[n] != nil {
				continue
			}
			outFile := filepath.Join(b.tmp, fmt.Sprintf("out-%d.json", n))
			if _, err := testBinary(b.abs, bin, pkg, []string{"GAUGE_OUT=" + outFile}, fmt.Sprintf("-test.run=/^task_%d:", n)); err != nil {
				return nil, nil, err
			}
			traces[n] = b.trace(outFile)
		}
	}
	return run, traces, nil
}

// traceBuild is a lesson's package, instrumented to be traced, through an
// overlay of go's.
type traceBuild struct {
	abs     string // the package's directory
	tmp     string // a directory of the instrumented files, and the runs'
	overlay string // the overlay's file
	exprs   []gaugeExpr
}

// prepareTrace instruments the exercise.go of the lesson's package in dir,
// built with tags, if any, and writes the overlay that builds it so. It's
// nil of a package that doesn't type-check, or has no exercise.go, which
// runs as it is.
func prepareTrace(ctx context.Context, dir, tags string) (*traceBuild, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	src, err := os.ReadFile(filepath.Join(abs, traceFile))
	if err != nil {
		return nil, nil
	}
	testPkg, err := testPackage(abs)
	if err != nil {
		return nil, nil
	}
	var flags []string
	if tags != "" {
		flags = []string{"-tags=" + tags}
	}
	fset, f, info := gaugeTypes(ctx, abs, traceFile, src, flags...)
	if info == nil {
		return nil, nil
	}
	inst, exprs := instrumentFile(fset, f, src, info, true)

	tmp, err := os.MkdirTemp("", "trace-")
	if err != nil {
		return nil, err
	}
	b := &traceBuild{abs: abs, tmp: tmp, exprs: exprs}
	instFile := filepath.Join(tmp, traceFile)
	if err := os.WriteFile(instFile, inst, 0o600); err != nil {
		b.close()
		return nil, err
	}
	mainFile := filepath.Join(tmp, traceMain)
	if err := os.WriteFile(mainFile, []byte(traceMainSource(testPkg, tags)), 0o600); err != nil {
		b.close()
		return nil, err
	}
	overlay, _ := json.Marshal(map[string]any{"Replace": map[string]string{
		filepath.Join(abs, traceFile): instFile,
		filepath.Join(abs, traceMain): mainFile,
	}})
	b.overlay = filepath.Join(tmp, "overlay.json")
	if err := os.WriteFile(b.overlay, overlay, 0o600); err != nil {
		b.close()
		return nil, err
	}
	return b, nil
}

func (b *traceBuild) close() { os.RemoveAll(b.tmp) }

// trace is what a run recorded to outFile, its GAUGE_OUT.
func (b *traceBuild) trace(outFile string) *gaugeRun {
	trace := &gaugeRun{Exprs: b.exprs}
	if r, err := os.ReadFile(outFile); err == nil {
		trace.Result = r
	} else {
		// a test that exited the run, as log.Fatal does, or a build that
		// failed, leaves nothing recorded
		trace.Error = "the tests recorded nothing"
	}
	return trace
}

// testPackage returns the package name of a lesson's tests, of its
// exercise_test.go: the trace's TestMain is of it.
func testPackage(dir string) (string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, "exercise_test.go"), nil, parser.PackageClauseOnly)
	if err != nil {
		return "", err
	}
	return f.Name.Name, nil
}

// traceMainSource is the TestMain a trace adds to a lesson's tests, of
// package pkg, built with tags, if any, as they are.
func traceMainSource(pkg, tags string) string {
	build := ""
	if tags != "" {
		build = "//go:build " + tags + "\n\n"
	}
	return fmt.Sprintf(`%spackage %s

import (
	"os"
	"testing"

	%s %q
)

func TestMain(m *testing.M) { os.Exit(%s.Test(m)) }
`, build, pkg, gaugeAlias, gaugePkg, gaugeAlias)
}
