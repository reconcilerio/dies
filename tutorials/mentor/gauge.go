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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/tools/go/packages"
)

// A gauge is a directory of gauges/: a Gauge function of the learner's
// that makes dies, from blanks, of the resources it reads, such as its
// input.yaml, and changes them, run with a step recorded after each
// statement, to show what each did to its dies, in each form they can be
// released as. See the package reconciler.io/dies/tutorials/internal/gauge.
//
// A gauge reads what values it likes, in files of its own, and may declare
// types of its own, in Go files beside gauge.go: marked for dies, as lesson
// 16 shows, mentor generates their dies before each run. Only gauge.go's
// statements are steps.

const (
	gaugesDir = "gauges"
	gaugePkg  = module + "/internal/gauge"
	// gaugeClosure is the owner of a closure's variables within Gauge,
	// which are shown while it runs: see instrumentFile
	gaugeClosure = "Gauge.func"
	// gaugeAlias is the name instrumented code imports the gauge package
	// as, which the learner's code doesn't use
	gaugeAlias = "__gauge"
	// gaugeTimeout stops a gauge that doesn't end, such as a loop
	gaugeTimeout = 2 * time.Minute
)

// isGaugeFile is whether a file of a gauge is one the web view edits: its
// gauge.go, the values it reads and the Go files of its own types, but not
// its main.go, its tests or what diegen generates.
func isGaugeFile(name string) bool {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "zz_generated") {
		return false
	}
	switch filepath.Ext(name) {
	case ".yaml", ".yml", ".json":
		return true
	case ".go":
		return name != "main.go" && !strings.HasSuffix(name, "_test.go")
	}
	return false
}

