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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// module is the tutorials' module path, of which lessons and solutions are
// packages.
const module = "reconciler.io/dies/tutorials"

// solutionDir is the directory of a lesson its solution is in, and
// solutionTag the build tag its tests need.
const (
	solutionDir = "solution"
	solutionTag = "solution"
)

// solutions is the pattern of every lesson's solution, and the packages
// within it.
const solutions = "./lessons/.../" + solutionDir + "/..."

// lesson is a lesson of the course: a directory of lessons/, with its
// solution in its solution/ directory, whose copy of the lesson's tests
// builds only with the solution build tag, so that a learner's go test
// ./... doesn't run them.
type lesson struct {
	// Dir is the lesson's directory name, such as 01-blanks.
	Dir string
	// Number is the number its name starts with.
	Number int

	// Title is the lesson's title.
	Title string `json:"title"`
	// Minutes is about how long it takes.
	Minutes int `json:"minutes"`
	// Generate is whether its tests need dies generated from the learner's
	// types first, as tutor test generates them.
	Generate bool `json:"generate"`
	// ExpectBuildError is, for a lesson whose stub can't build until its dies
	// are generated, a pattern every build error of the stub must match, for
	// tutor verify.
	ExpectBuildError string `json:"expectBuildError"`
	// Fragments names, by a task's number, the declarations the web view
	// shows in the task's editor, for a task whose TODO isn't in each
	// declaration it changes. Without it, a task's editor shows the
	// declarations with its TODO.
	Fragments map[string][]string `json:"fragments,omitempty"`
}

// Lesson is the lesson's directory, relative to the module.
func (l lesson) Lesson() string { return filepath.Join("lessons", l.Dir) }

// Solution is the solution's directory, relative to the module.
func (l lesson) Solution() string { return filepath.Join("lessons", l.Dir, solutionDir) }

// Package is the import path of the lesson's package.
func (l lesson) Package() string { return module + "/lessons/" + l.Dir }

// SolutionPackage is the import path of the solution's package.
func (l lesson) SolutionPackage() string { return l.Package() + "/" + solutionDir }

func (l lesson) String() string { return fmt.Sprintf("%d. %s", l.Number, l.Title) }

var lessonDir = regexp.MustCompile(`^(\d+)-[a-z0-9-]+$`)

// course is the course's lessons, in order, and the learner's progress.
type course struct {
	// Root is the tutorials module's directory, which commands run in.
	Root    string
	Lessons []lesson
	State   *state
}

// openCourse finds the tutorials module from the working directory, which
// may be within it or the repository above it, and loads its lessons and
// progress.
func openCourse() (*course, error) {
	root, err := findRoot()
	if err != nil {
		return nil, err
	}
	if err := os.Chdir(root); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir("lessons")
	if err != nil {
		return nil, err
	}
	c := &course{Root: root}
	for _, e := range entries {
		m := lessonDir.FindStringSubmatch(e.Name())
		if !e.IsDir() || m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		l := lesson{Dir: e.Name(), Number: n}
		b, err := os.ReadFile(filepath.Join("lessons", e.Name(), "lesson.json"))
		if err != nil {
			return nil, fmt.Errorf("lesson %s: %w", e.Name(), err)
		}
		if err := json.Unmarshal(b, &l); err != nil {
			return nil, fmt.Errorf("lesson %s: lesson.json: %w", e.Name(), err)
		}
		c.Lessons = append(c.Lessons, l)
	}
	slices.SortFunc(c.Lessons, func(a, b lesson) int { return a.Number - b.Number })
	c.State, err = loadState()
	return c, err
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		for _, candidate := range []string{dir, filepath.Join(dir, "tutorials")} {
			if b, err := os.ReadFile(filepath.Join(candidate, "go.mod")); err == nil && strings.HasPrefix(string(b), "module "+module+"\n") {
				return candidate, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("tutor runs within the dies repository's tutorials directory: cd tutorials, then go run ./tutor")
		}
		dir = parent
	}
}

// find returns the lesson an argument names: its number, such as 1 or 01,
// or its directory, or a part of it, such as blanks.
func (c *course) find(arg string) (lesson, error) {
	if n, err := strconv.Atoi(arg); err == nil {
		for _, l := range c.Lessons {
			if l.Number == n {
				return l, nil
			}
		}
		return lesson{}, fmt.Errorf("there's no lesson %d: tutor list lists them", n)
	}
	arg = strings.TrimPrefix(filepath.Base(filepath.Clean(arg)), "lessons/")
	var found []lesson
	for _, l := range c.Lessons {
		if l.Dir == arg {
			return l, nil
		}
		if strings.Contains(l.Dir, arg) {
			found = append(found, l)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return lesson{}, fmt.Errorf("there's no lesson %q: tutor list lists them", arg)
	}
	return lesson{}, fmt.Errorf("%q names more than one lesson: give its number", arg)
}

// current returns the lesson an optional argument names, or else the first
// one not done.
func (c *course) current(args []string) (lesson, error) {
	if len(args) > 0 {
		return c.find(args[0])
	}
	for _, l := range c.Lessons {
		if !c.State.done(l) {
			return l, nil
		}
	}
	if len(c.Lessons) == 0 {
		return lesson{}, errors.New("the course has no lessons")
	}
	return c.Lessons[len(c.Lessons)-1], nil
}

// next returns the lesson after one, if there is one.
func (c *course) next(l lesson) (lesson, bool) {
	for i, o := range c.Lessons {
		if o.Dir == l.Dir && i+1 < len(c.Lessons) {
			return c.Lessons[i+1], true
		}
	}
	return lesson{}, false
}

// state is the learner's progress, kept in .progress, which git ignores.
type state struct {
	// Base is the commit the course was started at, which tutor reset
	// restores lessons from, whatever the learner has committed since.
	Base string `json:"base,omitempty"`
	// Done is the lessons whose tests have passed.
	Done []string `json:"done,omitempty"`
	// Hints is how many hints each lesson's tasks have revealed, by lesson,
	// then task.
	Hints map[string]map[int]int `json:"taskHints,omitempty"`
}

const stateDir = ".progress"

var stateFile = filepath.Join(stateDir, "state.json")

func loadState() (*state, error) {
	s := &state{Hints: map[string]map[int]int{}}
	b, err := os.ReadFile(stateFile)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, s); err != nil {
			return nil, fmt.Errorf("%s: %w", stateFile, err)
		}
		if s.Hints == nil {
			s.Hints = map[string]map[int]int{}
		}
	}
	if s.Base == "" {
		if out, err := exec.Command("git", "rev-parse", "HEAD").Output(); err == nil {
			s.Base = strings.TrimSpace(string(out))
			return s, s.save()
		}
	}
	return s, nil
}

func (s *state) save() error {
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(stateFile, append(b, '\n'), 0o644)
}

func (s *state) done(l lesson) bool { return slices.Contains(s.Done, l.Dir) }

func (s *state) markDone(l lesson) error {
	if s.done(l) {
		return nil
	}
	s.Done = append(s.Done, l.Dir)
	return s.save()
}

// revealed returns how many hints of a lesson's task have been revealed, of
// the count it has.
func (s *state) revealed(l lesson, task, count int) int {
	return min(s.Hints[l.Dir][task], count)
}

// reveal reveals one more hint of a lesson's task, of the count it has, and
// returns how many are revealed.
func (s *state) reveal(l lesson, task, count int) int {
	if s.Hints[l.Dir] == nil {
		s.Hints[l.Dir] = map[int]int{}
	}
	n := min(s.Hints[l.Dir][task]+1, count)
	s.Hints[l.Dir][task] = n
	return n
}
