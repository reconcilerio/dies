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
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A lesson's stub, the code a learner starts from, is generated from its
// solution, whose files mark what the stub has in place of the solution's
// code, in block comments, which gofmt leaves where they are, even in a doc
// comment:
//
//	/*mentor:stub
//		// TODO(1): read the kind from dieappsv1.DeploymentDieBlank.
//		return ""
//	*/
//		return dieappsv1.DeploymentDieBlank.Kind().Get()
//	/*mentor:end*/
//
// The stub has the lines within /*mentor:stub and */, as they're written, in
// place of the solution's lines after them, to /*mentor:end*/. Lines within
// /*mentor:solution*/ and /*mentor:end*/ are the solution's alone. The
// markers are each on a line of their own. The stub's imports are the
// solution's it uses, and a solution's file of which the stub has nothing,
// not even its package clause, isn't of the stub.
//
// A marker can't be within the doc of a type or of a field, which diegen
// copies to the dies it generates, nor within the markers above it, which
// diegen reads only from a comment of markers alone: where a type's doc or
// markers differ, the stub's lines are the whole declaration, separated
// from the solution's by a blank line.
//
// A learner sees the solution, by mentor solution or in the web view,
// without its markers or the stub's lines.

const (
	stubMarker     = "/*mentor:stub"
	solutionMarker = "/*mentor:solution*/"
	endMarker      = "/*mentor:end*/"
)

// splitSolution returns the stub and the solution of a solution's file:
// the stub nil if it has nothing of the file.
func splitSolution(name string, src []byte) (stub, solution []byte, err error) {
	if err := checkMarkerPlaces(name, src); err != nil {
		return nil, nil, err
	}
	var st, so bytes.Buffer
	const (
		both = iota
		stubOnly
		solutionOnly
	)
	mode, opened := both, 0
	lines := strings.SplitAfter(string(src), "\n")
	for i, line := range lines {
		n := i + 1
		trimmed := strings.TrimSpace(line)
		switch mode {
		case both:
			switch {
			case trimmed == solutionMarker:
				mode, opened = solutionOnly, n
			case trimmed == stubMarker+"*/":
				// a stub of nothing, as /*mentor:solution*/
				mode, opened = solutionOnly, n
			case trimmed == stubMarker:
				mode, opened = stubOnly, n
			case strings.Contains(line, "mentor:"+"stub") || strings.Contains(line, solutionMarker) || strings.Contains(line, endMarker):
				return nil, nil, fmt.Errorf("%s:%d: a mentor marker is on a line of its own", name, n)
			default:
				st.WriteString(line)
				so.WriteString(line)
			}
		case stubOnly:
			switch {
			case trimmed == "*/":
				mode = solutionOnly
			case strings.Contains(line, "*/"):
				return nil, nil, fmt.Errorf("%s:%d: the stub's lines, from line %d, end with */ on a line of its own, and can't have */ themselves", name, n, opened)
			default:
				st.WriteString(line)
			}
		case solutionOnly:
			switch {
			case trimmed == endMarker:
				mode = both
			case trimmed == solutionMarker || strings.HasPrefix(trimmed, stubMarker):
				return nil, nil, fmt.Errorf("%s:%d: the marker of line %d ends with %s before another starts", name, n, opened, endMarker)
			default:
				so.WriteString(line)
			}
		}
	}
	if mode != both {
		return nil, nil, fmt.Errorf("%s:%d: the marker has no %s after it", name, opened, endMarker)
	}

	solution, err = format.Source(so.Bytes())
	if err != nil {
		return nil, nil, fmt.Errorf("%s, without its markers: %w", name, err)
	}
	if strings.TrimSpace(st.String()) == "" {
		return nil, solution, nil
	}
	stub, err = pruneImports(name, st.Bytes())
	if err != nil {
		return nil, nil, fmt.Errorf("%s's stub: %w", name, err)
	}
	if err := checkNoHiddenFuncs(name, stub, solution); err != nil {
		return nil, nil, err
	}
	return stub, solution, nil
}

// checkNoHiddenFuncs checks the solution declares no function the stub
// doesn't: a helper hidden from the stub is no help to a learner, who can't
// see it in what they write, nor where they compare the solution with
// their own.
func checkNoHiddenFuncs(name string, stub, solution []byte) error {
	funcs := func(src []byte) (map[string]token.Pos, error) {
		f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		out := map[string]token.Pos{}
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				out[funcName(fd)] = fd.Pos()
			}
		}
		return out, nil
	}
	inStub, err := funcs(stub)
	if err != nil {
		return fmt.Errorf("%s's stub: %w", name, err)
	}
	inSolution, err := funcs(solution)
	if err != nil {
		return err
	}
	var hidden []string
	for fn := range inSolution {
		if _, ok := inStub[fn]; !ok {
			hidden = append(hidden, fn)
		}
	}
	if len(hidden) > 0 {
		slices.Sort(hidden)
		return fmt.Errorf("%s: the solution declares %s, which the stub doesn't: write it within the solution of the task that uses it, or declare it in the stub", name, strings.Join(hidden, ", "))
	}
	return nil
}

// funcName is a function's name, as T.M for a method.
func funcName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	t := fd.Recv.List[0].Type
	if st, ok := t.(*ast.StarExpr); ok {
		t = st.X
	}
	switch x := t.(type) {
	case *ast.IndexExpr:
		t = x.X
	case *ast.IndexListExpr:
		t = x.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "." + fd.Name.Name
	}
	return fd.Name.Name
}