// gaugeFiles returns the files of a gauge the web view edits, in the order
// it shows them: gauge.go, its other Go files, then its values, each in
// order of their names.
func gaugeFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && isGaugeFile(e.Name()) {
			names = append(names, e.Name())
		}
	}
	rank := func(n string) int {
		switch {
		case n == "gauge.go":
			return 0
		case strings.HasSuffix(n, ".go"):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(names, func(a, b string) int { return rank(a) - rank(b) })
	return names, nil
}

// gaugeMarked is whether a gauge declares types marked for dies, which
// diegen generates.
func gaugeMarked(dir string) (bool, error) {
	names, err := gaugeFiles(dir)
	if err != nil {
		return false, err
	}
	for _, n := range names {
		if !strings.HasSuffix(n, ".go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return false, err
		}
		if strings.Contains(string(b), "+die") {
			return true, nil
		}
	}
	return false, nil
}

var gaugeName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type gaugeInfo struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// gauges returns the gauges of the course, in order of their names.
func gauges(root string) ([]gaugeInfo, error) {
	entries, err := os.ReadDir(filepath.Join(root, gaugesDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var ps []gaugeInfo
	for _, e := range entries {
		if !e.IsDir() || !gaugeName.MatchString(e.Name()) {
			continue
		}
		dir := filepath.Join(root, gaugesDir, e.Name())
		if _, err := os.Stat(filepath.Join(dir, "gauge.go")); err != nil {
			continue
		}
		title, _ := gaugeTitle(dir)
		ps = append(ps, gaugeInfo{Name: e.Name(), Title: title})
	}
	return ps, nil
}

// gaugeTitle returns a gauge's title, its README's first heading, and its
// README after it.
func gaugeTitle(dir string) (string, string) {
	b, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		return filepath.Base(dir), ""
	}
	text := string(b)
	first, rest, _ := strings.Cut(text, "\n")
	if strings.HasPrefix(first, "# ") {
		return strings.TrimSpace(first[2:]), strings.TrimSpace(rest)
	}
	return filepath.Base(dir), text
}

func gaugeDir(root, name string) (string, error) {
	if !gaugeName.MatchString(name) {
		return "", fmt.Errorf("there's no gauge %q", name)
	}
	dir := filepath.Join(root, gaugesDir, name)
	if _, err := os.Stat(filepath.Join(dir, "gauge.go")); err != nil {
		return "", fmt.Errorf("there's no gauge %q", name)
	}
	return dir, nil
}

// instrument returns a gauge's Go source with a call to the gauge package's
// Step after each statement of each function it declares, but main, its
// closures' included, each on the statement's last line, so that the
// lines of what the compiler reports are the learner's. A statement that
// returns steps as its function returns, with a deferred Step, so that a
// stamp's callback records what its return did, such as a Rebase's.
// break, continue, goto and fallthrough record nothing.
//
// A statement of Gauge's own, not of a closure within it, that assigns or
// declares variables is followed by a call to Show of each, before its Step,
// so that the gauge shows each that holds a die, by its name.
func instrument(src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "gauge.go", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	out, _ := instrumentFile(fset, f, src, nil, false)
	return out, nil
}

// gaugeExpr is an expression of gauge.go whose values a run records, by its
// id: a call that returns a value, or a variable, recorded as statements
// assign it.
type gaugeExpr struct {
	ID int `json:"id"`
	// Kind is "call" or "var".
	Kind   string `json:"kind"`
	Source string `json:"source"`
	Type   string `json:"type"`
	// Ranges are where it is in gauge.go, each its line, column, end line
	// and end column, as the editor counts them: a call's one, and a
	// variable's each mention.
	Ranges [][4]int `json:"ranges"`
}

// instrumentFile instruments gauge.go, parsed as f, as instrument says. With
// the types of its package, it also records values, as a debugger shows
// them: each call that returns one value is wrapped in a call to the gauge
// package's V, and each variable a statement assigns, or a range declares,
// is recorded by V after it. It returns the expressions it records.
//
// A lesson's exercise.go, traced as its test runs, has no Gauge: with
// lesson, each function's variables are shown, its closures' and its
// parameters included, by Local, until it returns, named by their function,
// such as Update.m, and each function starts with Func, so that the trace
// is of each call its test made.
func instrumentFile(fset *token.FileSet, f *ast.File, src []byte, info *types.Info, lesson bool) ([]byte, []gaugeExpr) {
	type insertion struct {
		at   int
		text string
		// order orders insertions at the same offset: a call's end before
		// a statement's step, before a function's start, a statement's
		// Enter, then a call's start; and nested calls' ends, the inner
		// first, and starts, the outer first
		order, size int
	}
	var ins []insertion
	var exprs []gaugeExpr
	offset := func(p token.Pos) int { return fset.Position(p).Offset }
	// where is a range of gauge.go, as the editor counts its columns
	where := func(from, to token.Pos) [4]int {
		a, b := fset.Position(from), fset.Position(to)
		return [4]int{a.Line, column16(src, a.Offset), b.Line, column16(src, b.Offset)}
	}
	source := func(from, to token.Pos) string {
		text := string(src[offset(from):offset(to)])
		if first, _, multi := strings.Cut(text, "\n"); multi {
			text = strings.TrimSpace(first) + " …"
		}
		return text
	}
	qualifier := func(p *types.Package) string { return p.Name() }

	// vars are the ids of the local variables recorded
	vars := map[types.Object]int{}
	varID := func(id *ast.Ident) (int, bool) {
		if info == nil || id.Name == "_" {
			return 0, false
		}
		obj := info.Defs[id]
		if obj == nil {
			obj = info.Uses[id]
		}
		v, ok := obj.(*types.Var)
		if !ok || v.IsField() || v.Pkg() == nil || v.Parent() == v.Pkg().Scope() {
			return 0, false
		}
		if n, ok := vars[v]; ok {
			return n, true
		}
		n := len(exprs)
		vars[v] = n
		exprs = append(exprs, gaugeExpr{ID: n, Kind: "var", Source: v.Name(), Type: types.TypeString(v.Type(), qualifier)})
		return n, true
	}
	record := func(ids []*ast.Ident) string {
		var sb strings.Builder
		for _, id := range ids {
			if n, ok := varID(id); ok {
				fmt.Fprintf(&sb, "%s.V(%d, %s); ", gaugeAlias, n, id.Name)
			}
		}
		return sb.String()
	}

	// at is a statement's lines and source, as Enter and Step take them
	at := func(s ast.Stmt) string {
		return fmt.Sprintf("%d, %d, %s", fset.Position(s.Pos()).Line, fset.Position(s.End()).Line, strconv.Quote(source(s.Pos(), s.End())))
	}
	step := func(s ast.Stmt) string {
		return fmt.Sprintf("%s.Step(%s)", gaugeAlias, at(s))
	}
	// enter is before a statement, at its start
	enter := func(before, s ast.Stmt) insertion {
		return insertion{at: offset(before.Pos()), text: fmt.Sprintf("%s.Enter(%s); ", gaugeAlias, at(s)), order: 2}
	}
	// assigned are the variables a statement assigns or declares
	assigned := func(s ast.Stmt) []*ast.Ident {
		var names []*ast.Ident
		switch s := s.(type) {
		case *ast.AssignStmt:
			for _, e := range s.Lhs {
				if id, ok := e.(*ast.Ident); ok {
					names = append(names, id)
				}
			}
		case *ast.IncDecStmt:
			if id, ok := s.X.(*ast.Ident); ok {
				names = append(names, id)
			}
		case *ast.DeclStmt:
			if g, ok := s.Decl.(*ast.GenDecl); ok && g.Tok == token.VAR {
				for _, spec := range g.Specs {
					names = append(names, spec.(*ast.ValueSpec).Names...)
				}
			}
		}
		return names
	}
	// shadows reports whether a closure's variable has the name of a
	// variable of a function it's within, such as Gauge's m, which an
	// observer's parameter, m, hides
	shadows := func(id *ast.Ident) bool {
		if info == nil {
			return false
		}
		obj := info.Defs[id]
		if obj == nil || obj.Parent() == nil || obj.Parent().Parent() == nil {
			return false
		}
		_, o := obj.Parent().Parent().LookupParent(id.Name, id.Pos())
		return o != nil && o.Pkg() != nil && o.Parent() != o.Pkg().Scope()
	}
	// shown shows a variable: Gauge's by Show, a closure's of Gauge by
	// Local, by its name, until the closure returns, as the die a stamp
	// passes its fn, and a lesson's by Local, named by its function, owner
	shown := func(owner string, id *ast.Ident) string {
		switch {
		case lesson:
			return fmt.Sprintf("%s.Local(%q, %s); ", gaugeAlias, owner+"."+id.Name, id.Name)
		case owner == gaugeClosure:
			name := id.Name
			if shadows(id) {
				// Gauge's own stays shown, as the closure runs
				name = "func." + name
			}
			return fmt.Sprintf("%s.Local(%q, %s); ", gaugeAlias, name, id.Name)
		}
		return fmt.Sprintf("%s.Show(%q, %s); ", gaugeAlias, id.Name, id.Name)
	}
	// show shows each variable a statement assigns or declares, of a
	// function named owner, or none without an owner
	show := func(owner string, s ast.Stmt) string {
		var sb strings.Builder
		if owner == "" {
			return ""
		}
		for _, id := range assigned(s) {
			if id.Name != "_" {
				if _, ok := s.(*ast.IncDecStmt); !ok {
					sb.WriteString(shown(owner, id))
				}
			}
		}
		return sb.String()
	}
	stmts := func(list []ast.Stmt, owner string) {
		for _, s := range list {
			switch s := s.(type) {
			case *ast.EmptyStmt, *ast.BranchStmt, *ast.CaseClause, *ast.CommClause:
				// a switch's or select's clauses are its body's statements
			case *ast.ReturnStmt:
				ins = append(ins, enter(s, s), insertion{at: offset(s.Pos()), text: "defer " + step(s) + "; ", order: 2})
			case *ast.LabeledStmt:
				if _, ok := s.Stmt.(*ast.EmptyStmt); !ok {
					ins = append(ins, enter(s, s.Stmt), insertion{at: offset(s.End()), text: "; " + step(s.Stmt), order: 1})
				}
			default:
				text := "; " + record(assigned(s)) + show(owner, s)
				ins = append(ins, enter(s, s), insertion{at: offset(s.End()), text: text + step(s), order: 1})
			}
		}
	}
	// calls wraps each call that returns a value in V, but a deferred or
	// go statement's own, which runs later
	later := map[*ast.CallExpr]bool{}
	calls := func(n ast.Node) {
		if info == nil {
			return
		}
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.DeferStmt:
				later[n.Call] = true
			case *ast.GoStmt:
				later[n.Call] = true
			case *ast.RangeStmt:
				// the variables a range declares, as each turn starts
				if n.Tok == token.DEFINE && n.Body != nil {
					var ids []*ast.Ident
					for _, e := range []ast.Expr{n.Key, n.Value} {
						if id, ok := e.(*ast.Ident); ok {
							ids = append(ids, id)
						}
					}
					if text := record(ids); text != "" {
						ins = append(ins, insertion{at: offset(n.Body.Lbrace) + 1, text: " " + text, order: 1})
					}
				}
			case *ast.CallExpr:
				if later[n] {
					return true
				}
				tv, ok := info.Types[n]
				if !ok || !tv.IsValue() || tv.Value != nil {
					return true
				}
				if _, tuple := tv.Type.(*types.Tuple); tuple {
					return true
				}
				if fun, ok := info.Types[n.Fun]; ok && fun.IsType() {
					// a conversion
					return true
				}
				id := len(exprs)
				exprs = append(exprs, gaugeExpr{ID: id, Kind: "call", Source: source(n.Pos(), n.End()), Type: types.TypeString(tv.Type, qualifier), Ranges: [][4]int{where(n.Pos(), n.End())}})
				size := offset(n.End()) - offset(n.Pos())
				ins = append(ins,
					insertion{at: offset(n.Pos()), text: fmt.Sprintf("%s.V(%d, ", gaugeAlias, id), order: 3, size: -size},
					insertion{at: offset(n.End()), text: ")", order: 0, size: size})
			}
			return true
		})
	}
	// inspect steps the statements of a function, showing the variables
	// of owner, if any
	// results names a function's results, those without names
	// __r0, __r1, …, so that its deferred Returned can read them as it
	// returns, and returns their names, quoted, empty of those without, and
	// the expressions that read them, each after a comma
	results := func(ft *ast.FuncType) (names, vals []string) {
		if ft.Results == nil {
			return nil, nil
		}
		n := 0
		for _, field := range ft.Results.List {
			if len(field.Names) > 0 {
				for _, id := range field.Names {
					names = append(names, strconv.Quote(id.Name))
					if id.Name == "_" {
						// a result named _ can't be read
						vals = append(vals, ", nil")
					} else {
						vals = append(vals, ", "+id.Name)
					}
				}
				continue
			}
			id := fmt.Sprintf("__r%d", n)
			n++
			names = append(names, `""`)
			vals = append(vals, ", "+id)
			if ft.Results.Opening == token.NoPos {
				// a lone result without parentheses needs them, named
				ins = append(ins,
					insertion{at: offset(field.Type.Pos()), text: "(" + id + " ", order: 1},
					insertion{at: offset(field.Type.End()), text: ")", order: 1})
			} else {
				ins = append(ins, insertion{at: offset(field.Type.Pos()), text: id + " ", order: 1})
			}
		}
		return names, vals
	}
	var inspect func(n ast.Node, owner string)
	inspect = func(n ast.Node, owner string) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				// a closure's variables aren't Gauge's, but are shown
				// while it runs, and are a lesson's function's
				if owner != "" && !lesson {
					inspect(n.Body, gaugeClosure)
					return false
				}
			case *ast.RangeStmt:
				// the variables a range assigns, shown as each turn starts,
				// as a statement's are after it
				if owner != "" && n.Tok != token.ILLEGAL && n.Body != nil {
					var sb strings.Builder
					for _, e := range []ast.Expr{n.Key, n.Value} {
						if id, ok := e.(*ast.Ident); ok && id.Name != "_" {
							sb.WriteString(shown(owner, id))
						}
					}
					if sb.Len() > 0 {
						// after the values recorded there: see calls
						ins = append(ins, insertion{at: offset(n.Body.Lbrace) + 1, text: " " + sb.String(), order: 1, size: 1})
					}
				}
			case *ast.BlockStmt:
				stmts(n.List, owner)
			case *ast.CaseClause:
				stmts(n.Body, owner)
			case *ast.CommClause:
				stmts(n.Body, owner)
			}
			return true
		})
	}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil || (fd.Recv == nil && (fd.Name.Name == "main" || fd.Name.Name == "init")) {
			continue
		}
		owner := ""
		switch {
		case lesson:
			owner = fd.Name.Name
		case fd.Recv == nil && fd.Name.Name == "Gauge":
			owner = "Gauge"
		}
		inspect(fd.Body, owner)
		calls(fd.Body)
		// each function, its closures' included, ends the statements
		// started within it as it returns: see the gauge package's Call.
		// A lesson's starts a call of its trace, with what it was passed,
		// and ends it with what it returned, and shows its parameters.
		ast.Inspect(fd, func(n ast.Node) bool {
			var body *ast.BlockStmt
			var params []*ast.Field
			var ftype *ast.FuncType
			name := owner
			switch n := n.(type) {
			case *ast.FuncDecl:
				body = n.Body
				if n.Recv != nil {
					params = append(params, n.Recv.List...)
				}
				params = append(params, n.Type.Params.List...)
				ftype = n.Type
			case *ast.FuncLit:
				body = n.Body
				params = n.Type.Params.List
				ftype = n.Type
				name += ".func"
			}
			if body == nil {
				return true
			}
			start := fmt.Sprintf(" defer %s.Return(%s.Call());", gaugeAlias, gaugeAlias)
			if lesson {
				var ids []*ast.Ident
				for _, p := range params {
					ids = append(ids, p.Names...)
				}
				var names, vals []string
				for _, id := range ids {
					if id.Name != "_" {
						names = append(names, strconv.Quote(id.Name))
						vals = append(vals, ", "+id.Name)
					}
				}
				rnames, rvals := results(ftype)
				// a panic is recovered, to record, and panics again, as it
				// was: see the gauge package's Returned
				start = fmt.Sprintf(" __f := %s.Func(%q, []string{%s}%s); defer func() { %s.Returned(__f, recover(), []string{%s}%s) }();",
					gaugeAlias, name, strings.Join(names, ", "), strings.Join(vals, ""),
					gaugeAlias, strings.Join(rnames, ", "), strings.Join(rvals, ""))
				start += " " + record(ids)
				for _, id := range ids {
					if id.Name != "_" {
						start += shown(owner, id)
					}
				}
				// a step of the call as it began, its parameters as passed,
				// at its signature
				start += fmt.Sprintf("%s.Began(__f, %d, %d, %s); ", gaugeAlias,
					fset.Position(n.Pos()).Line, fset.Position(body.Lbrace).Line, strconv.Quote(strings.TrimSpace(source(n.Pos(), body.Lbrace))))
			}
			if _, ok := n.(*ast.FuncLit); ok && !lesson && owner != "" {
				// a closure of Gauge's shows its parameters, as the die a
				// stamp passes its fn, while it runs
				for _, p := range params {
					for _, id := range p.Names {
						if id.Name != "_" {
							start += " " + shown(gaugeClosure, id)
						}
					}
				}
			}
			ins = append(ins, insertion{at: offset(body.Lbrace) + 1, text: start, order: 2, size: math.MinInt})
			return true
		})
	}
	// each mention of a variable recorded
	if len(vars) > 0 {
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				obj := info.Defs[id]
				if obj == nil {
					obj = info.Uses[id]
				}
				if n, ok := vars[obj]; ok && obj != nil {
					exprs[n].Ranges = append(exprs[n].Ranges, where(id.Pos(), id.End()))
				}
			}
			return true
		})
	}
	// the import, on the package clause's line, and a use of it, for a file
	// without a statement to step, at its end
	ins = append(ins,
		insertion{at: offset(f.Name.End()), text: fmt.Sprintf("; import %s %q", gaugeAlias, gaugePkg), order: 1},
		insertion{at: len(src), text: fmt.Sprintf("\nvar _ = %s.Step\n", gaugeAlias), order: 1})

	slices.SortStableFunc(ins, func(a, b insertion) int {
		return cmp.Or(a.at-b.at, a.order-b.order, a.size-b.size)
	})
	var out bytes.Buffer
	last := 0
	for _, i := range ins {
		out.Write(src[last:i.at])
		out.WriteString(i.text)
		last = i.at
	}
	out.Write(src[last:])
	return out.Bytes(), exprs
}

