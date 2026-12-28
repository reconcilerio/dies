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

package base_test

import (
	"encoding/json"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	dienetworkingv1 "reconciler.io/dies/apis/v2/networking/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// These are of fields a die's Go type doesn't have, as of a newer API: "f" at
// each level, a number for each place.

const futurePod = `{
	"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "f": 1,
	"spec": {"f": 2,
		"containers": [{"name": "app", "image": "app:1", "tty": false, "f": 3}],
		"tolerations": [
			{"key": "a", "operator": "Exists", "f": 4},
			{"key": "b", "value": "", "f": 5},
			{"key": "c", "f": 6}
		]
	}
}`

const futureIngress = `{
	"apiVersion": "networking.k8s.io/v1", "kind": "Ingress", "metadata": {"name": "web"},
	"spec": {"rules": [
		{"host": "a", "f": 1, "http": {"f": 2, "paths": [
			{"path": "/x", "pathType": "Exact", "backend": {"service": {"name": "x", "f": 3}}, "f": 4},
			{"path": "/y", "pathType": "Exact", "backend": {"service": {"name": "y"}}, "f": 5}
		]}},
		{"host": "b", "f": 6}
	]}
}`

func futureDie(t *testing.T) *diecorev1.PodDieMut {
	t.Helper()
	d := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, json.Unmarshal([]byte(futurePod), d))
	return d
}

func futureIngressDie(t *testing.T) *dienetworkingv1.IngressDieMut {
	t.Helper()
	d := dienetworkingv1.IngressDieBlank.DieMutable()
	dietesting.NoError(t, json.Unmarshal([]byte(futureIngress), d))
	return d
}

// futures is every f of a die, by its path, and what the paths' values with an
// f are named.
func futures(t *testing.T, d die.Die) string {
	t.Helper()
	b, err := die.ReleaseJSON(d)
	dietesting.NoError(t, err)
	out := map[string]any{}
	var walk func(p string, v any)
	walk = func(p string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, e := range v {
				if k == "f" {
					out[p] = e
					continue
				}
				walk(p+"."+k, e)
			}
		case []any:
			for i, e := range v {
				id := fmt.Sprint(i)
				if m, ok := e.(map[string]any); ok {
					for _, k := range []string{"name", "key", "host", "path"} {
						if n, ok := m[k].(string); ok {
							id = n
							break
						}
					}
				}
				walk(p+"["+id+"]", e)
			}
		}
	}
	walk("", generic(t, b))
	return string(must(json.Marshal(out)))
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func assertFutures(t *testing.T, d die.Die, want string) {
	t.Helper()
	if got, want := futures(t, d), string(must(json.Marshal(generic(t, []byte(want))))); got != want {
		t.Errorf("unknown fields\n got %s\nwant %s", got, want)
	}
}

const allPod = `{"": 1, ".spec": 2, ".spec.containers[app]": 3, ".spec.tolerations[a]": 4, ".spec.tolerations[b]": 5, ".spec.tolerations[c]": 6}`

