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

package gauge

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"reconciler.io/dies/v2/die"
)

// Observer is an observer of a die, as a step left it.
type Observer struct {
	// Target is the location it observes, and At the location of the die it
	// was registered on, within the die.
	Target string `json:"target"`
	At     string `json:"at"`
	// Calls is how many times it has been called, in all.
	Calls int `json:"calls"`
	// Called is how many times the statement of the step called it, not
	// counting the calls of observers it called: see [observers].
	Called int `json:"called,omitempty"`
	// Running marks a step of a statement of the observer, or of what it
	// called.
	Running bool `json:"running,omitempty"`
	// New marks the step it was first shown at.
	New bool `json:"new,omitempty"`
	// Lines are the lines its target is at in each YAML form of the die,
	// by the form's name, first and last, from 1: absent where the target
	// is.
	Lines map[string][2]int `json:"lines,omitempty"`
}

// seen is what an observer was as a step last showed it.
type seen struct {
	target, at string
	// tracked is the calls owed or credited to steps
	tracked int
	// owed are its calls not yet credited to a step, in the order they
	// were made: see [observers]
	owed []owed
}

// owed are calls of an observer made by the observers running when it was,
// its callers, as the steps it ran show.
type owed struct {
	callers map[int]bool
	calls   int
}

// seenObservers are the observers of each watched die, by its name, as the
// last step showed them.
var seenObservers = map[string][]*seen{}

// observers returns the observers of a watched die, as the step shows
// them, with where each target is in the die's YAML forms.
//
// A call is credited to the step of the statement that made it: the first
// step after it whose running observers are its callers, or fewer of them,
// once its call has returned to the code that called it. Its callers are
// the observers running with it at its steps: none, for a call made by a
// statement of Gauge. An observer without steps of its own is credited to
// the first step after its call at which it isn't running.
func observers(name string, d die.Die, fs map[string]Form) []Observer {
	infos := die.Observers(d)
	if len(infos) == 0 {
		delete(seenObservers, name)
		return nil
	}
	docs := yamlDocs(fs)
	running := map[int]bool{}
	for i, o := range infos {
		if o.Running {
			running[i] = true
		}
	}
	was := seenObservers[name]
	now := make([]*seen, len(infos))
	out := make([]Observer, len(infos))
	for i, o := range infos {
		ob := Observer{Target: o.Target.String(), At: o.At.String(), Calls: o.Calls, Running: o.Running}
		// an observer is the one at its index, as a die's are only added
		// to, if its locations are the same
		sn := &seen{target: ob.Target, at: ob.At, tracked: o.Calls}
		if i < len(was) && was[i].target == ob.Target && was[i].at == ob.At {
			sn = was[i]
		} else {
			ob.New = true
		}
		now[i] = sn
		if o.Running {
			callers := maps.Clone(running)
			delete(callers, i)
			if n := len(sn.owed); n > 0 && maps.Equal(sn.owed[n-1].callers, callers) {
				sn.owed[n-1].calls += o.Calls - sn.tracked
			} else {
				sn.owed = append(sn.owed, owed{callers: callers, calls: o.Calls - sn.tracked})
			}
		} else {
			ob.Called = max(o.Calls-sn.tracked, 0)
			sn.owed = slices.DeleteFunc(sn.owed, func(w owed) bool {
				for r := range running {
					if !w.callers[r] {
						return false
					}
				}
				ob.Called += w.calls
				return true
			})
		}
		sn.tracked = o.Calls
		ob.Lines = targetLines(docs, ob.Target)
		out[i] = ob
	}
	seenObservers[name] = now
	return out
}

// observersAsCalled returns the observers of a watched die as a calling
// step shows them: running as they were as its statement started, from
// running, and, as its calls are yet to return, none called. It doesn't
// change what [observers] credits to the steps that follow.
func observersAsCalled(d die.Die, fs map[string]Form, running map[int]bool) []Observer {
	infos := die.Observers(d)
	if len(infos) == 0 {
		return nil
	}
	docs := yamlDocs(fs)
	out := make([]Observer, len(infos))
	for i, o := range infos {
		out[i] = Observer{Target: o.Target.String(), At: o.At.String(), Calls: o.Calls, Running: running[i], Lines: targetLines(docs, o.Target.String())}
	}
	return out
}