// column16 is the column of an offset of src, as the editor counts it: in
// UTF-16 code units, from 1.
func column16(src []byte, off int) int {
	start := bytes.LastIndexByte(src[:off], '\n') + 1
	n := 1
	for _, r := range string(src[start:off]) {
		n += utf16.RuneLen(r)
	}
	return n
}

// gaugeTypes type-checks a gauge's package, of its file name, gauge.go, as
// src, for instrumentFile to record values by. It returns nil for a package
// that doesn't type-check, which the compiler then reports as the learner
// wrote it.
func gaugeTypes(ctx context.Context, dir, name string, src []byte, flags ...string) (*token.FileSet, *ast.File, *types.Info) {
	file := filepath.Join(dir, name)
	pkgs, err := packages.Load(&packages.Config{
		Context:    ctx,
		Dir:        dir,
		BuildFlags: flags,
		Mode:       packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Overlay:    map[string][]byte{file: src},
	}, ".")
	if err != nil || len(pkgs) != 1 || len(pkgs[0].Errors) > 0 {
		return nil, nil, nil
	}
	pkg := pkgs[0]
	for i, name := range pkg.CompiledGoFiles {
		if filepath.Clean(name) == file && i < len(pkg.Syntax) {
			return pkg.Fset, pkg.Syntax[i], pkg.TypesInfo
		}
	}
	return nil, nil, nil
}

