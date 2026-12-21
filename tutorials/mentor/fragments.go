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
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The web view shows each task of a lesson as an editor of the parts of the
// learner's files the task changes: its fragment. A fragment is the
// top-level declarations whose doc or body has the task's TODO(N), each
// with the comments above it, such as markers, or the declarations
// lesson.json names for the task.

// span is a run of whole lines of one of a lesson's files, 1-based and
// inclusive.
type span struct {
	// File is the file's name, in the lesson's directory.
	File  string `json:"file"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	// Names is the declarations within it: a function's or method's name
	// (Type.Method), a type's, a variable's or constant's, or "package" for
	// the package clause and its doc.
	Names []string `json:"names"`
	// Func is whether a function or method is among them: one the learner
	// implements, whose calls a trace steps through.
	Func bool `json:"func,omitempty"`
}

// fragment is the code a task changes.
type fragment struct {
	Task  int    `json:"task"`
	Spans []span `json:"spans"`
	// Floating is whether a TODO of the task sits above a declaration
	// rather than in it, which asks for code of its own, such as a new
	// declaration.
	Floating bool `json:"floating,omitempty"`
}

// region is a top-level declaration of a file, with the comments above it.
type region struct {
	span
	// todos is the tasks whose TODO is within it, and floating those
	// whose TODO is above the declaration, rather than its doc or body.
	todos    map[int]bool
	floating map[int]bool
}

var todoPattern = regexp.MustCompile(`TODO\((\d+)\)`)

// fileRegions parses a file into its top-level regions: the package
// clause, with the file's doc, then each declaration, with every comment
// between it and the one before.
func fileRegions(name string, src []byte) ([]*region, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	line := func(p token.Pos) int { return fset.Position(p).Line }

	// the license header, a block comment at the very top, isn't the
	// package's
	comments := f.Comments
	if len(comments) > 0 && line(comments[0].Pos()) == 1 && strings.HasPrefix(comments[0].List[0].Text, "/*") && comments[0].End() < f.Package {
		comments = comments[1:]
	}
	pkgLine := line(f.Package)
	pkg := &region{span: span{File: filepath.Base(name), Start: pkgLine, End: pkgLine, Names: []string{"package"}}}
	for _, c := range comments {
		if c.Pos() < f.Package {
			pkg.Start = line(c.Pos())
			break
		}
	}
	regions := []*region{pkg}

	prevEnd := pkgLine
	for _, d := range f.Decls {
		start := line(d.Pos())
		for _, c := range comments {
			if l := line(c.Pos()); l > prevEnd && l < start {
				start = l
				break
			}
		}
		end := line(d.End())
		regions = append(regions, &region{span: span{File: filepath.Base(name), Start: start, End: end, Names: declNames(d), Func: isFunc(d)}})
		prevEnd = end
	}

	for _, c := range f.Comments {
		for _, cm := range c.List {
			for _, m := range todoPattern.FindAllStringSubmatch(cm.Text, -1) {
				n, _ := strconv.Atoi(m[1])
				l := line(cm.Pos())
				r := regionAt(regions, l)
				if r == nil {
					// after the last declaration: a region of its own
					r = &region{span: span{File: filepath.Base(name), Start: line(c.Pos()), End: line(c.End())}}
					regions = append(regions, r)
				}
				if r.todos == nil {
					r.todos, r.floating = map[int]bool{}, map[int]bool{}
				}
				r.todos[n] = true
				if isFloating(f, c) {
					r.floating[n] = true
				}
			}
		}
	}
	return regions, nil
}

func regionAt(regions []*region, line int) *region {
	for _, r := range regions {
		if line >= r.Start && line <= r.End {
			return r
		}
	}
	return nil
}

// isFloating reports whether a comment is between declarations, rather
// than a declaration's doc, within one, or the package's.
func isFloating(f *ast.File, c *ast.CommentGroup) bool {
	if c.Pos() < f.Package {
		return false
	}
	for _, d := range f.Decls {
		if c.Pos() >= d.Pos() && c.End() <= d.End() {
			return false
		}
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Doc == c {
				return false
			}
		case *ast.GenDecl:
			if d.Doc == c {
				return false
			}
		}
	}
	return true
}

// isFunc reports whether a declaration is a function's or method's.
func isFunc(d ast.Decl) bool {
	_, ok := d.(*ast.FuncDecl)
	return ok
}

func declNames(d ast.Decl) []string {
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv != nil && len(d.Recv.List) > 0 {
			return []string{recvName(d.Recv.List[0].Type) + "." + d.Name.Name}
		}
		return []string{d.Name.Name}
	case *ast.GenDecl:
		if d.Tok == token.IMPORT {
			return []string{"import"}
		}
		var names []string
		for _, s := range d.Specs {
			switch s := s.(type) {
			case *ast.TypeSpec:
				names = append(names, s.Name.Name)
			case *ast.ValueSpec:
				for _, n := range s.Names {
					names = append(names, n.Name)
				}
			}
		}
		return names
	}
	return nil
}

func recvName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return recvName(e.X)
	case *ast.IndexExpr:
		return recvName(e.X)
	case *ast.IndexListExpr:
		return recvName(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}

// learnerFiles returns the names of the Go files of a lesson a learner
// writes: not its tests, nor generated files.
func learnerFiles(l lesson) ([]string, error) {
	return sources(l.Lesson())
}

// fragments returns each task's fragment of a lesson's files, by the
// task's number, from the files' sources by name. pristine is the files as
// the lesson started, if known: a task keeps the declarations its TODO was
// in then, after the learner removes the TODO.
func fragments(l lesson, files, pristine map[string][]byte) (map[int]*fragment, error) {
	all, err := allRegions(files)
	if err != nil {
		return nil, err
	}
	// the declarations of each task as the lesson started, by file and name
	started := map[int]map[string]bool{}
	if pristine != nil {
		if regions, err := allRegions(pristine); err == nil {
			for _, r := range regions {
				for n := range r.todos {
					if started[n] == nil {
						started[n] = map[string]bool{}
					}
					for _, d := range r.Names {
						started[n][r.File+"\x00"+d] = true
					}
				}
			}
		}
	}
	picked := map[int][]*region{}
	frags := map[int]*fragment{}
	pick := func(n int, r *region) {
		if frags[n] == nil {
			frags[n] = &fragment{Task: n}
		}
		if !slices.Contains(picked[n], r) {
			picked[n] = append(picked[n], r)
		}
	}
	for _, r := range all {
		for n := range r.todos {
			pick(n, r)
			if r.floating[n] {
				frags[n].Floating = true
			}
		}
		for n, decls := range started {
			for _, d := range r.Names {
				if decls[r.File+"\x00"+d] {
					pick(n, r)
				}
			}
		}
	}
	for key, decls := range l.Fragments {
		n, err := strconv.Atoi(key)
		if err != nil {
			return nil, fmt.Errorf("lesson.json: fragments: %q isn't a task's number", key)
		}
		picked[n] = nil
		for _, d := range decls {
			found := false
			for _, r := range all {
				if slices.Contains(r.Names, d) {
					pick(n, r)
					found = true
				}
			}
			// a learner may rename it; the lesson as it's written mustn't
			if !found && pristine == nil {
				return nil, fmt.Errorf("lesson.json: fragments: task %d names %s, which the lesson's files don't declare", n, d)
			}
		}
	}
	for n, regions := range picked {
		frags[n].Spans = mergeSpans(regions, files)
	}
	return frags, nil
}

// importSpans returns the import declarations of a lesson's files, with
// the comments above them, which the web view shows atop each task's
// editor of their file: the packages the learner's code can use. A file
// that doesn't parse, mid-edit, has none.
func importSpans(files map[string][]byte) []span {
	spans := []span{}
	for _, n := range slices.Sorted(mapKeys(files)) {
		regions, err := fileRegions(n, files[n])
		if err != nil {
			continue
		}
		var imports []*region
		for _, r := range regions {
			if slices.Equal(r.Names, []string{"import"}) {
				imports = append(imports, r)
			}
		}
		spans = append(spans, mergeSpans(imports, files)...)
	}
	return spans
}

func allRegions(files map[string][]byte) ([]*region, error) {
	var all []*region
	for _, n := range slices.Sorted(mapKeys(files)) {
		regions, err := fileRegions(n, files[n])
		if err != nil {
			return nil, err
		}
		all = append(all, regions...)
	}
	return all, nil
}

// pristineFiles returns a lesson's files as they were committed at a
// commit, such as the one the course started at, those that were.
func pristineFiles(l lesson, commit string, names []string) map[string][]byte {
	if commit == "" {
		return nil
	}
	files := map[string][]byte{}
	for _, n := range names {
		out, err := exec.Command("git", "show", commit+":./"+filepath.ToSlash(filepath.Join(l.Lesson(), n))).Output()
		if err == nil {
			files[n] = out
		}
	}
	return files
}

// mergeSpans sorts regions by file and line, and joins those apart by only
// blank lines, so that an editor shows them as one.
func mergeSpans(regions []*region, files map[string][]byte) []span {
	slices.SortFunc(regions, func(a, b *region) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return a.Start - b.Start
	})
	var spans []span
	for _, r := range regions {
		if len(spans) > 0 {
			last := &spans[len(spans)-1]
			if last.File == r.File && r.Start <= last.End+1+blankRun(files[r.File], last.End) {
				if r.End > last.End {
					last.End = r.End
				}
				for _, n := range r.Names {
					if !slices.Contains(last.Names, n) {
						last.Names = append(last.Names, n)
					}
				}
				last.Func = last.Func || r.Func
				continue
			}
		}
		spans = append(spans, span{File: r.File, Start: r.Start, End: r.End, Names: slices.Clone(r.Names), Func: r.Func})
	}
	return spans
}

// blankRun returns how many blank lines follow a line, 1-based, of a
// source.
func blankRun(src []byte, after int) int {
	lines := strings.Split(string(src), "\n")
	n := 0
	for i := after; i < len(lines) && strings.TrimSpace(lines[i]) == ""; i++ {
		n++
	}
	return n
}

func mapKeys[K comparable, V any](m map[K]V) func(func(K) bool) {
	return func(yield func(K) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// taskTitle is a test's subtest of a task, as the lesson's tests name it.
var taskTitle = regexp.MustCompile(`"task (\d+): ([^"]*)"`)

