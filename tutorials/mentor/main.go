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

// Command mentor runs the dies tutorials: it lists the lessons and your
// progress, checks your work on a lesson, and reveals hints and solutions.
//
//	go run ./mentor            your progress, and the lesson to do next
//	go run ./mentor test [n]   check lesson n, or the next lesson
//
// Run it from the tutorials directory, or anywhere in the repository. In the
// tutorials' Codespace, mentor is an alias of it.
package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

const usage = `mentor runs the dies tutorials: an apprenticeship in the tool and die shop,
from the first blank to jigs and observers, one lesson at a time.

  mentor                      your progress, and the lesson to do next
  mentor list                 every lesson, and your progress
  mentor test [lesson]        check your work on a lesson (the next, by default)
  mentor watch [lesson]       check it again each time you save
  mentor hint [lesson] [task] reveal a task's next hint: by default, the
                              first task whose tests fail
  mentor solution [lesson]    show how the solution differs from your code
  mentor solution --apply [lesson]
                              replace your code with the solution, keeping yours
                              in .progress/backup
  mentor reset [lesson]       start a lesson over, keeping your code in
                              .progress/backup

A lesson is its number, such as 3, or its name, such as handles.

Gauges:
  mentor gauge new <name> [--from <gauge>]
                              make a gauge, gauges/<name>: a Gauge function
                              that makes dies, of values it reads, and changes
                              them, to step through in VS Code; --from copies
                              another gauge, such as owntypes, of dies of its
                              own types

In VS Code:
  mentor vscode               install the tutorials' VS Code extension, which
                              shows each lesson as a page, with an editor of
                              each task, and opens it
  mentor serve --stdio        serve that page to the extension, which runs it

For maintainers:
  mentor verify [--skip-stubs]
                              every solution passes, and generates its lesson's
                              stub, which fails through the tests' feedback;
                              --skip-stubs leaves the lessons' own files, which a
                              learner's fork has their work in, alone
  mentor sync [--check] [--skip-stubs]
                              copy each lesson's tests to its solution, and
                              generate each lesson's stub from its solution
  mentor warm                 compile what the lessons need, ahead of time
`

func main() {
	args := os.Args[1:]
	cmd := "status"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Print(usage)
		return
	}
	c, err := openCourse()
	if err != nil {
		fail(err)
	}
	switch cmd {
	case "status":
		err = c.status()
	case "list":
		err = c.list()
	case "test":
		var passed bool
		if passed, err = c.test(args); err == nil && !passed {
			err = errQuiet
		}
	case "watch":
		err = c.watch(args)
	case "hint":
		err = c.hint(args)
	case "solution":
		err = c.solution(args)
	case "reset":
		err = c.reset(args)
	case "gauge":
		if len(args) == 0 || args[0] != "new" {
			fmt.Fprintf(os.Stderr, "mentor: usage: mentor gauge new <name> [--from <gauge>]\n")
			os.Exit(2)
		}
		err = c.newGauge(args[1:])
	case "serve":
		err = c.serve(args)
	case "vscode":
		err = c.vscode(args)
	case "verify":
		err = c.verify(slices.Contains(args, "--skip-stubs"))
	case "sync":
		err = c.sync(slices.Contains(args, "--check"), slices.Contains(args, "--skip-stubs"))
	case "warm":
		err = c.warm()
	default:
		fmt.Fprintf(os.Stderr, "mentor: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	if err != errQuiet {
		fmt.Fprintf(os.Stderr, "mentor: %v\n", err)
	}
	os.Exit(1)
}

// errQuiet fails a command that has already said why.
var errQuiet = fmt.Errorf("failed")

// color is whether to color the output: on a terminal, unless NO_COLOR.
var color = func() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}()

func paint(code, s string) string {
	if !color {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func green(s string) string  { return paint("32", s) }
func red(s string) string    { return paint("31", s) }
func yellow(s string) string { return paint("33", s) }
func bold(s string) string   { return paint("1", s) }
func dim(s string) string    { return paint("2", s) }

func indent(lines []string, prefix string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(prefix)
		b.WriteString(l)
		b.WriteString("\n")
	}
	return b.String()
}