// gaugeRun is what a run of a gauge returned: the steps it recorded, or why
// it didn't run.
type gaugeRun struct {
	Result json.RawMessage `json:"result,omitempty"`
	// Build is the compiler's errors, for a gauge that didn't build.
	Build string `json:"build,omitempty"`
	// Output is what the gauge wrote to stdout and stderr.
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
	// Exprs are the expressions of gauge.go whose values the steps record.
	Exprs []gaugeExpr `json:"exprs,omitempty"`
}

// runGauge builds a gauge with its statements instrumented, through an
// overlay, so that the learner's file isn't changed, and runs it.
func runGauge(ctx context.Context, dir string) (*gaugeRun, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	src, err := os.ReadFile(filepath.Join(abs, "gauge.go"))
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "gauge-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	// the dies of the gauge's own types, which gauge.go uses
	if marked, err := gaugeMarked(abs); err != nil {
		return nil, err
	} else if marked {
		gen := exec.CommandContext(ctx, "go", "tool", "diegen", ".")
		gen.Dir = abs
		if out, err := gen.CombinedOutput(); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return &gaugeRun{Build: relativeTo(abs, diegenErrors(string(out)))}, nil
		}
	}

	// with its types, the gauge records values; without, the compiler
	// says why it doesn't type-check
	var inst []byte
	var exprs []gaugeExpr
	if fset, f, info := gaugeTypes(ctx, abs, "gauge.go", src); info != nil {
		inst, exprs = instrumentFile(fset, f, src, info, false)
	} else if inst, err = instrument(src); err != nil {
		// gopls shows where; the compiler says it as well as parsing does
		return &gaugeRun{Build: relativeTo(abs, err.Error())}, nil
	}
	instFile := filepath.Join(tmp, "gauge.go")
	if err := os.WriteFile(instFile, inst, 0o600); err != nil {
		return nil, err
	}
	overlay, _ := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(abs, "gauge.go"): instFile}})
	overlayFile := filepath.Join(tmp, "overlay.json")
	if err := os.WriteFile(overlayFile, overlay, 0o600); err != nil {
		return nil, err
	}
	bin := filepath.Join(tmp, "gauge")
	build := exec.CommandContext(ctx, "go", "build", "-overlay", overlayFile, "-o", bin, ".")
	build.Dir = abs
	if out, err := build.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// the compiler names the instrumented file, whose lines are the
		// learner's
		return &gaugeRun{Build: relativeTo(tmp, relativeTo(abs, string(out)))}, nil
	}

	ctx, cancel := context.WithTimeout(ctx, gaugeTimeout)
	defer cancel()
	outFile := filepath.Join(tmp, "out.json")
	run := exec.CommandContext(ctx, bin)
	run.Dir = abs
	run.Env = append(os.Environ(), "GAUGE_OUT="+outFile)
	// stdout and stderr, as one file, which the gauge reads the size of
	// at each step, for the web view to show what each step wrote
	console, err := os.Create(filepath.Join(tmp, "console"))
	if err != nil {
		return nil, err
	}
	defer console.Close()
	run.Stdout, run.Stderr = console, console
	runErr := run.Run()
	output, _ := os.ReadFile(console.Name())
	r := &gaugeRun{Output: string(output), Exprs: exprs}
	if b, err := os.ReadFile(outFile); err == nil {
		r.Result = b
	}
	switch {
	case ctx.Err() != nil:
		r.Error = fmt.Sprintf("the gauge didn't finish in %s, and was stopped", gaugeTimeout)
	case runErr != nil && r.Result == nil:
		// a gauge that couldn't start, such as of YAML Gauge doesn't take,
		// says why
		r.Error, r.Output = strings.TrimSpace(r.Output), ""
		if r.Error == "" {
			r.Error = runErr.Error()
		}
	}
	return r, nil
}