// task is one of a lesson's tasks, as its tests name it.
type task struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// tasks returns a lesson's tasks, from the subtests its tests run, in
// order.
func tasks(l lesson) ([]task, error) {
	entries, err := os.ReadDir(l.Lesson())
	if err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	var ts []task
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(l.Lesson(), e.Name()))
		if err != nil {
			return nil, err
		}
		for _, m := range taskTitle.FindAllStringSubmatch(string(b), -1) {
			n, _ := strconv.Atoi(m[1])
			if !seen[n] {
				seen[n] = true
				ts = append(ts, task{Number: n, Title: m[2]})
			}
		}
	}
	slices.SortFunc(ts, func(a, b task) int { return a.Number - b.Number })
	return ts, nil
}

// readFiles reads the named files of a directory.
func readFiles(dir string, names []string) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}
		files[n] = b
	}
	return files, nil
}

// solutionText returns the solution's code of a task's fragment: the
// solution's declarations of the same names, and, for a TODO that asks for
// code of its own, the declarations the solution adds.
func solutionText(l lesson, f *fragment, learner map[string][]byte) (string, error) {
	files, err := readSolution(l)
	if err != nil {
		return "", err
	}
	learnerNames := map[string]bool{}
	for n, src := range learner {
		regions, err := fileRegions(n, src)
		if err != nil {
			continue
		}
		for _, r := range regions {
			for _, d := range r.Names {
				learnerNames[d] = true
			}
		}
	}
	want := map[string]bool{}
	for _, s := range f.Spans {
		for _, n := range s.Names {
			want[n] = true
		}
	}
	var parts []string
	for _, n := range slices.Sorted(mapKeys(files)) {
		regions, err := fileRegions(n, files[n])
		if err != nil {
			return "", err
		}
		lines := strings.Split(string(files[n]), "\n")
		for _, r := range regions {
			match := false
			for _, d := range r.Names {
				// the package clause only of the file the fragment is in
				if d == "package" {
					if want[d] && slices.ContainsFunc(f.Spans, func(s span) bool { return s.File == n && slices.Contains(s.Names, "package") }) {
						match = true
					}
					continue
				}
				if want[d] || f.Floating && !learnerNames[d] && d != "import" {
					match = true
				}
			}
			if match {
				parts = append(parts, strings.Join(lines[r.Start-1:r.End], "\n"))
			}
		}
	}
	return strings.Join(parts, "\n\n"), nil
}
