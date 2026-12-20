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
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The commands that keep the course working, which CI runs: a lesson's
// stub, generated from its solution, must fail its tests through their
// feedback, as a learner starting it sees, and its solution must pass them.

// verify checks every lesson: that its solution passes, and that its stub
// is generated from it, and fails each task through the check package's
// feedback, rather than with a panic or a mistake that doesn't compile.
// With skipStubs, it leaves the lessons' own files alone, as a learner's
// fork has their work in them: it checks the solutions, and the stubs
// they generate, but not the stubs' files, nor their tests.
func (c *course) verify(skipStubs bool) error {
	var problems []string
	problem := func(l lesson, format string, a ...any) {
		problems = append(problems, fmt.Sprintf("%s: %s", l.Dir, fmt.Sprintf(format, a...)))
	}

	stale, err := c.syncTests(true)
	if err != nil {
		return err
	}
	for _, s := range stale {
		problems = append(problems, s+" isn't the lesson's tests: run mentor sync")
	}
	stubs := map[string]map[string][]byte{}
	for _, l := range c.Lessons {
		if stubs[l.Dir], err = generateStubs(l); err != nil {
			problem(l, "can't generate its stub: %v", err)
		}
	}
	if !skipStubs {
		stale, err := c.syncStubs(true)
		if err != nil {
			return err
		}
		for _, s := range stale {
			problems = append(problems, s+" isn't the stub its solution generates: run mentor sync")
		}
	}

	env := []string{"MENTOR_VERIFY=1"}
	fmt.Println("Testing the solutions…")
	solved, err := goTest(env, "-count=1", "-tags="+solutionTag, solutions)
	if err != nil {
		return err
	}
	// a stub whose types are marked already is tested as a learner first
	// tests it, with its dies generated, which are removed again after
	generated := map[string]bool{}
	defer func() {
		for _, l := range c.Lessons {
			if generated[l.Dir] {
				removeGenerated(l)
			}
		}
	}()
	for _, l := range c.Lessons {
		if skipStubs || !l.Generate {
			continue
		}
		marked, err := hasMarkers(l)
		if err != nil {
			return err
		}
		if !marked {
			continue
		}
		if existing, _ := filepath.Glob(filepath.Join(l.Lesson(), "zz_generated*")); len(existing) > 0 {
			return fmt.Errorf("%s has generated files of its own: mentor reset %d, to verify it as a learner starts it", l.Dir, l.Number)
		}
		fmt.Printf("Generating the dies of %s's stub…\n", l.Dir)
		generated[l.Dir] = true
		if out, err := diegen(l); err != nil {
			problem(l, "diegen can't generate its stub's dies:\n%s", indent(strings.Split(strings.TrimSpace(string(out)), "\n"), "    "))
		}
	}
	stubRuns := &testRun{}
	if !skipStubs {
		fmt.Println("Testing the lessons' stubs…")
		if stubRuns, err = goTest(env, "-count=1", "./lessons/..."); err != nil {
			return err
		}
	}

	for _, l := range c.Lessons {
		if !skipStubs {
			if err := samePackage(l); err != nil {
				problem(l, "%v", err)
			}
		}
		if err := checkHints(l); err != nil {
			problem(l, "%v", err)
		}
		if stubs[l.Dir] != nil {
			if err := checkFragments(l, stubs[l.Dir]); err != nil {
				problem(l, "%v", err)
			}
		}
		if err := checkReadmeTasks(l); err != nil {
			problem(l, "%v", err)
		}
		dir := l.Lesson()
		if skipStubs {
			dir = l.Solution()
		}
		unformatted, err := unformatted(dir)
		if err != nil {
			return err
		}
		for _, f := range unformatted {
			problem(l, "%s isn't formatted: run gofmt -w %s", f, f)
		}

		sol := solved.Packages[l.SolutionPackage()]
		var tasks []string
		switch {
		case sol == nil:
			problem(l, "it has no solution in %s", l.Solution())
		case sol.BuildFailed:
			problem(l, "its solution doesn't build:\n%s", indent(sol.BuildOutput, "    "))
		case sol.Result != "pass":
			problem(l, "its solution fails:\n%s", indent(failures(sol), "    "))
		default:
			for _, t := range sol.Tests {
				if t.Result == "skip" {
					problem(l, "its solution skips %s", t.Name)
				}
				if t.Task() {
					tasks = append(tasks, t.Name)
				}
			}
			if len(tasks) == 0 {
				problem(l, "its tests have no tasks: subtests named \"task N: …\"")
			}
		}

		stub := stubRuns.Packages[l.Package()]
		switch {
		case skipStubs:
		case stub == nil:
			problem(l, "go test reported nothing of its stub")
		case l.ExpectBuildError != "" && !generated[l.Dir]:
			expected, err := regexp.Compile(l.ExpectBuildError)
			if err != nil {
				problem(l, "expectBuildError: %v", err)
				break
			}
			if !stub.BuildFailed {
				problem(l, "its stub builds, but lesson.json expects it not to until its dies are generated")
			}
			for _, line := range compileErrors(stub.BuildOutput) {
				if !expected.MatchString(line) {
					problem(l, "its stub has a build error lesson.json doesn't expect: %s", line)
				}
			}
		case stub.BuildFailed:
			problem(l, "its stub doesn't build:\n%s", indent(stub.BuildOutput, "    "))
		default:
			byName := map[string]*testResult{}
			for _, t := range stub.Tests {
				byName[t.Name] = t
			}
			for _, name := range tasks {
				t := byName[name]
				switch {
				case t == nil:
					problem(l, "its stub didn't run %s", name)
				case t.Result != "fail":
					problem(l, "its stub passes %s: a stub should leave every task to do", name)
				case containsLine(t.Output, "«panic»") || containsLine(t.Output, "panic: "):
					problem(l, "its stub panics in %s:\n%s", name, indent(t.Output, "    "))
				case !containsLine(t.Output, "«check»"):
					problem(l, "its stub fails %s without the check package's feedback:\n%s", name, indent(t.Output, "    "))
				}
			}
			if containsLine(stub.Output, "panic: ") {
				problem(l, "its stub panics:\n%s", indent(stub.Output, "    "))
			}
		}
	}

	if len(problems) > 0 {
		fmt.Printf("\n%s %d problems:\n\n", red("✗"), len(problems))
		for _, p := range problems {
			fmt.Printf("- %s\n", p)
		}
		return errQuiet
	}
	if skipStubs {
		fmt.Printf("%s Every lesson's solution passes, and generates its stub. The stubs' files weren't checked.\n", green("✓"))
		return nil
	}
	fmt.Printf("%s Every lesson's solution passes, and generates its stub, which fails through its tests' feedback.\n", green("✓"))
	return nil
}