// diegenErrors are the lines of diegen's output that aren't its progress.
func diegenErrors(out string) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if !strings.HasPrefix(l, "diegen: ") || strings.Contains(l, "rror") {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return out
	}
	return strings.Join(lines, "\n")
}

// relativeTo makes the paths in a compiler's output relative to dir, which
// the learner knows its files by.
func relativeTo(dir, out string) string {
	out = strings.ReplaceAll(out, dir+string(filepath.Separator), "")
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "# ") {
			continue
		}
		lines = append(lines, strings.TrimPrefix(l, "./"))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// ---- the web view's methods ----

type gaugeParams struct {
	Name    string `json:"name"`
	File    string `json:"file"`
	Content string `json:"content"`
	// To is the name gaugeRename renames File to.
	To string `json:"to,omitempty"`
}

func (s *server) gauges() (any, error) {
	ps, err := gauges(s.c.Root)
	if err != nil {
		return nil, err
	}
	return map[string]any{"gauges": ps}, nil
}

func (s *server) gauge(p gaugeParams) (any, error) {
	dir, err := gaugeDir(s.c.Root, p.Name)
	if err != nil {
		return nil, err
	}
	title, readme := gaugeTitle(dir)
	names, err := gaugeFiles(dir)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}
		files[n] = string(b)
	}
	rel, _ := filepath.Rel(s.c.Root, dir)
	return map[string]any{"name": p.Name, "title": title, "readme": readme, "path": filepath.ToSlash(rel), "files": files, "order": names}, nil
}

