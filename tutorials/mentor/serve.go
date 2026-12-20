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
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/tools/go/packages"
)

// mentor serve --stdio serves the web view of the course, which the dies
// tutorials' VS Code extension shows in a webview: there's no network port.
// It reads requests from stdin and writes responses, and messages of its
// own, to stdout, one JSON object a line:
//
//	→ {"id": 1, "method": "lesson", "params": {"dir": "02-stamping"}}
//	← {"id": 1, "result": {…}}
//	← {"method": "fileChanged", "params": {…}}
//
// The method lsp passes a message of the language server protocol to gopls,
// and gopls's messages come back as lsp messages of mentor's own.

//go:embed web
var web embed.FS

type request struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type response struct {
	ID     json.RawMessage `json:"id"`
	Result any             `json:"result"`
	Error  string          `json:"error,omitempty"`
}

type notification struct {
	Method string `json:"method"`
	Params any    `json:"params"`
}

type server struct {
	c *course

	outMu sync.Mutex
	out   io.Writer

	// mu guards the course's state, and what the server knows of the
	// lesson the web view has open
	mu sync.Mutex
	// watching is the lesson the web view has open, and known its files as
	// the web view has them, to tell it when they change otherwise
	watching string
	known    map[string]string

	// testMu runs one lesson's tests, or diegen, at a time
	testMu sync.Mutex

	goplsOnce sync.Once
	gopls     *gopls
	goplsErr  error

	// pristine is each lesson's files as the course started, by lesson
	pristineMu sync.Mutex
	pristine   map[string]map[string][]byte

	diegenMu    sync.Mutex
	diegenTimer *time.Timer
}

func (c *course) serve(args []string) error {
	if len(args) == 0 || args[0] != "--stdio" {
		return errors.New("mentor serve --stdio serves the web view of the course to the dies tutorials' VS Code extension, which runs it: it has no port to open in a browser")
	}
	s := &server{c: c, out: os.Stdout, known: map[string]string{}}
	defer func() {
		if s.gopls != nil {
			s.gopls.stop()
		}
	}()
	go s.watch()
	return s.run(os.Stdin)
}

func (s *server) run(in io.Reader) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 1<<20), 1<<26)
	var wg sync.WaitGroup
	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			s.send(notification{Method: "error", Params: err.Error()})
			continue
		}
		// gopls's messages keep their order; the rest, such as a test run,
		// mustn't hold up the editors
		if req.Method == "lsp" {
			s.handle(req)
			continue
		}
		wg.Go(func() { s.handle(req) })
	}
	wg.Wait()
	return scanner.Err()
}

func (s *server) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(notification{Method: "error", Params: err.Error()})
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	_, _ = s.out.Write(append(b, '\n'))
}

func (s *server) handle(req request) {
	result, err := s.dispatch(req.Method, req.Params)
	if req.ID == nil {
		if err != nil {
			s.send(notification{Method: "error", Params: fmt.Sprintf("%s: %v", req.Method, err)})
		}
		return
	}
	resp := response{ID: req.ID, Result: result}
	if err != nil {
		resp.Error = err.Error()
	}
	s.send(resp)
}

type lessonParams struct {
	Dir     string `json:"dir"`
	Task    int    `json:"task"`
	File    string `json:"file"`
	Content string `json:"content"`
	Nonce   string `json:"nonce"`
	// Trace asks test to trace the tests' calls of the learner's
	// functions: see traceTest.
	Trace bool `json:"trace"`
	// First is, of test of every task traced, a task to run first, as it
	// was just edited: its report comes first, as a notification, tested.
	First int `json:"first"`
}

