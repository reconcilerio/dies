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
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// event is an event of go test -json.
type event struct {
	Action      string
	Package     string
	ImportPath  string
	Test        string
	Output      string
	FailedBuild string
}

// testRun is what go test -json reported of the packages it ran.
type testRun struct {
	Packages map[string]*packageRun
}

// packageRun is what go test reported of one package.
type packageRun struct {
	// Result is the package's: pass, fail or skip.
	Result string
	// BuildFailed is whether it, or a package it needs, failed to build.
	BuildFailed bool
	// BuildOutput is the compiler's output, of a failed build.
	BuildOutput []string
	// Output is the package's own output, outside its tests.
	Output []string
	// Tests is its tests and subtests, in the order they ran.
	Tests []*testResult
	tests map[string]*testResult
}

// testResult is a test's, or a subtest's, result and output.
type testResult struct {
	Name   string
	Result string
	Output []string
}

// Task reports whether the test is one of a lesson's tasks: a subtest named
// "task N: …".
func (t *testResult) Task() bool {
	_, sub, ok := strings.Cut(t.Name, "/")
	return ok && strings.HasPrefix(sub, "task_")
}

// Title is the subtest's name as it was written, its spaces restored.
func (t *testResult) Title() string {
	_, sub, ok := strings.Cut(t.Name, "/")
	if !ok {
		sub = t.Name
	}
	return strings.ReplaceAll(sub, "_", " ")
}

func (r *testRun) pkg(path string) *packageRun {
	p, ok := r.Packages[path]
	if !ok {
		p = &packageRun{tests: map[string]*testResult{}}
		r.Packages[path] = p
	}
	return p
}

// goTest runs go test -json on packages, with extra environment, and
// collects what it reports.
func goTest(env []string, args ...string) (*testRun, error) {
	cmd := exec.Command("go", append([]string{"test", "-json"}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	return testEvents(cmd, "go test")
}

// testBinary runs a test binary go test -c built, of the package pkg, in
// its directory, dir, as go test would, with extra environment and args,
// and collects what it reports, through test2json.
func testBinary(dir, bin, pkg string, env []string, args ...string) (*testRun, error) {
	cmd := exec.Command("go", append([]string{"tool", "test2json", "-p", pkg, bin, "-test.v=test2json", "-test.count=1", "-test.timeout=10m"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	return testEvents(cmd, bin)
}

// testEvents runs a command that writes go test -json's events, and
// collects them.
func testEvents(cmd *exec.Cmd, name string) (*testRun, error) {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	run, perr := parseEvents(out)
	werr := cmd.Wait()
	if perr != nil {
		return nil, perr
	}
	if len(run.Packages) == 0 && werr != nil {
		return nil, fmt.Errorf("%s: %v\n%s", name, werr, stderr.String())
	}
	return run, nil
}

func parseEvents(r io.Reader) (*testRun, error) {
	run := &testRun{Packages: map[string]*packageRun{}}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 1<<20), 1<<24)
	for scanner.Scan() {
		var e event
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			continue
		}
		switch e.Action {
		case "build-output":
			p := run.pkg(e.ImportPath)
			p.BuildOutput = append(p.BuildOutput, strings.TrimRight(e.Output, "\n"))
			continue
		case "build-fail":
			run.pkg(e.ImportPath).BuildFailed = true
			continue
		}
		if e.Package == "" {
			continue
		}
		p := run.pkg(e.Package)
		if e.FailedBuild != "" {
			p.BuildFailed = true
		}
		if e.Test == "" {
			switch e.Action {
			case "output":
				p.Output = append(p.Output, strings.TrimRight(e.Output, "\n"))
			case "pass", "fail", "skip":
				p.Result = e.Action
			}
			continue
		}
		t, ok := p.tests[e.Test]
		if !ok {
			t = &testResult{Name: e.Test}
			p.tests[e.Test] = t
			p.Tests = append(p.Tests, t)
		}
		switch e.Action {
		case "output":
			t.Output = append(t.Output, strings.TrimRight(e.Output, "\n"))
		case "pass", "fail", "skip":
			t.Result = e.Action
		}
	}
	return run, scanner.Err()
}

var (
	// a line a test logged, which go test prefixes with its file and line
	logged = regexp.MustCompile(`^(\s*)\S+\.go:\d+: (.*)$`)
	// go test's own lines about a test's progress
	progress = regexp.MustCompile(`^\s*(=== (RUN|PAUSE|CONT|NAME)|--- (PASS|FAIL|SKIP)):? `)
)

// feedback returns the lines a test logged, without go test's prefixes:
// what the check package reported, as it wrote it.
func feedback(output []string) []string {
	var lines []string
	indent := -1
	for _, line := range output {
		if progress.MatchString(line) || strings.TrimSpace(line) == "" {
			continue
		}
		if m := logged.FindStringSubmatch(line); m != nil {
			indent = len(m[1])
			lines = append(lines, m[2])
			continue
		}
		// a continuation of a logged line, which go test indents four
		// spaces further
		if indent >= 0 {
			trim := indent + 4
			for trim > 0 && strings.HasPrefix(line, " ") {
				line = line[1:]
				trim--
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// buildHints explains the compiler's errors a learner is likely to meet.
var buildHints = []struct {
	pattern *regexp.Regexp
	hint    string
}{
	{regexp.MustCompile(`undefined: \w+(Die|DieMut|Blank)\b`), "a die the test needs doesn't exist yet. Mark your type with +die (or +die:object) and run mentor test again, which generates its dies."},
	{regexp.MustCompile(`declared and not used`), "Go refuses variables that aren't used: use it, or assign it to _."},
	{regexp.MustCompile(`"[^"]+" imported and not used`), "Go refuses imports that aren't used: remove it, or use it."},
	{regexp.MustCompile(`missing return`), "the function has to return on every path: finish it with a return."},
	{regexp.MustCompile(`has no field or method (Die\w+)`), "dies' own methods start with Die; some, such as Intent and Tare, are functions of the die package instead: die.Intent(d)."},
	{regexp.MustCompile(`cannot use .* as .*Die(Mut)? value`), "an immutable die (XDie) and a mutable die (XDieMut) are different types: DieMutable() and die.Immutable() copy one into the other."},
}

func explainBuild(output []string) []string {
	var hints []string
	seen := map[int]bool{}
	for _, line := range output {
		for i, h := range buildHints {
			if !seen[i] && h.pattern.MatchString(line) {
				seen[i] = true
				hints = append(hints, h.hint)
			}
		}
	}
	return hints
}

// relative makes the compiler's paths relative to the tutorials module, as
// the lesson's README names them.
func relative(line string) string {
	if wd, err := os.Getwd(); err == nil {
		line = strings.ReplaceAll(line, wd+string(filepath.Separator), "")
	}
	return line
}