func (s *server) gaugeSave(p gaugeParams) (any, error) {
	dir, err := gaugeDir(s.c.Root, p.Name)
	if err != nil {
		return nil, err
	}
	if !isGaugeFile(p.File) {
		return nil, fmt.Errorf("a gauge's %s isn't one to edit", p.File)
	}
	return map[string]any{}, os.WriteFile(filepath.Join(dir, p.File), []byte(p.Content), 0o644)
}

func (s *server) gaugeRun(p gaugeParams) (any, error) {
	dir, err := gaugeDir(s.c.Root, p.Name)
	if err != nil {
		return nil, err
	}
	s.testMu.Lock()
	defer s.testMu.Unlock()
	before, _ := filepath.Glob(filepath.Join(dir, "zz_generated*"))
	r, err := runGauge(context.Background(), dir)
	if after, _ := filepath.Glob(filepath.Join(dir, "zz_generated*")); s.gopls != nil && len(before)+len(after) > 0 {
		// the editors complete the dies diegen generated
		var abs []string
		for _, f := range slices.Compact(slices.Sorted(slices.Values(append(before, after...)))) {
			if a, err := filepath.Abs(f); err == nil {
				abs = append(abs, a)
			}
		}
		_ = s.gopls.filesChanged(abs)
	}
	return r, err
}