func containsLine(lines []string, s string) bool {
	for _, l := range lines {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

var compileError = regexp.MustCompile(`\.go:\d+:\d+: `)

func compileErrors(output []string) []string {
	var errs []string
	for _, l := range output {
		if compileError.MatchString(l) {
			errs = append(errs, l)
		}
	}
	return errs
}

func failures(p *packageRun) []string {
	var lines []string
	for _, t := range p.Tests {
		if t.Result == "fail" {
			lines = append(lines, t.Output...)
		}
	}
	return append(lines, p.Output...)
}

// samePackage checks a solution has its lesson's package name, so that its
// files replace the learner's as they are.
func samePackage(l lesson) error {
	lp, err := packageName(l.Lesson())
	if err != nil {
		return err
	}
	sp, err := packageName(l.Solution())
	if err != nil {
		return err
	}
	if lp != sp {
		return fmt.Errorf("its solution is package %s, not the lesson's %s", sp, lp)
	}
	return nil
}

func packageName(dir string) (string, error) {
	names, err := sources(dir)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", fmt.Errorf("%s has no Go files", dir)
	}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, names[0]), nil, parser.PackageClauseOnly)
	if err != nil {
		return "", err
	}
	return f.Name.Name, nil
}

// sync copies each lesson's tests to its solution, and generates each
// lesson's stub from its solution, or with check reports those that differ.
// With skipStubs, it leaves the lessons' own files alone, as a learner's
// fork has their work in them.
func (c *course) sync(check, skipStubs bool) error {
	stale, err := c.syncTests(check)
	if err != nil {
		return err
	}
	for _, s := range stale {
		fmt.Printf("%s isn't the lesson's tests\n", s)
	}
	if !skipStubs {
		staleStubs, err := c.syncStubs(check)
		if err != nil {
			return err
		}
		for _, s := range staleStubs {
			fmt.Printf("%s isn't the stub its solution generates\n", s)
		}
		stale = append(stale, staleStubs...)
	}
	if check && len(stale) > 0 {
		return fmt.Errorf("run mentor sync")
	}
	return nil
}

// syncTests copies each lesson's tests, and their testdata, to its
// solution, testing the solution's package, built only with the solution
// tag, or with check only reports the copies that differ.
func (c *course) syncTests(check bool) ([]string, error) {
	var stale []string
	for _, l := range c.Lessons {
		err := filepath.WalkDir(l.Lesson(), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(l.Lesson(), path)
			if err != nil {
				return err
			}
			if within(rel, solutionDir) {
				return nil
			}
			testdata := strings.HasPrefix(filepath.ToSlash(rel), "testdata/")
			if !testdata && !strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(d.Name(), "zz_generated") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !testdata {
				b = solutionTest(l, rel, b)
			}
			to := filepath.Join(l.Solution(), rel)
			if have, err := os.ReadFile(to); err == nil && bytes.Equal(have, b) {
				return nil
			}
			if check {
				stale = append(stale, to)
				return nil
			}
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return err
			}
			return os.WriteFile(to, b, 0o644)
		})
		if err != nil {
			return nil, err
		}
	}
	return stale, nil
}

