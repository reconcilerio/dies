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
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (c *course) status() error {
	if err := c.list(); err != nil {
		return err
	}
	l, err := c.current(nil)
	if err != nil {
		return err
	}
	if c.State.done(l) {
		fmt.Printf("\n%s You've finished every lesson, and your apprenticeship.\n", green("✓"))
		return nil
	}
	fmt.Printf("\nNext: %s\n", bold(l.String()))
	fmt.Printf("  Read     %s\n", filepath.Join(l.Lesson(), "README.md"))
	fmt.Printf("  Edit     %s\n", filepath.Join(l.Lesson(), "exercise.go"))
	fmt.Printf("  Check    mentor test\n")
	return nil
}

func (c *course) list() error {
	next, _ := c.current(nil)
	for _, l := range c.Lessons {
		mark := dim("·")
		switch {
		case c.State.done(l):
			mark = green("✓")
		case l.Dir == next.Dir:
			mark = yellow("▶")
		}
		fmt.Printf("%s %2d. %-44s %s\n", mark, l.Number, l.Title, dim(fmt.Sprintf("%d min", l.Minutes)))
	}
	return nil
}

// test checks the learner's work on a lesson, and reports whether it
// passed.
func (c *course) test(args []string) (bool, error) {
	l, err := c.current(args)
	if err != nil {
		return false, err
	}
	fmt.Printf("%s\n\n", bold(l.String()))
	if l.Generate {
		if ok, err := generate(l); err != nil || !ok {
			return false, err
		}
	}
	run, err := goTest(nil, "./"+l.Lesson())
	if err != nil {
		return false, err
	}
	p := run.Packages[l.Package()]
	if p == nil {
		return false, fmt.Errorf("go test reported nothing of %s", l.Package())
	}
	if p.BuildFailed {
		fmt.Printf("%s Your code doesn't compile yet:\n\n", red("✗"))
		for _, line := range p.BuildOutput {
			if strings.HasPrefix(line, "#") {
				continue
			}
			fmt.Printf("    %s\n", relative(line))
		}
		for _, h := range explainBuild(p.BuildOutput) {
			fmt.Printf("\n    Hint: %s\n", h)
		}
		return false, nil
	}
	done, total := 0, 0
	for _, t := range p.Tests {
		if !t.Task() {
			continue
		}
		total++
		if t.Result == "pass" {
			done++
			fmt.Printf("%s %s\n", green("✓"), t.Title())
			continue
		}
		fmt.Printf("%s %s\n", red("✗"), t.Title())
		for _, line := range feedback(t.Output) {
			// the check package's own ✗, of what should be true
			if rest, ok := strings.CutPrefix(line, "✗ "); ok {
				line = rest
			}
			fmt.Printf("    %s\n", line)
		}
	}
	// a failure outside the tasks, such as a panic that ended the run
	if p.Result == "fail" && done == total {
		fmt.Printf("%s The tests failed outside of the tasks:\n", red("✗"))
		fmt.Print(indent(feedback(p.Output), "    "))
		return false, nil
	}
	fmt.Println()
	if p.Result != "pass" {
		fmt.Printf("%d of %d tasks done. Stuck? Ask for a hint: mentor hint %d\n", done, total, l.Number)
		return false, nil
	}
	if err := c.State.markDone(l); err != nil {
		return true, err
	}
	fmt.Printf("%s Lesson %d is done, and signed off.", green("✓"), l.Number)
	if n, ok := c.next(l); ok {
		fmt.Printf(" Next: %s, in %s\n", bold(n.String()), filepath.Join(n.Lesson(), "README.md"))
	} else {
		fmt.Printf(" That was your masterpiece: your apprenticeship is complete.\n")
	}
	return true, nil
}

// generate generates the dies of a lesson's types, as its tests need them,
// reporting whether there were any to generate.
func generate(l lesson) (bool, error) {
	marked, err := hasMarkers(l)
	if err != nil {
		return false, err
	}
	if !marked {
		fmt.Printf("%s None of your types are marked for dies yet: mark one +die, as the README shows.\n", red("✗"))
		return false, nil
	}
	// the learner's package, not its solution's
	fmt.Println(dim("Generating dies: go tool diegen ./" + filepath.ToSlash(l.Lesson())))
	if out, err := diegen(l); err != nil {
		fmt.Printf("%s diegen couldn't generate your dies:\n\n%s\n", red("✗"), indent(strings.Split(strings.TrimSpace(string(out)), "\n"), "    "))
		return false, nil
	}
	return true, nil
}