// A change to an atomic list's Go value keeps the unknown fields of its
// elements: of one that's the same wherever it is now, and of one changed.
func TestStampValueKeepsUnknownFields(t *testing.T) {
	for name, tc := range map[string]struct {
		fn   func(p *corev1.Pod)
		want string
	}{
		"changed in place": {func(p *corev1.Pod) { p.Spec.Tolerations[1].Effect = corev1.TaintEffectNoExecute }, `{"a": 4, "b": 5, "c": 6}`},
		"appended": {func(p *corev1.Pod) {
			p.Spec.Tolerations = append(p.Spec.Tolerations, corev1.Toleration{Key: "d"})
		}, `{"a": 4, "b": 5, "c": 6}`},
		"removed": {func(p *corev1.Pod) { p.Spec.Tolerations = p.Spec.Tolerations[1:] }, `{"b": 5, "c": 6}`},
		"removed, and changed": {func(p *corev1.Pod) {
			p.Spec.Tolerations = p.Spec.Tolerations[1:]
			p.Spec.Tolerations[0].Effect = corev1.TaintEffectNoExecute
		}, `{"b": 5, "c": 6}`},
		"reordered": {func(p *corev1.Pod) {
			l := p.Spec.Tolerations
			l[0], l[2] = l[2], l[0]
		}, `{"a": 4, "b": 5, "c": 6}`},
		"replaced": {func(p *corev1.Pod) { p.Spec.Tolerations = []corev1.Toleration{{Key: "z"}} }, `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			d := futureDie(t)
			die.StampValue(d, tc.fn)
			var want map[string]any
			dietesting.NoError(t, json.Unmarshal([]byte(tc.want), &want))
			all := map[string]any{"": 1, ".spec": 2, ".spec.containers[app]": 3}
			for k, v := range want {
				all[".spec.tolerations["+k+"]"] = v
			}
			assertFutures(t, d, string(must(json.Marshal(all))))
		})
	}

	// at any depth, and of an element found by its index
	const all = `{".spec.rules[a]": 1, ".spec.rules[a].http": 2, ".spec.rules[a].http.paths[/x].backend.service": 3, ".spec.rules[a].http.paths[/x]": 4, ".spec.rules[a].http.paths[/y]": 5, ".spec.rules[b]": 6}`
	in := futureIngressDie(t)
	die.StampValue(in, func(i *networkingv1.Ingress) {
		i.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Port.Number = 80
	})
	assertFutures(t, in, all)
	in = futureIngressDie(t)
	die.StampValue(in.Spec().Rules().At(0), func(r *networkingv1.IngressRule) {
		r.HTTP.Paths[0].Backend.Service.Port.Number = 80
	})
	assertFutures(t, in, all)
}

// A list set to Go values keeps the unknown fields of those it had.
func TestSetValuesKeepsUnknownFields(t *testing.T) {
	d := futureDie(t)
	l := d.Spec().Tolerations().Get()
	d.Spec().Tolerations().SetValue(append(l[1:], corev1.Toleration{Key: "d"})...)
	assertFutures(t, d, `{"": 1, ".spec": 2, ".spec.containers[app]": 3, ".spec.tolerations[b]": 5, ".spec.tolerations[c]": 6}`)
}

// Rebasing onto a Go value, which can't have the unknown fields, keeps those
// the die had, of what the value still has.
func TestRebaseKeepsUnknownFields(t *testing.T) {
	d := futureDie(t)
	d.Spec().NodeName().Set("node")
	latest := die.Release(d.DieImmutable())
	latest.Spec.Containers[0].Image = "app:2"
	latest.Spec.Containers = append(latest.Spec.Containers, corev1.Container{Name: "side"})
	latest.Spec.Tolerations = latest.Spec.Tolerations[1:]
	dietesting.NoError(t, die.Rebase(d, latest))
	assertFutures(t, d, `{"": 1, ".spec": 2, ".spec.containers[app]": 3, ".spec.tolerations[b]": 5, ".spec.tolerations[c]": 6}`)
	if got := die.Release(d); got.Spec.NodeName != "node" || got.Spec.Containers[0].Image != "app:2" || len(got.Spec.Containers) != 2 {
		t.Errorf("rebased to %+v", got.Spec)
	}
	// nothing is left of it on nothing
	dietesting.NoError(t, die.Rebase(d, nil))
	assertFutures(t, d, `{}`)
}

// A copy of a die within another is of its unknown fields too.
func TestCopiesOfChildrenKeepUnknownFields(t *testing.T) {
	d := futureDie(t)
	const spec = `{"": 2, ".containers[app]": 3, ".tolerations[a]": 4, ".tolerations[b]": 5, ".tolerations[c]": 6}`
	assertFutures(t, die.DeepCopy(d.Spec()), spec)
	assertFutures(t, d.Spec().DieImmutable(), spec)
	assertFutures(t, d.DieImmutable().Spec().DieMutable(), spec)
	assertFutures(t, d.DieImmutable().Spec().DieStamp(func(s *diecorev1.PodSpecDieMut) { s.NodeName().Set("node") }), spec)
	assertFutures(t, die.DeepCopy(d.Spec().Containers().At("app")), `{"": 3}`)
	assertFutures(t, die.DeepCopy(d.Spec().Tolerations().At(1)), `{"": 5}`)
}

// A replaced value has the unknown fields of what replaces it, as intent, and
// keeps its own.
func TestReplaceCopiesUnknownFields(t *testing.T) {
	const bare = `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "g": 1, "spec": {"g": 2,
		"containers": [{"name": "app", "image": "app:0"}],
		"tolerations": [{"key": "a", "operator": "Exists", "g": 3}, {"key": "z", "g": 4}]
	}}`
	to := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, json.Unmarshal([]byte(bare), to))
	die.Replace(to, futureDie(t))
	assertFutures(t, to, allPod)
	want := generic(t, []byte(futurePod)).(map[string]any)
	want["g"] = 1.0
	// of a container both have, tty is false as it was
	delete(want["spec"].(map[string]any)["containers"].([]any)[0].(map[string]any), "tty")
	want["spec"].(map[string]any)["g"] = 2.0
	want["spec"].(map[string]any)["tolerations"].([]any)[0].(map[string]any)["g"] = 3.0
	got, err := die.ReleaseJSON(to)
	assertJSONEqual(t, got, err, want)

	// it's intent, which the patches send
	patch, err := die.ReleaseMergePatch(to)
	assertJSONEqual(t, patch, err, map[string]any{"f": 1.0, "spec": map[string]any{
		"f": 2.0, "containers": want["spec"].(map[string]any)["containers"], "tolerations": want["spec"].(map[string]any)["tolerations"],
	}})

	// where only the unknown fields differ, too
	to = diecorev1.PodDieBlank.DieMutable()
	die.Feed(to, die.Release(futureDie(t)))
	die.Replace(to.Spec(), futureDie(t).Spec())
	assertFutures(t, to, `{".spec": 2, ".spec.containers[app]": 3, ".spec.tolerations[a]": 4, ".spec.tolerations[b]": 5, ".spec.tolerations[c]": 6}`)
	die.Tare(to)
	assertFutures(t, to, `{".spec": 2, ".spec.containers[app]": 3, ".spec.tolerations[a]": 4, ".spec.tolerations[b]": 5, ".spec.tolerations[c]": 6}`)

	// where there was nothing, of an element by its key and by its index, and
	// of a list
	to = diecorev1.PodDieBlank.DieMutable()
	die.Replace(to.Spec(), futureDie(t).Spec())
	assertFutures(t, to, `{".spec": 2, ".spec.containers[app]": 3, ".spec.tolerations[a]": 4, ".spec.tolerations[b]": 5, ".spec.tolerations[c]": 6}`)
	to = diecorev1.PodDieBlank.DieMutable()
	die.Replace(to.Spec().Containers().At("app"), futureDie(t).Spec().Containers().At("app"))
	to.Spec().Tolerations().SetValue(corev1.Toleration{Key: "x"})
	die.Replace(to.Spec().Tolerations().At(0), futureDie(t).Spec().Tolerations().At(1))
	assertFutures(t, to, `{".spec.containers[app]": 3, ".spec.tolerations[b]": 5}`)
	to.Spec().Tolerations().Replace(futureDie(t).Spec().Tolerations())
	assertFutures(t, to, `{".spec.containers[app]": 3, ".spec.tolerations[a]": 4, ".spec.tolerations[b]": 5, ".spec.tolerations[c]": 6}`)

	// from a Go value's die, which knows of none, its own are kept
	to = futureDie(t)
	from := diecorev1.PodDieBlank.DieMutable()
	die.Feed(from, die.Release(to))
	from.Spec().Tolerations().At(1).Effect().Set(corev1.TaintEffectNoExecute)
	die.Replace(to, from)
	assertFutures(t, to, allPod)
}

func assertJSONEqual(t *testing.T, got []byte, err error, want any) {
	t.Helper()
	dietesting.NoError(t, err)
	if g, w := string(must(json.Marshal(generic(t, got)))), string(must(json.Marshal(want))); g != w {
		t.Errorf("\n got %s\nwant %s", g, w)
	}
}
