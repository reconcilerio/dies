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

package refs

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"

	"k8s.io/apimachinery/pkg/util/strategicpatch"
)

// strategicPatch returns the strategic merge patch from before to after,
// objects of a Go type in their generic JSON form, which it may change.
//
// Such a patch finds a list's elements by its merge key, so it can't say what
// becomes of elements that share one, as two env of one name do, or two ports
// of one number and other protocols, whose merge key is the number alone: the
// patch made of them removes or moves what it shouldn't. So a list that
// changes, and that has a merge key twice, is replaced whole.
func strategicPatch(t reflect.Type, before, after map[string]any) ([]byte, error) {
	schema, err := strategicpatch.NewPatchMetaFromStruct(reflect.New(t).Interface())
	if err != nil {
		return nil, err
	}
	var whole []replacedList
	takeRepeated(schema, before, after, nil, &whole)
	a, err := json.Marshal(before)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(after)
	if err != nil {
		return nil, err
	}
	patch, err := strategicpatch.CreateTwoWayMergePatchUsingLookupPatchMeta(a, b, schema)
	if err != nil || len(whole) == 0 {
		return patch, err
	}
	dec := json.NewDecoder(bytes.NewReader(patch))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, err
	}
	for _, l := range whole {
		l.addTo(obj)
	}
	return json.Marshal(obj)
}

// replacedList is a list that a patch replaces, and where it is.
type replacedList struct {
	at    []patchStep
	items []any
}

// patchStep is a field of an object, or an element of the list that a field
// is, by its merge key.
type patchStep struct {
	field    string
	mergeKey string
	key      any
}

// takeRepeated takes the lists that change, and that have a merge key twice,
// out of both objects, which are at a path within those of the schema.
func takeRepeated(schema strategicpatch.LookupPatchMeta, before, after map[string]any, at []patchStep, out *[]replacedList) {
	for field, bv := range after {
		step := patchStep{field: field}
		switch av := before[field].(type) {
		case map[string]any:
			if bm, ok := bv.(map[string]any); ok {
				takeRepeated(schema, av, bm, append(at, step), out)
			}
		case []any:
			bl, ok := bv.([]any)
			if !ok || !objects(av) || !objects(bl) || reflect.DeepEqual(av, bl) {
				continue
			}
			step.mergeKey = mergeKeyOf(schema, append(at, step))
			if step.mergeKey == "" {
				continue
			}
			was, unique := byMergeKey(av, step.mergeKey)
			_, stillUnique := byMergeKey(bl, step.mergeKey)
			if !unique || !stillUnique {
				*out = append(*out, replacedList{at: slices.Clone(append(at, step)), items: bl})
				delete(before, field)
				delete(after, field)
				continue
			}
			for _, e := range bl {
				m := e.(map[string]any)
				if old, ok := was[m[step.mergeKey]]; ok {
					step.key = m[step.mergeKey]
					takeRepeated(schema, old, m, append(at, step), out)
				}
			}
		}
	}
}

// objects reports whether a list is of objects, and has some.
func objects(l []any) bool {
	for _, e := range l {
		if _, ok := e.(map[string]any); !ok {
			return false
		}
	}
	return len(l) > 0
}

// mergeKeyOf returns the merge key of the list at a path, or "" if a patch
// replaces it, or something it is in, whole.
func mergeKeyOf(schema strategicpatch.LookupPatchMeta, at []patchStep) string {
	for i, s := range at {
		var meta strategicpatch.PatchMeta
		var err error
		last := i == len(at)-1
		if last || s.mergeKey != "" {
			schema, meta, err = schema.LookupPatchMetadataForSlice(s.field)
		} else {
			schema, meta, err = schema.LookupPatchMetadataForStruct(s.field)
		}
		switch {
		case err != nil, slices.Contains(meta.GetPatchStrategies(), "replace"):
			return ""
		case last && slices.Contains(meta.GetPatchStrategies(), "merge"):
			return meta.GetPatchMergeKey()
		}
	}
	return ""
}

// byMergeKey returns a list's elements by their merge keys, and whether each
// has its own.
func byMergeKey(l []any, key string) (map[any]map[string]any, bool) {
	out := make(map[any]map[string]any, len(l))
	for _, e := range l {
		m := e.(map[string]any)
		k := m[key]
		if _, ok := out[k]; ok {
			return nil, false
		}
		out[k] = m
	}
	return out, true
}

// addTo adds the list to a patch, within the objects and elements that it is
// in.
func (l replacedList) addTo(patch map[string]any) {
	last := l.at[len(l.at)-1]
	for _, s := range l.at[:len(l.at)-1] {
		patch = s.within(patch)
	}
	patch[last.field] = append([]any{map[string]any{"$patch": "replace"}}, l.items...)
	if kept, ok := patch["$retainKeys"].([]any); ok && !slices.Contains(kept, any(last.field)) {
		patch["$retainKeys"] = append(kept, last.field)
	}
}

// within returns a patch's object, or list element, at a step, adding it if
// the patch doesn't have it.
func (s patchStep) within(patch map[string]any) map[string]any {
	if s.key == nil {
		m, _ := patch[s.field].(map[string]any)
		if m == nil {
			m = map[string]any{}
			patch[s.field] = m
		}
		return m
	}
	l, _ := patch[s.field].([]any)
	for _, e := range l {
		if m, ok := e.(map[string]any); ok && reflect.DeepEqual(m[s.mergeKey], s.key) {
			return m
		}
	}
	m := map[string]any{s.mergeKey: s.key}
	patch[s.field] = slices.Insert(l, s.position(patch, l), any(m))
	return m
}

// position returns where a new element goes in a patch's list, which the
// server refuses if it isn't in the order the patch says of the elements, if
// it says one.
func (s patchStep) position(patch map[string]any, l []any) int {
	order, _ := patch["$setElementOrder/"+s.field].([]any)
	at := func(key any) int {
		return slices.IndexFunc(order, func(e any) bool {
			m, _ := e.(map[string]any)
			return reflect.DeepEqual(m[s.mergeKey], key)
		})
	}
	mine := at(s.key)
	for i, e := range l {
		if m, _ := e.(map[string]any); at(m[s.mergeKey]) > mine {
			return i
		}
	}
	return len(l)
}