// hasMarkers reports whether any of a lesson's own Go files, not its tests
// or its solution's, have a die marker.
func hasMarkers(l lesson) (bool, error) {
	marked := false
	err := filepath.WalkDir(l.Lesson(), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && path == l.Solution() {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(b), "+die") {
			marked = true
		}
		return err
	})
	return marked, err
}

// diegen generates the dies of a lesson's package, returning diegen's
// output.
func diegen(l lesson) ([]byte, error) {
	return exec.Command("go", "tool", "diegen", "./"+filepath.ToSlash(l.Lesson())).CombinedOutput()
}

func (c *course) watch(args []string) error {
	l, err := c.current(args)
	if err != nil {
		return err
	}
	var last time.Time
	for {
		latest, err := modified(l)
		if err != nil {
			return err
		}
		if latest.After(last) {
			last = latest
			if color {
				fmt.Print("\033[H\033[2J")
			}
			passed, err := c.test([]string{l.Dir})
			if err != nil {
				return err
			}
			if passed {
				return nil
			}
			fmt.Println(dim("\nWatching for changes. Ctrl-C to stop."))
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// modified returns when a lesson's Go files last changed, but its
// solution's.
func modified(l lesson) (time.Time, error) {
	var latest time.Time
	err := filepath.WalkDir(l.Lesson(), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && path == l.Solution() {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasPrefix(d.Name(), "zz_generated") {
			return err
		}
		info, err := d.Info()
		if err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
		return err
	})
	return latest, err
}

// hint reveals the next hint of a task: the one an argument names, after
// the lesson, or else the first whose tests fail.
func (c *course) hint(args []string) error {
	l, err := c.current(args)
	if err != nil {
		return err
	}
	hints, err := lessonHints(l)
	if err != nil {
		return err
	}
	var n int
	if len(args) > 1 {
		if n, err = strconv.Atoi(args[1]); err != nil {
			return fmt.Errorf("%q isn't a task's number", args[1])
		}
	} else if n, err = c.stuckOn(l); err != nil {
		return err
	}
	all := hints[n]
	if len(all) == 0 {
		return fmt.Errorf("task %d of %s has no hints", n, l)
	}
	revealed := c.State.reveal(l, n, len(all))
	if err := c.State.save(); err != nil {
		return err
	}
	fmt.Printf("%s, task %d\n", bold(l.String()), n)
	for i, h := range all[:revealed] {
		fmt.Printf("\nHint %d of %d: %s\n%s\n", i+1, len(all), h.Teaser, indent(strings.Split(h.Text, "\n"), "  "))
	}
	if revealed < len(all) {
		fmt.Println(dim(fmt.Sprintf("mentor hint %d %d again for the next one.", l.Number, n)))
	} else {
		fmt.Println(dim("That's every hint of the task. mentor solution shows your mentor's version."))
	}
	return nil
}

// stuckOn returns the first task of a lesson whose tests fail, or, of code
// that doesn't build yet, the first task.
func (c *course) stuckOn(l lesson) (int, error) {
	fmt.Println(dim("Finding the task you're on…"))
	r, err := c.testLesson(l, 0, false, 0, nil)
	if err != nil {
		return 0, err
	}
	if r.Kind == "tested" {
		for _, t := range r.Tasks {
			if t.Result != "pass" {
				return t.Task, nil
			}
		}
		return 0, fmt.Errorf("every task of %s passes: mentor hint %d N shows task N's hints", l, l.Number)
	}
	ts, err := tasks(l)
	if err != nil || len(ts) == 0 {
		return 0, fmt.Errorf("%s has no tasks", l)
	}
	return ts[0].Number, nil
}

var hintHeading = regexp.MustCompile(`^Task (\d+)(?::\s*(.*))?$`)

// hint is a hint of a task: a few words that tease the idea it gives,
// without saying what to do, and the hint itself, in markdown.
type hint struct {
	Teaser string `json:"teaser"`
	Text   string `json:"text"`
}

// lessonHints returns a lesson's hints by task, each task's in order: each
// a section of its HINTS.md headed "## Task N: teaser". A task may have
// several, which reveal one at a time.
func lessonHints(l lesson) (map[int][]hint, error) {
	b, err := os.ReadFile(filepath.Join(l.Lesson(), "HINTS.md"))
	if err != nil {
		return nil, err
	}
	hints := map[int][]hint{}
	for _, h := range strings.Split("\n"+string(b), "\n## ")[1:] {
		heading, body, _ := strings.Cut(h, "\n")
		m := hintHeading.FindStringSubmatch(strings.TrimSpace(heading))
		if m == nil {
			return nil, fmt.Errorf("%s: a hint's heading is \"## Task N: teaser\", not \"## %s\"", filepath.Join(l.Lesson(), "HINTS.md"), heading)
		}
		n, _ := strconv.Atoi(m[1])
		hints[n] = append(hints[n], hint{Teaser: strings.TrimSpace(m[2]), Text: strings.TrimSpace(body)})
	}
	return hints, nil
}

// sources returns the Go files of a solution the learner writes, by name:
// not its tests, which the lesson has too, nor generated files.
func sources(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || strings.HasPrefix(n, "zz_generated") {
			continue
		}
		names = append(names, n)
	}
	return names, nil
}

func (c *course) solution(args []string) error {
	apply := false
	if len(args) > 0 && args[0] == "--apply" {
		apply, args = true, args[1:]
	}
	l, err := c.current(args)
	if err != nil {
		return err
	}
	// the solution as a learner sees it, without the markers of its stub
	files, err := readSolution(l)
	if err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(files))
	if apply {
		backup, err := backUp(l)
		if err != nil {
			return err
		}
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(l.Lesson(), n), files[n], 0o644); err != nil {
				return err
			}
		}
		fmt.Printf("The solution is in %s. Your code is in %s.\n", l.Lesson(), backup)
		return nil
	}
	// git diff compares files: the solution's, as a learner sees it, are
	// written to .progress, which git ignores
	shown := filepath.Join(stateDir, "solution", l.Dir)
	if err := os.RemoveAll(shown); err != nil {
		return err
	}
	if err := os.MkdirAll(shown, 0o755); err != nil {
		return err
	}
	fmt.Printf("%s\n%s\n\n", bold(l.String()), dim("How the solution differs from your code: - is yours, + the solution's."))
	for _, n := range names {
		yours := filepath.Join(l.Lesson(), n)
		if _, err := os.Stat(yours); err != nil {
			yours = os.DevNull
		}
		theirs := filepath.Join(shown, n)
		if err := os.WriteFile(theirs, files[n], 0o644); err != nil {
			return err
		}
		diff := []string{"diff", "--no-index"}
		if color {
			diff = append(diff, "--color=always")
		}
		cmd := exec.Command("git", append(diff, "--", yours, theirs)...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		// git diff exits 1 when the files differ
		var exit *exec.ExitError
		if err := cmd.Run(); err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return fmt.Errorf("git diff: %w; the solution is in %s", err, l.Solution())
		}
	}
	fmt.Printf("\n%s\n", dim("mentor solution --apply replaces your code with it."))
	return nil
}