// newValuesName is the name of a new file of values for a gauge.
var newValuesName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.ya?ml$`)

// gaugeCreate makes a new YAML file of values for a gauge, for gauge.go to
// read: by its path, relative to gauge.go, or embedded. It fails for a file
// the gauge has already.
func (s *server) gaugeCreate(p gaugeParams) (any, error) {
	dir, err := gaugeDir(s.c.Root, p.Name)
	if err != nil {
		return nil, err
	}
	if !newValuesName.MatchString(p.File) || !isGaugeFile(p.File) {
		return nil, fmt.Errorf("%q isn't a name for a file of values: name it as input.yaml is, of letters, digits, '.', '-' and '_', ending .yaml or .yml", p.File)
	}
	f, err := os.OpenFile(filepath.Join(dir, p.File), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("the gauge has a %s already", p.File)
	} else if err != nil {
		return nil, err
	}
	content := fmt.Sprintf("# Read it in gauge.go by its path, relative to gauge.go:\n#\n#   fed, err := die.FeedYAMLFile(blank, %q)\n", p.File)
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return map[string]any{"file": p.File, "content": content}, nil
}

// valuesName is the name of a file of values of a gauge, which the web view
// renames and deletes: not gauge.go, nor the Go files of its own types,
// whose dies diegen generates.
var valuesName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.(ya?ml|json)$`)

