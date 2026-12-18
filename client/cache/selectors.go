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

package cache

import (
	"slices"

	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/util/sets"
)

// Informers of selectors share a source of the selector each of theirs
// implies, as the server can only list by one: the tightest of the
// requirements they share. It may select objects none of them do, which
// the cache holds, and filters them out of their reads.

// constraint is what a label selector requires of a label's key.
type constraint struct {
	kind   constraintKind
	values sets.Set[string]
}

type constraintKind int

const (
	// in: the key has one of the values
	in constraintKind = iota
	// exists: the key has any value
	exists
	// absent: the key isn't there
	absent
	// notIn: the key, if there, has none of the values
	notIn
)

// constraints returns what a label selector requires of each key it has
// requirements of, approximately, but never requiring less than it does.
func constraints(sel labels.Selector) map[string]constraint {
	out := map[string]constraint{}
	if sel == nil {
		return out
	}
	reqs, _ := sel.Requirements()
	for _, r := range reqs {
		var c constraint
		switch r.Operator() {
		case selection.In, selection.Equals, selection.DoubleEquals:
			c = constraint{in, sets.New(r.Values().UnsortedList()...)}
		case selection.Exists, selection.GreaterThan, selection.LessThan:
			c = constraint{kind: exists}
		case selection.DoesNotExist:
			c = constraint{kind: absent}
		case selection.NotIn, selection.NotEquals:
			c = constraint{notIn, sets.New(r.Values().UnsortedList()...)}
		default:
			continue
		}
		prev, ok := out[r.Key()]
		if !ok {
			out[r.Key()] = c
			continue
		}
		out[r.Key()] = and(prev, c)
	}
	return out
}

// and returns the constraint of two of a key, at least as loose as both.
func and(a, b constraint) constraint {
	switch {
	case a.kind == in && b.kind == in:
		return constraint{in, a.values.Intersection(b.values)}
	case a.kind == in && b.kind == notIn:
		return constraint{in, a.values.Difference(b.values)}
	case b.kind == in && a.kind == notIn:
		return constraint{in, b.values.Difference(a.values)}
	case a.kind == in:
		return a
	case b.kind == in:
		return b
	case a.kind == absent || b.kind == absent:
		return constraint{kind: absent}
	case a.kind == exists || b.kind == exists:
		return constraint{kind: exists}
	}
	return constraint{notIn, a.values.Union(b.values)}
}

// unionLabels returns the tightest label selector each of selectors implies,
// or everything, of no requirements, if any selects everything.
func unionLabels(sels []labels.Selector) labels.Selector {
	if len(sels) == 0 {
		return labels.Everything()
	}
	all := make([]map[string]constraint, len(sels))
	for i, sel := range sels {
		if sel == nil || sel.Empty() {
			return labels.Everything()
		}
		all[i] = constraints(sel)
	}
	out := labels.NewSelector()
	keys := sets.KeySet(all[0])
	for _, cs := range all[1:] {
		keys = keys.Intersection(sets.KeySet(cs))
	}
	for _, key := range sets.List(keys) {
		kinds := sets.New[constraintKind]()
		values := sets.New[string]()
		var excluded sets.Set[string]
		for _, cs := range all {
			c := cs[key]
			kinds.Insert(c.kind)
			switch c.kind {
			case in:
				values = values.Union(c.values)
			case notIn:
				if excluded == nil {
					excluded = c.values.Clone()
				} else {
					excluded = excluded.Intersection(c.values)
				}
			}
		}
		var r *labels.Requirement
		var err error
		switch {
		case kinds.Equal(sets.New(in)):
			r, err = labels.NewRequirement(key, selection.In, sets.List(values))
		case !kinds.Has(absent) && !kinds.Has(notIn):
			r, err = labels.NewRequirement(key, selection.Exists, nil)
		case kinds.Equal(sets.New(absent)):
			r, err = labels.NewRequirement(key, selection.DoesNotExist, nil)
		case kinds.Equal(sets.New(notIn)) && excluded.Len() > 0:
			r, err = labels.NewRequirement(key, selection.NotIn, sets.List(excluded))
		default:
			continue
		}
		if err == nil {
			out = out.Add(*r)
		}
	}
	return out
}

// impliesLabels reports whether every object a label selector selects is
// selected by another.
func impliesLabels(read, source labels.Selector) bool {
	if source == nil || source.Empty() {
		return true
	}
	have := constraints(read)
	reqs, _ := source.Requirements()
	for _, r := range reqs {
		c, ok := have[r.Key()]
		values := sets.New(r.Values().UnsortedList()...)
		switch r.Operator() {
		case selection.In, selection.Equals, selection.DoubleEquals:
			if !ok || c.kind != in || !values.IsSuperset(c.values) {
				return false
			}
		case selection.Exists:
			if !ok || (c.kind != in && c.kind != exists) {
				return false
			}
		case selection.DoesNotExist:
			if !ok || c.kind != absent {
				return false
			}
		case selection.NotIn, selection.NotEquals:
			if !ok {
				return false
			}
			switch c.kind {
			case in:
				if c.values.HasAny(values.UnsortedList()...) {
					return false
				}
			case notIn:
				if !c.values.IsSuperset(values) {
					return false
				}
			case exists:
				return false
			}
		default:
			return false
		}
	}
	return true
}

// unionFields returns the tightest field selector each of selectors
// implies: of the requirements each has of a field, of the same value, or
// none of the values each excludes.
func unionFields(sels []fields.Selector) fields.Selector {
	if len(sels) == 0 {
		return fields.Everything()
	}
	for _, sel := range sels {
		if sel == nil || sel.Empty() {
			return fields.Everything()
		}
	}
	var out []fields.Selector
	for _, r := range sels[0].Requirements() {
		kept := true
		for _, sel := range sels[1:] {
			if !slices.ContainsFunc(sel.Requirements(), func(o fields.Requirement) bool {
				return o.Field == r.Field && sameOp(o.Operator, r.Operator) && o.Value == r.Value
			}) {
				kept = false
				break
			}
		}
		if !kept {
			continue
		}
		if r.Operator == selection.NotEquals {
			out = append(out, fields.OneTermNotEqualSelector(r.Field, r.Value))
		} else {
			out = append(out, fields.OneTermEqualSelector(r.Field, r.Value))
		}
	}
	if len(out) == 0 {
		return fields.Everything()
	}
	return fields.AndSelectors(out...)
}

func sameOp(a, b selection.Operator) bool {
	norm := func(o selection.Operator) selection.Operator {
		if o == selection.DoubleEquals {
			return selection.Equals
		}
		return o
	}
	return norm(a) == norm(b)
}

// impliesFields reports whether every object a field selector selects is
// selected by another.
func impliesFields(read, source fields.Selector) bool {
	if source == nil || source.Empty() {
		return true
	}
	var have []fields.Requirement
	if read != nil {
		have = read.Requirements()
	}
	for _, r := range source.Requirements() {
		ok := slices.ContainsFunc(have, func(o fields.Requirement) bool {
			if o.Field != r.Field {
				return false
			}
			if sameOp(o.Operator, r.Operator) && o.Value == r.Value {
				return true
			}
			// a field of one value hasn't another
			return r.Operator == selection.NotEquals && sameOp(o.Operator, selection.Equals) && o.Value != r.Value
		})
		if !ok {
			return false
		}
	}
	return true
}