// backUp copies a lesson's Go files into .progress/backup, before they're
// replaced, and returns where.
func backUp(l lesson) (string, error) {
	dir := filepath.Join(stateDir, "backup", l.Dir+"-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(l.Lesson())
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasPrefix(e.Name(), "zz_generated") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(l.Lesson(), e.Name()))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func (c *course) reset(args []string) error {
	l, err := c.current(args)
	if err != nil {
		return err
	}
	if c.State.Base == "" {
		return errors.New("reset restores lessons with git, and this isn't a git checkout")
	}
	// the lesson as the course started, or else as it's committed now, as a
	// lesson added since the course started is: never from a commit without
	// it, which git restore would delete it to match
	source := ""
	for _, s := range []string{c.State.Base, "HEAD"} {
		if exec.Command("git", "rev-parse", "--verify", "--quiet", s+":./"+filepath.ToSlash(l.Lesson())).Run() == nil {
			source = s
			break
		}
	}
	if source == "" {
		return fmt.Errorf("%s isn't committed, so there's nothing to reset it to", l.Lesson())
	}
	backup, err := backUp(l)
	if err != nil {
		return err
	}
	cmd := exec.Command("git", "restore", "--source="+source, "--worktree", "--", l.Lesson())
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git restore: %w", err)
	}
	generated, _ := filepath.Glob(filepath.Join(l.Lesson(), "zz_generated*"))
	for _, g := range generated {
		if err := os.Remove(g); err != nil {
			return err
		}
	}
	delete(c.State.Hints, l.Dir)
	c.State.Done = slices.DeleteFunc(c.State.Done, func(d string) bool { return d == l.Dir })
	if err := c.State.save(); err != nil {
		return err
	}
	fmt.Printf("%s is as it started. Your code is in %s.\n", l, backup)
	return nil
}