func (s *server) dispatch(method string, raw json.RawMessage) (any, error) {
	if method == "lsp" {
		g, err := s.goplsProc()
		if err != nil {
			return nil, err
		}
		return nil, g.send(raw)
	}
	if strings.HasPrefix(method, "gauge") {
		var p gaugeParams
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
		}
		switch method {
		case "gauges":
			return s.gauges()
		case "gauge":
			return s.gauge(p)
		case "gaugeSave":
			return s.gaugeSave(p)
		case "gaugeCreate":
			return s.gaugeCreate(p)
		case "gaugeRename":
			return s.gaugeRename(p)
		case "gaugeDelete":
			return s.gaugeDelete(p)
		case "gaugeRun":
			return s.gaugeRun(p)
		case "gaugeReset":
			return s.gaugeReset(p)
		}
		return nil, fmt.Errorf("unknown method %q", method)
	}
	var p lessonParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
	}
	switch method {
	case "page":
		return s.page(p.Nonce)
	case "course":
		return s.course()
	case "lesson":
		return s.lesson(p.Dir)
	case "save":
		return s.save(p.Dir, p.File, p.Content)
	case "test":
		return s.test(p.Dir, p.Task, p.Trace, p.First)
	case "solution":
		return s.solution(p.Dir, p.Task)
	case "fragments":
		return s.fragments(p.Dir)
	}
	return nil, fmt.Errorf("unknown method %q", method)
}

func (s *server) goplsProc() (*gopls, error) {
	s.goplsOnce.Do(func() {
		s.gopls, s.goplsErr = startGopls(s.c.Root, func(msg json.RawMessage) {
			s.send(notification{Method: "lsp", Params: msg})
		})
	})
	return s.gopls, s.goplsErr
}

// page returns the web view's page, its scripts and styles inline, each
// script with the nonce the webview's content security policy allows.
func (s *server) page(nonce string) (any, error) {
	if !regexp.MustCompile(`^[A-Za-z0-9]{16,}$`).MatchString(nonce) {
		return nil, errors.New("page needs a nonce of 16 or more letters and digits")
	}
	read := func(name string) string {
		b, _ := web.ReadFile("web/" + name)
		return string(b)
	}
	html := read("index.html")
	html = strings.ReplaceAll(html, "{{style}}", read("style.css"))
	html = strings.ReplaceAll(html, "{{lsp}}", read("lsp-client.js"))
	html = strings.ReplaceAll(html, "{{app}}", read("app.js"))
	html = strings.ReplaceAll(html, "{{nonce}}", nonce)
	return map[string]string{"html": html}, nil
}

type lessonInfo struct {
	Dir     string `json:"dir"`
	Number  int    `json:"number"`
	Title   string `json:"title"`
	Minutes int    `json:"minutes"`
	Done    bool   `json:"done"`
	Part    string `json:"part,omitempty"`
}

var (
	partHeading = regexp.MustCompile(`^\*\*(Part \d+: .+)\*\*$`)
	lessonItem  = regexp.MustCompile(`^(\d+)\. \[`)
)

// parts returns the part of the course each lesson is in, by its number,
// as the course's README lists them.
func parts(root string) map[int]string {
	b, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		return nil
	}
	ps := map[int]string{}
	part := ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if m := partHeading.FindStringSubmatch(line); m != nil {
			part = m[1]
		} else if m := lessonItem.FindStringSubmatch(line); m != nil && part != "" {
			n, _ := strconv.Atoi(m[1])
			ps[n] = part
		}
	}
	return ps
}

func (s *server) course() (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps := parts(s.c.Root)
	var ls []lessonInfo
	for _, l := range s.c.Lessons {
		ls = append(ls, lessonInfo{Dir: l.Dir, Number: l.Number, Title: l.Title, Minutes: l.Minutes, Done: s.c.State.done(l), Part: ps[l.Number]})
	}
	cur, err := s.c.current(nil)
	if err != nil {
		return nil, err
	}
	return map[string]any{"lessons": ls, "current": cur.Dir, "root": s.c.Root}, nil
}

func (s *server) find(dir string) (lesson, error) {
	for _, l := range s.c.Lessons {
		if l.Dir == dir {
			return l, nil
		}
	}
	return lesson{}, fmt.Errorf("there's no lesson %q", dir)
}