// checkMarkerPlaces checks no marker is within the doc of a type or a
// field, which diegen would copy to its dies, or read its markers from.
func checkMarkerPlaces(name string, src []byte) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return err
	}
	var problems []string
	check := func(what string, cg *ast.CommentGroup) {
		if cg == nil {
			return
		}
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "/*mentor:") {
				problems = append(problems, fmt.Sprintf("%s: a marker is within %s, which diegen reads: put a blank line between them, and the stub's lines and the solution's around the whole declaration", fset.Position(c.Pos()), what))
			}
		}
	}
	// the comment just above a type's doc, which diegen reads its markers
	// from when it has markers alone
	above := func(doc *ast.CommentGroup, at token.Pos) *ast.CommentGroup {
		if doc != nil {
			at = doc.Pos()
		}
		var last *ast.CommentGroup
		for _, cg := range f.Comments {
			if cg.End() >= at {
				break
			}
			last = cg
		}
		if last == nil || fset.Position(at).Line-fset.Position(last.End()).Line != 2 {
			return nil
		}
		for _, c := range last.List {
			if strings.HasPrefix(c.Text, "// +") {
				return last
			}
		}
		return nil
	}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts := spec.(*ast.TypeSpec)
			doc := ts.Doc
			if doc == nil && len(gd.Specs) == 1 {
				doc = gd.Doc
			}
			check(ts.Name.Name+"'s doc", doc)
			check(ts.Name.Name+"'s markers", above(doc, gd.Pos()))
			if st, ok := ts.Type.(*ast.StructType); ok {
				for _, field := range st.Fields.List {
					what := "the doc of " + ts.Name.Name + "'s embedded field"
					if len(field.Names) > 0 {
						what = ts.Name.Name + "." + field.Names[0].Name + "'s doc"
					}
					check(what, field.Doc)
					check(what, field.Comment)
				}
			}
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}

// pruneImports removes the imports a file doesn't use, as a stub that leaves
// the solution's code to the learner doesn't use the packages it does, and
// formats it. An import block it leaves empty stays, as import (): it's
// where the learner adds the imports their code needs, which the web view
// shows atop each task's editor, as it shows only the imports a file has.
func pruneImports(name string, src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := s.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	unused := map[int]bool{}
	for _, spec := range f.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, err
		}
		local := importName(p)
		if spec.Name != nil {
			local = spec.Name.Name
		}
		if local == "_" || local == "." || used[local] {
			continue
		}
		start, end := fset.Position(spec.Pos()).Line, fset.Position(spec.End()).Line
		if start != end || fset.Position(f.Package).Line == start {
			return nil, fmt.Errorf("can't remove the import of %s, which it doesn't use: put it on a line of its own", p)
		}
		unused[start] = true
	}
	if len(unused) == 0 {
		return format.Source(src)
	}
	var b strings.Builder
	for i, line := range strings.SplitAfter(string(src), "\n") {
		if unused[i+1] {
			continue
		}
		b.WriteString(line)
	}
	return format.Source([]byte(b.String()))
}

var majorVersion = regexp.MustCompile(`^v[0-9]+$`)

// importName is the name a package of an import path most likely has: its
// last element, but a major version's, such as v2.
func importName(path string) string {
	parts := strings.Split(path, "/")
	n := parts[len(parts)-1]
	if majorVersion.MatchString(n) && len(parts) > 1 {
		n = parts[len(parts)-2]
	}
	n = strings.TrimPrefix(n, "go-")
	return strings.NewReplacer("-", "", ".", "").Replace(n)
}

// generateStubs returns a lesson's stub, generated from its solution, by the
// name of each of its files.
func generateStubs(l lesson) (map[string][]byte, error) {
	names, err := sources(l.Solution())
	if err != nil {
		return nil, err
	}
	stubs := map[string][]byte{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(l.Solution(), n))
		if err != nil {
			return nil, err
		}
		stub, _, err := splitSolution(filepath.Join(l.Solution(), n), b)
		if err != nil {
			return nil, err
		}
		if stub != nil {
			stubs[n] = stub
		}
	}
	return stubs, nil
}

// readSolution returns a lesson's solution, as a learner sees it: without
// its markers or its stub's lines, by the name of each of its files.
func readSolution(l lesson) (map[string][]byte, error) {
	names, err := sources(l.Solution())
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(l.Solution(), n))
		if err != nil {
			return nil, err
		}
		_, solution, err := splitSolution(filepath.Join(l.Solution(), n), b)
		if err != nil {
			return nil, err
		}
		files[n] = solution
	}
	return files, nil
}

// syncStubs writes each lesson's stub, generated from its solution, over
// the lesson's files, or with check only reports the files that differ, and
// those of the lesson its solution doesn't generate. Its generated dies are
// left as they are.
func (c *course) syncStubs(check bool) ([]string, error) {
	var stale []string
	for _, l := range c.Lessons {
		stubs, err := generateStubs(l)
		if err != nil {
			return nil, err
		}
		names, err := sources(l.Lesson())
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			if _, ok := stubs[n]; !ok && check {
				// a file of the lesson its solution doesn't generate
				stale = append(stale, filepath.Join(l.Lesson(), n))
			}
		}
		for _, n := range slices.Sorted(maps.Keys(stubs)) {
			to := filepath.Join(l.Lesson(), n)
			if have, err := os.ReadFile(to); err == nil && bytes.Equal(have, stubs[n]) {
				continue
			}
			if check {
				stale = append(stale, to)
				continue
			}
			if err := os.WriteFile(to, stubs[n], 0o644); err != nil {
				return nil, err
			}
		}
	}
	return stale, nil
}