func isValuesFile(name string) bool {
	return valuesName.MatchString(name) && isGaugeFile(name)
}

// gaugeRename renames a file of values of a gauge. gauge.go reads it by
// the name it had until the learner changes it.
func (s *server) gaugeRename(p gaugeParams) (any, error) {
	dir, err := gaugeDir(s.c.Root, p.Name)
	if err != nil {
		return nil, err
	}
	if !isValuesFile(p.File) {
		return nil, fmt.Errorf("the gauge's %s isn't a file of values to rename", p.File)
	}
	if !isValuesFile(p.To) {
		return nil, fmt.Errorf("%q isn't a name for a file of values: name it as input.yaml is, of letters, digits, '.', '-' and '_', ending .yaml, .yml or .json", p.To)
	}
	from, to := filepath.Join(dir, p.File), filepath.Join(dir, p.To)
	if _, err := os.Lstat(to); err == nil {
		return nil, fmt.Errorf("the gauge has a %s already", p.To)
	}
	if err := os.Rename(from, to); err != nil {
		return nil, err
	}
	return map[string]any{"file": p.To}, nil
}

// gaugeDelete deletes a file of values of a gauge. Reset restores one
// that's committed.
func (s *server) gaugeDelete(p gaugeParams) (any, error) {
	dir, err := gaugeDir(s.c.Root, p.Name)
	if err != nil {
		return nil, err
	}
	if !isValuesFile(p.File) {
		return nil, fmt.Errorf("the gauge's %s isn't a file of values to delete", p.File)
	}
	if err := os.Remove(filepath.Join(dir, p.File)); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// gaugeReset restores a gauge's files as they're committed.
func (s *server) gaugeReset(p gaugeParams) (any, error) {
	dir, err := gaugeDir(s.c.Root, p.Name)
	if err != nil {
		return nil, err
	}
	rel, _ := filepath.Rel(s.c.Root, dir)
	// the files to edit that are committed: one the learner added stays
	ls := exec.Command("git", "ls-files", "--", "./"+filepath.ToSlash(rel))
	ls.Dir = s.c.Root
	out, err := ls.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	var paths []string
	for f := range strings.Lines(string(out)) {
		f = strings.TrimSpace(f)
		if filepath.Dir(filepath.FromSlash(f)) == rel && isGaugeFile(filepath.Base(f)) {
			paths = append(paths, "./"+f)
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("the gauge %s isn't committed, so there's nothing to reset it to", p.Name)
	}
	cmd := exec.Command("git", append([]string{"restore", "--source=HEAD", "--worktree", "--"}, paths...)...)
	cmd.Dir = s.c.Root
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("git restore: %s", strings.TrimSpace(string(out)))
	}
	return s.gauge(p)
}