func (s *server) lesson(dir string) (any, error) {
	l, err := s.find(dir)
	if err != nil {
		return nil, err
	}
	readme, err := os.ReadFile(filepath.Join(l.Lesson(), "README.md"))
	if err != nil {
		return nil, err
	}
	names, err := learnerFiles(l)
	if err != nil {
		return nil, err
	}
	files, err := readFiles(l.Lesson(), names)
	if err != nil {
		return nil, err
	}
	frags, fragErr := s.fragmentsOf(l, names, files)
	ts, err := tasks(l)
	if err != nil {
		return nil, err
	}
	all, err := lessonHints(l)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.watching = l.Dir
	s.known = map[string]string{}
	contents := map[string]string{}
	for n, b := range files {
		contents[n] = string(b)
		s.known[n] = string(b)
	}
	result := map[string]any{
		"dir":       l.Dir,
		"number":    l.Number,
		"title":     l.Title,
		"minutes":   l.Minutes,
		"done":      s.c.State.done(l),
		"readme":    string(readme),
		"root":      s.c.Root,
		"path":      filepath.ToSlash(l.Lesson()),
		"files":     contents,
		"tasks":     ts,
		"fragments": frags,
		"imports":   importSpans(files),
		"hints":     all,
		"generate":  l.Generate,
	}
	if fragErr != nil {
		result["fragmentError"] = fragErr.Error()
	}
	for i, o := range s.c.Lessons {
		if o.Dir != l.Dir {
			continue
		}
		if i > 0 {
			result["prev"] = s.c.Lessons[i-1].Dir
		}
		if i+1 < len(s.c.Lessons) {
			result["next"] = s.c.Lessons[i+1].Dir
		}
	}
	return result, nil
}

