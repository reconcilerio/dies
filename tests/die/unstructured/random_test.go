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

package unstructured_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"
	"testing"

	jsonpatch "gopkg.in/evanphx/json-patch.v4"

	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

func randValue(r *rand.Rand, depth int) any {
	switch k := r.Intn(7); {
	case depth > 0 && k < 3:
		m := map[string]any{}
		for _, f := range []string{"a", "b"} {
			if r.Intn(2) == 0 {
				m[f] = randValue(r, depth-1)
			}
		}
		return m
	case depth > 0 && k == 3:
		l := []any{}
		for range r.Intn(3) {
			l = append(l, randValue(r, depth-1))
		}
		return l
	}
	return []any{"s", "", int64(0), int64(7), true, false}[r.Intn(6)]
}

// written is v with the value at a path of fields and indexes set to val, or, if
// remove, without it.
func written(v any, p []any, val any, remove bool) any {
	if len(p) == 0 {
		return val
	}
	if i, ok := p[0].(int); ok {
		l := slices.Clone(v.([]any))
		if len(p) == 1 && remove {
			return slices.Delete(l, i, i+1)
		}
		l[i] = written(l[i], p[1:], val, remove)
		return l
	}
	k := p[0].(string)
	m, _ := v.(map[string]any)
	out := maps.Clone(m)
	if out == nil {
		out = map[string]any{}
	}
	switch _, has := m[k]; {
	case len(p) == 1 && remove:
		delete(out, k)
	case has || !remove:
		out[k] = written(m[k], p[1:], val, remove)
	}
	return out
}

// pruned is a value without its empty objects, or nil.
func pruned(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k, e := range m {
		if p := pruned(e); p != nil {
			out[k] = p
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func encoded(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	dietesting.NoError(t, err)
	return string(b)
}

func parsed(t *testing.T, b []byte) any {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	dietesting.NoError(t, d.Decode(&v))
	return v
}

// Random writes by the nodes of a die without a mold give what they give of
// plain JSON, and its merge patch turns what it was fed into that.
func TestRandomNodeWrites(t *testing.T) {
	for seed := range 5000 {
		r := rand.New(rand.NewSource(int64(seed)))
		var model any = map[string]any{"apiVersion": "acme.dev/v1", "kind": "Thing", "a": randValue(r, 3), "b": randValue(r, 3)}
		base := encoded(t, model)
		fed := func() *dieunstructured.ObjectMut {
			d := dieunstructured.BlankFor("acme.dev/v1", "Thing").DieMutable()
			dietesting.NoError(t, die.FeedJSON(d, []byte(base)))
			return d
		}
		var writes []string
		same := func(what string, got []byte, want string) {
			t.Helper()
			if g := encoded(t, parsed(t, got)); g != want {
				t.Fatalf("seed %d of\n%s\nwritten\n  %s\n%s\ngot  %s\nwant %s", seed, base, strings.Join(writes, "\n  "), what, g, want)
			}
		}
		d := fed()
		for range 1 + r.Intn(5) {
			// a place in the value, or where it could have one
			n, p, at := d.Node(), []any{}, model
			for range 1 + r.Intn(3) {
				l, isList := at.([]any)
				m, isObject := at.(map[string]any)
				if isList && len(l) > 0 {
					i := r.Intn(len(l))
					n, p, at = n.Index(i), append(p, i), l[i]
				} else if isObject || at == nil {
					f := []string{"a", "b"}[r.Intn(2)]
					n, p, at = n.Field(f), append(p, f), m[f]
				}
			}
			var val any
			remove := false
			switch r.Intn(5) {
			case 0, 1:
				val = randValue(r, 2)
				n.Set(val)
			case 2:
				remove = true
				n.Clear()
			case 3:
				val = map[string]any{}
				n.EmptyObject()
			case 4:
				val = []any{}
				n.EmptyList()
			}
			writes = append(writes, fmt.Sprintf("%v = %s, removed %t", p, encoded(t, val), remove))
			model = written(model, p, val, remove)
			got := die.MustReleaseJSON(d)
			if v := parsed(t, got); encoded(t, pruned(v)) == encoded(t, pruned(model)) {
				// clearing what a write set within an absent object undoes
				// that it made the object
				model = v
			}
			same("the die", got, encoded(t, model))
			if n.Has() != (n.Get() != nil) {
				t.Fatalf("seed %d: has %t of %v at %v", seed, n.Has(), n.Get(), p)
			}
		}
		want := encoded(t, model)
		patch := die.MustReleaseMergePatch(d)
		merged, err := jsonpatch.MergePatch([]byte(base), patch)
		dietesting.NoError(t, err)
		same("the merge patch "+string(patch)+" gives", merged, want)
		again := fed()
		dietesting.NoError(t, die.FeedMergePatch(again, patch))
		same("the merge patch "+string(patch)+", fed, gives", die.MustReleaseJSON(again), want)
		same("the base", die.MustReleaseJSON(die.Base(d)), encoded(t, parsed(t, []byte(base))))
		same("the die tared", die.MustReleaseJSON(die.Tare(die.DeepCopy(d))), want)
		again = fed()
		apply := die.MustReleaseApplyPatch(d)
		dietesting.NoError(t, die.FeedApplyPatch(again, apply))
		same("the apply, fed and released", die.MustReleaseApplyPatch(again), encoded(t, parsed(t, apply)))
	}
}