// yamlDocs are a die's value and base, parsed, by their forms' names.
func yamlDocs(fs map[string]Form) map[string]*yaml.Node {
	docs := map[string]*yaml.Node{}
	for _, f := range []string{"value", "base"} {
		var n yaml.Node
		if err := yaml.Unmarshal([]byte(fs[f].Text), &n); err == nil && fs[f].Error == "" {
			docs[f] = &n
		}
	}
	return docs
}

// targetLines are the lines a target is at in each form, by its name.
func targetLines(docs map[string]*yaml.Node, target string) map[string][2]int {
	var lines map[string][2]int
	for f, doc := range docs {
		if first, last, ok := linesOf(doc, target); ok {
			if lines == nil {
				lines = map[string][2]int{}
			}
			lines[f] = [2]int{first, last}
		}
	}
	return lines
}

// linesOf returns the lines a location is at in a YAML document, first and
// last, as a die's path prints it: such as
// .spec.template.spec.containers[name=app].image, .metadata.labels["app"] or
// .status.conditions[0].
func linesOf(doc *yaml.Node, path string) (int, int, bool) {
	steps, err := parsePath(path)
	if err != nil {
		return 0, 0, false
	}
	n := doc
	if n.Kind == yaml.DocumentNode && len(n.Content) == 1 {
		n = n.Content[0]
	}
	// the key of a mapping's value is where it starts
	start := n
	for _, s := range steps {
		next, key := step(n, s)
		if next == nil {
			return 0, 0, false
		}
		n, start = next, next
		if key != nil {
			start = key
		}
	}
	return start.Line, lastLine(n), true
}

// pathStep is a step of a printed path: a field or map key, an index, or
// the keys of a list map's element.
type pathStep struct {
	name  string
	index int
	keys  [][2]string
}

func parsePath(p string) ([]pathStep, error) {
	var steps []pathStep
	for p != "" && p != "." {
		switch p[0] {
		case '.':
			end := strings.IndexAny(p[1:], ".[")
			if end < 0 {
				end = len(p) - 1
			}
			steps = append(steps, pathStep{name: p[1 : end+1], index: -1})
			p = p[end+1:]
		case '[':
			if strings.HasPrefix(p, `["`) {
				// a quoted map key, which may hold any character
				q, err := strconv.QuotedPrefix(p[1:])
				if err != nil || !strings.HasPrefix(p[1+len(q):], "]") {
					return nil, fmt.Errorf("bad map key in %q", p)
				}
				name, _ := strconv.Unquote(q)
				steps = append(steps, pathStep{name: name, index: -1})
				p = p[1+len(q)+1:]
				continue
			}
			end := strings.IndexByte(p, ']')
			if end < 0 {
				return nil, fmt.Errorf("unclosed [ in %q", p)
			}
			inner := p[1:end]
			if inner == "*" {
				// of every element: the list
				return steps, nil
			}
			p = p[end+1:]
			if i, err := strconv.Atoi(inner); err == nil {
				steps = append(steps, pathStep{index: i})
				continue
			}
			s := pathStep{index: -1}
			for kv := range strings.SplitSeq(inner, ",") {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return nil, fmt.Errorf("bad key %q", kv)
				}
				s.keys = append(s.keys, [2]string{k, v})
			}
			steps = append(steps, s)
		default:
			return nil, fmt.Errorf("bad path %q", p)
		}
	}
	return steps, nil
}

// step returns the node a step selects within a node, and the key node of a
// mapping's value.
func step(n *yaml.Node, s pathStep) (*yaml.Node, *yaml.Node) {
	switch {
	case s.keys != nil:
		if n.Kind != yaml.SequenceNode {
			return nil, nil
		}
	elements:
		for _, e := range n.Content {
			for _, kv := range s.keys {
				if v, _ := step(e, pathStep{name: kv[0], index: -1}); v == nil || v.Value != kv[1] {
					continue elements
				}
			}
			return e, nil
		}
	case s.index >= 0:
		if n.Kind == yaml.SequenceNode && s.index < len(n.Content) {
			return n.Content[s.index], nil
		}
	default:
		if n.Kind != yaml.MappingNode {
			return nil, nil
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == s.name {
				return n.Content[i+1], n.Content[i]
			}
		}
	}
	return nil, nil
}

// lastLine is the last line of a node, its content's included.
func lastLine(n *yaml.Node) int {
	last := n.Line
	for _, c := range n.Content {
		last = max(last, lastLine(c))
	}
	if n.Kind == yaml.ScalarNode && (n.Style == yaml.LiteralStyle || n.Style == yaml.FoldedStyle) {
		last += strings.Count(strings.TrimRight(n.Value, "\n"), "\n") + 1
	}
	return last
}