// save writes one of a lesson's files, as the web view edited it, and
// returns its fragments as they are now, if they parse.
func (s *server) save(dir, file, content string) (any, error) {
	l, err := s.find(dir)
	if err != nil {
		return nil, err
	}
	names, err := learnerFiles(l)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(names, file) {
		return nil, fmt.Errorf("%s isn't one of the lesson's files to edit", file)
	}
	s.mu.Lock()
	err = os.WriteFile(filepath.Join(l.Lesson(), file), []byte(content), 0o644)
	if err == nil && s.watching == l.Dir {
		s.known[file] = content
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if l.Generate {
		s.generateSoon(l)
	}
	files, err := readFiles(l.Lesson(), names)
	if err != nil {
		return nil, err
	}
	frags, err := s.fragmentsOf(l, names, files)
	if err != nil {
		// a file that doesn't parse, mid-edit, keeps the fragments it had
		return map[string]any{"saved": true}, nil
	}
	return map[string]any{"saved": true, "fragments": frags, "imports": importSpans(files)}, nil
}

// generateSoon generates a lesson's dies, a moment after the last save,
// so that the editors complete them as mentor test would generate them.
func (s *server) generateSoon(l lesson) {
	s.diegenMu.Lock()
	defer s.diegenMu.Unlock()
	if s.diegenTimer != nil {
		s.diegenTimer.Stop()
	}
	s.diegenTimer = time.AfterFunc(time.Second, func() {
		marked, err := hasMarkers(l)
		if err != nil || !marked {
			return
		}
		s.testMu.Lock()
		before, _ := filepath.Glob(filepath.Join(l.Lesson(), "zz_generated*"))
		out, err := diegen(l)
		after, _ := filepath.Glob(filepath.Join(l.Lesson(), "zz_generated*"))
		s.testMu.Unlock()
		params := map[string]any{"dir": l.Dir, "ok": err == nil}
		if err != nil {
			params["output"] = strings.Split(strings.TrimSpace(string(out)), "\n")
			// code mid-edit that doesn't compile is the editor's to show, not
			// diegen's: its failure is reported when a task is run
			params["compileError"] = failedToCompile(l, out)
		}
		s.send(notification{Method: "generated", Params: params})
		if s.gopls != nil {
			var abs []string
			for _, f := range slices.Compact(slices.Sorted(slices.Values(append(before, after...)))) {
				abs = append(abs, filepath.Join(s.c.Root, f))
			}
			_ = s.gopls.filesChanged(abs)
		}
	})
}

// fragments returns a lesson's fragments, and its imports, as its files
// are now.
func (s *server) fragments(dir string) (any, error) {
	l, err := s.find(dir)
	if err != nil {
		return nil, err
	}
	names, err := learnerFiles(l)
	if err != nil {
		return nil, err
	}
	files, err := readFiles(l.Lesson(), names)
	if err != nil {
		return nil, err
	}
	frags, err := s.fragmentsOf(l, names, files)
	if err != nil {
		// mid-edit: the page keeps the fragments it has
		return nil, nil
	}
	return map[string]any{"fragments": frags, "imports": importSpans(files)}, nil
}

// fragmentsOf returns a lesson's fragments of its files, keeping each
// task's declarations as the lesson started, after its TODO is gone.
func (s *server) fragmentsOf(l lesson, names []string, files map[string][]byte) (map[int]*fragment, error) {
	s.pristineMu.Lock()
	if s.pristine == nil {
		s.pristine = map[string]map[string][]byte{}
	}
	p, ok := s.pristine[l.Dir]
	if !ok {
		p = pristineFiles(l, s.c.State.Base, names)
		if len(p) == 0 {
			p = pristineFiles(l, "HEAD", names)
		}
		s.pristine[l.Dir] = p
	}
	s.pristineMu.Unlock()
	return fragments(l, files, p)
}

func (s *server) test(dir string, taskN int, trace bool, first int) (any, error) {
	l, err := s.find(dir)
	if err != nil {
		return nil, err
	}
	early := func(r *report) {
		s.send(notification{Method: "tested", Params: map[string]any{"dir": dir, "task": first, "report": r}})
	}
	s.testMu.Lock()
	r, err := s.c.testLesson(l, taskN, trace, first, early)
	s.testMu.Unlock()
	if err != nil || !r.Done {
		return r, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return r, s.c.State.markDone(l)
}

func (s *server) solution(dir string, taskN int) (any, error) {
	l, err := s.find(dir)
	if err != nil {
		return nil, err
	}
	names, err := learnerFiles(l)
	if err != nil {
		return nil, err
	}
	files, err := readFiles(l.Lesson(), names)
	if err != nil {
		return nil, err
	}
	// the task's declarations as they are, or, mid-edit, as the lesson
	// started
	frags, err := s.fragmentsOf(l, names, files)
	if err != nil {
		s.pristineMu.Lock()
		files = s.pristine[l.Dir]
		s.pristineMu.Unlock()
		if frags, err = fragments(l, files, nil); err != nil {
			return nil, err
		}
	}
	f := frags[taskN]
	if f == nil {
		return nil, fmt.Errorf("task %d has no code to compare", taskN)
	}
	text, err := solutionText(l, f, files)
	if err != nil {
		return nil, err
	}
	return map[string]string{"solution": text}, nil
}

// watch tells the web view when a file of its lesson changes other than
// through it, such as in another editor.
func (s *server) watch() {
	for range time.Tick(700 * time.Millisecond) {
		s.mu.Lock()
		dir := s.watching
		var changed []map[string]string
		if l, err := s.find(dir); err == nil {
			names, _ := learnerFiles(l)
			for _, n := range names {
				b, err := os.ReadFile(filepath.Join(l.Lesson(), n))
				if err != nil {
					continue
				}
				if known, ok := s.known[n]; !ok || !bytes.Equal([]byte(known), b) {
					s.known[n] = string(b)
					changed = append(changed, map[string]string{"dir": dir, "file": n, "content": string(b)})
				}
			}
		}
		s.mu.Unlock()
		for _, c := range changed {
			s.send(notification{Method: "fileChanged", Params: c})
		}
	}
}

// failedToCompile reports whether diegen failed on the learner's code not
// compiling: whether its output has a parse or type error of the lesson's
// package, rather than only its own errors, such as of a marker.
func failedToCompile(l lesson, out []byte) bool {
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes,
	}, "./"+filepath.ToSlash(l.Lesson()))
	if err != nil {
		return false
	}
	var positions []string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			if (e.Kind == packages.ParseError || e.Kind == packages.TypeError) && e.Pos != "" {
				positions = append(positions, e.Pos+":")
			}
		}
	})
	for line := range strings.SplitSeq(string(out), "\n") {
		for _, pos := range positions {
			if strings.HasPrefix(line, pos) {
				return true
			}
		}
	}
	return false
}