// solutionTest is a lesson's test as its solution's: of the solution's
// package, built only with the solution tag, and marked as generated from
// the lesson's. The build constraint comes first, as Go reads one only
// above the package's doc and license comments.
func solutionTest(l lesson, name string, b []byte) []byte {
	// the lesson's package, and any within it, in one pass, as the
	// solution's path starts with the lesson's
	imports := regexp.MustCompile(`"` + regexp.QuoteMeta(l.Package()) + `(/[^"]*)?"`)
	s := imports.ReplaceAllString(string(b), `"`+l.SolutionPackage()+`$1"`)
	header := fmt.Sprintf("//go:build %s\n\n// Code generated by mentor sync from %s. DO NOT EDIT.\n\n", solutionTag, filepath.ToSlash(filepath.Join(l.Lesson(), name)))
	out := []byte(header + s)
	// the solution's import sorts elsewhere than the lesson's
	if formatted, err := format.Source(out); err == nil {
		out = formatted
	}
	return out
}

// warm compiles everything the lessons need, so that a learner's first
// mentor test only compiles their own code.
func (c *course) warm() error {
	steps := [][]string{
		// not ./...: the stubs of the lessons that generate dies don't build
		// until a learner marks their types
		{"go", "build", "./mentor/...", "./internal/...", "./course/..."},
		{"go", "test", "-count=1", "-run=^$", "-tags=" + solutionTag, solutions},
	}
	for _, s := range steps {
		fmt.Println(dim(strings.Join(s, " ")))
		cmd := exec.Command(s[0], s[1:]...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	fmt.Printf("%s Ready: mentor shows the first lesson.\n", green("✓"))
	return nil
}

// removeGenerated removes the files diegen generated in a lesson's stub.
func removeGenerated(l lesson) {
	files, _ := filepath.Glob(filepath.Join(l.Lesson(), "zz_generated*"))
	for _, f := range files {
		_ = os.Remove(f)
	}
}

// unformatted returns the Go files of a lesson, its solution included,
// that gofmt would change, as lint checks only the solutions.
func unformatted(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if formatted, err := format.Source(b); err == nil && !bytes.Equal(formatted, b) {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

// within reports whether a path, relative to a lesson, is within one of its
// directories, or is it.
func within(rel, dir string) bool {
	rel = filepath.ToSlash(rel)
	return rel == dir || strings.HasPrefix(rel, dir+"/")
}

// checkFragments checks the web view has code to show of each of a
// lesson's tasks in its stub: its TODO, or the declarations lesson.json
// names.
func checkFragments(l lesson, stub map[string][]byte) error {
	frags, err := fragments(l, stub, nil)
	if err != nil {
		return err
	}
	ts, err := tasks(l)
	if err != nil {
		return err
	}
	var missing []string
	for _, t := range ts {
		if f := frags[t.Number]; f == nil || len(f.Spans) == 0 {
			missing = append(missing, fmt.Sprintf("TODO(%d)", t.Number))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("its files have no %s, for the web view to show: add one, or name its declarations in lesson.json's fragments", strings.Join(missing, ", "))
	}
	return nil
}

// readmeTask is a task in a lesson's README, after the idea it tries: a
// paragraph that starts **Task N.**
var readmeTask = regexp.MustCompile(`(?m)^\*\*Task (\d+)\.\*\*`)

// checkReadmeTasks checks a README that places its tasks among its ideas
// places each of them, once.
func checkReadmeTasks(l lesson) error {
	b, err := os.ReadFile(filepath.Join(l.Lesson(), "README.md"))
	if err != nil {
		return err
	}
	placed := map[string]int{}
	for _, m := range readmeTask.FindAllStringSubmatch(string(b), -1) {
		placed[m[1]]++
	}
	if len(placed) == 0 {
		// a README that lists its tasks under "Your task"
		return nil
	}
	ts, err := tasks(l)
	if err != nil {
		return err
	}
	var problems []string
	for _, t := range ts {
		switch n := placed[strconv.Itoa(t.Number)]; n {
		case 1:
		case 0:
			problems = append(problems, fmt.Sprintf("its README doesn't place task %d: add **Task %d.** after the idea it tries", t.Number, t.Number))
		default:
			problems = append(problems, fmt.Sprintf("its README places task %d %d times", t.Number, n))
		}
		delete(placed, strconv.Itoa(t.Number))
	}
	for n := range placed {
		problems = append(problems, fmt.Sprintf("its README has a task %s its tests don't", n))
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// checkHints checks each of a lesson's tasks has a hint, each hint is of
// one of its tasks, and each has a teaser.
func checkHints(l lesson) error {
	hints, err := lessonHints(l)
	if err != nil {
		return err
	}
	ts, err := tasks(l)
	if err != nil {
		return err
	}
	var problems []string
	known := map[int]bool{}
	for _, t := range ts {
		known[t.Number] = true
		if len(hints[t.Number]) == 0 {
			problems = append(problems, fmt.Sprintf("task %d has no hint in HINTS.md", t.Number))
		}
	}
	for _, n := range slices.Sorted(maps.Keys(hints)) {
		if !known[n] {
			problems = append(problems, fmt.Sprintf("HINTS.md has hints of task %d, which its tests don't have", n))
		}
		for i, h := range hints[n] {
			if h.Teaser == "" {
				problems = append(problems, fmt.Sprintf("hint %d of task %d has no teaser: \"## Task %d: teaser\"", i+1, n, n))
			}
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}
