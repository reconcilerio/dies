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

package core

import (
	"reflect"
)

// Match is a location that a path through every element of a list map, or
// every entry of a map, matches,
// such as .containers[name=app].image of .containers[*].image, with the value
// there.
type Match struct {
	// elems are the steps of the elements the path passes through, in place
	// of its steps of every element, and id what identifies them
	elems []Step
	id    string
	value any
	has   bool
}

// of returns the match's location, of the path it matches.
func (m Match) of(p Path) Path {
	out := append(Path{}, p...)
	n := 0
	for i := range out {
		if out[i].kind == stepEach {
			out[i] = m.elems[n]
			n++
		}
	}
	return out
}

// Locations returns the locations of the holder that p matches, one of each
// element there is, in the order of their lists: p itself, if it isn't of
// every element. A location may be absent within its element.
func (h *Holder) Locations(p Path) ([]Path, error) {
	k := p.each()
	if k < 0 {
		return []Path{p}, nil
	}
	steps, _, err := h.each(p[:k], p[k])
	if err != nil {
		return nil, err
	}
	var out []Path
	for _, s := range steps {
		in, err := h.Locations(p[:k].child(s).join(p[k+1:]))
		if err != nil {
			return nil, err
		}
		out = append(out, in...)
	}
	return out, nil
}

// Values returns the values present at the locations that p matches, each a
// t, as a slice of them.
func (h *Holder) Values(p Path, t reflect.Type) (reflect.Value, error) {
	ms, err := h.Matches(p)
	if err != nil {
		return reflect.Value{}, err
	}
	out := reflect.MakeSlice(reflect.SliceOf(t), 0, len(ms))
	for _, m := range ms {
		if !m.has {
			continue
		}
		v, ok, err := asType(reflect.ValueOf(m.value), t)
		if err != nil {
			return reflect.Value{}, Errorf("die: reading %s: %w", m.of(p), err)
		}
		if ok {
			out = reflect.Append(out, v)
		}
	}
	return out, nil
}

// Matches returns the locations of the holder that p matches, in the order of
// their lists.
func (h *Holder) Matches(p Path) ([]Match, error) {
	p, _ = p.flat()
	return h.matches(nil, p, nil, "", nil)
}

// matches appends to out the locations that p matches, within the elements
// passed through already.
func (h *Holder) matches(at, p Path, elems []Step, id string, out []Match) ([]Match, error) {
	k := p.each()
	if k < 0 {
		full := at.join(p)
		v, err := h.ValueAt(full)
		if err != nil {
			return nil, err
		}
		has, err := h.Has(full)
		return append(out, Match{elems: elems, id: id, value: v.Interface(), has: has}), err
	}
	lp, rest := at.join(p[:k]), p[k+1:]
	steps, values, err := h.each(lp, p[k])
	if err != nil {
		return nil, err
	}
	var within func(s Step) (*Holder, error)
	if len(rest) > 0 {
		if within, err = h.elements(lp); err != nil {
			return nil, err
		}
	}
	for i, s := range steps {
		in, id := append(elems[:len(elems):len(elems)], s), id+s.id()+"\x00"
		if len(rest) == 0 {
			out = append(out, Match{elems: in, id: id, value: values[i].Interface(), has: true})
			continue
		}
		if within == nil {
			out, err = h.matches(lp.child(s), rest, in, id, out)
		} else if e, eerr := within(s); eerr != nil {
			err = eerr
		} else {
			out, err = e.matches(nil, rest, in, id, out)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// each returns the steps, and copies of the values, of what a step of every
// element or entry matches at p: a list map's elements, in order, or a map's
// entries, by key.
func (h *Holder) each(p Path, every Step) ([]Step, []reflect.Value, error) {
	if every.elem != nil {
		l, err := h.list(p)
		if err != nil || !l.IsValid() {
			return nil, nil, err
		}
		// a key the list repeats is one element, that which it reads
		unique := uniqueOf(l, every)
		n := l.Len()
		if unique != nil {
			n = len(unique)
		}
		steps, values := make([]Step, n), make([]reflect.Value, n)
		for i := range steps {
			values[i] = l.Index(i)
			if unique != nil {
				values[i] = l.Index(unique[i])
			}
			steps[i] = KeyStepOf(every.elem, every.keys, values[i])
		}
		return steps, values, nil
	}
	m, err := h.ValueAt(p)
	if err != nil {
		return nil, nil, err
	}
	keys := sortedKeys(m)
	steps, values := make([]Step, len(keys)), make([]reflect.Value, len(keys))
	for i, k := range keys {
		steps[i], values[i] = MapKeyStep(k.String()), m.MapIndex(k)
	}
	return steps, values, nil
}

// uniqueOf is [UniqueElems] of the elements that a step of every element
// matches.
func uniqueOf(l reflect.Value, every Step) []int {
	if l.Type().Elem().Kind() == reflect.Interface {
		return nil
	}
	return UniqueElems(l, every.keys)
}

// elements returns a function that returns a holder of an element of the list
// at p alone, with its intent, so that what is within it is read without
// reading the list again. It returns nil for a list whose elements aren't the
// holder's own: a jig's, or one within a list without keys.
func (h *Holder) elements(p Path) (func(s Step) (*Holder, error), error) {
	if h.View != nil || p.indexed() >= 0 {
		return nil, nil
	}
	src, err := h.below(p)
	if err != nil {
		return nil, err
	}
	n, w := h.at(p)
	w = n.wire(w)
	return func(s Step) (*Holder, error) {
		e, err := n.down(src, s)
		return &Holder{Base: e, Ov: n.kid(s), Wire: n.downWire(w, s)}, err
	}, nil
}

// changedMatches returns the matches that differ: those changed or added, in the
// order they are, then those removed, in the order they were. A location with
// no value is the same as one whose element is missing.
func changedMatches(before, after []Match) []Match {
	was := make(map[string]int, len(before))
	for i, m := range before {
		was[m.id] = i
	}
	var out []Match
	for _, m := range after {
		i, ok := was[m.id]
		delete(was, m.id)
		if ok && before[i].has == m.has && reflect.DeepEqual(before[i].value, m.value) || !ok && !m.has {
			continue
		}
		out = append(out, m)
	}
	for _, m := range before {
		if _, removed := was[m.id]; removed && m.has {
			out = append(out, m)
		}
	}
	return out
}
