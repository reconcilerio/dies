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
	"reflect"
	"slices"
	"strings"
	"testing"

	jsonpatch "gopkg.in/evanphx/json-patch.v4"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
	"k8s.io/client-go/applyconfigurations"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/structured-merge-diff/v7/typed"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/jsonpath"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// a pod as a server holds one that a Go client created: two of its env have
// one name, and each env has a field these types don't
const repeatedEnv = `{
	"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"},
	"spec": {"containers": [{"name": "app", "image": "app:1", "env": [
		{"name": "A", "value": "first", "future": 1},
		{"name": "B", "value": "b", "future": 2},
		{"name": "A", "value": "last", "future": 3},
		{"name": "C", "value": "", "future": 4}
	]}]}
}`

func repeatedPod(t *testing.T) *diecorev1.PodDieMut {
	t.Helper()
	d := diecorev1.PodBlank.DieMutable()
	dietesting.NoError(t, json.Unmarshal([]byte(repeatedEnv), d))
	return d
}

func app(d *diecorev1.PodDieMut) *diecorev1.ContainerDieMut { return d.Spec().Containers().At("app") }

func generic(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	dietesting.NoError(t, json.Unmarshal(b, &v))
	return v
}

// envs is the env as it's encoded, as name=value/future of each.
func envs(t *testing.T, b []byte) string {
	t.Helper()
	var p struct {
		Spec struct {
			Containers []struct {
				Env []map[string]any `json:"env"`
			} `json:"containers"`
		} `json:"spec"`
	}
	dietesting.NoError(t, json.Unmarshal(b, &p))
	var out []string
	for _, e := range p.Spec.Containers[0].Env {
		s := e["name"].(string)
		if v, ok := e["value"].(string); ok {
			s += "=" + v
		}
		if f, ok := e["future"]; ok {
			s += "/" + string('0'+rune(f.(float64)))
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestRepeatedKeysAreHeldAsTheyAre(t *testing.T) {
	d := repeatedPod(t)
	if got, want := generic(t, die.MustReleaseJSON(d)), generic(t, []byte(repeatedEnv)); !reflect.DeepEqual(got, want) {
		t.Errorf("sent back as\n%v, want\n%v", got, want)
	}
	env := app(d).Env()
	if got := env.Keys(); !slices.Equal(got, []string{"A", "B", "C"}) || env.Len() != 3 || len(env.Get()) != 4 {
		t.Errorf("keys %v, len %d, of %d", got, env.Len(), len(env.Get()))
	}
	if got := env.At("A").Value().Get(); got != "last" || !env.Has("A") {
		t.Errorf("A is %q", got)
	}
	if got := die.Values(env.AtEach().Value()); !slices.Equal(got, []string{"last", "b", ""}) {
		t.Errorf("each value %q", got)
	}
	var all []string
	for k, e := range env.All() {
		all = append(all, k+"="+e.Value().Get())
	}
	if !slices.Equal(all, []string{"A=last", "B=b", "C="}) {
		t.Errorf("all %q", all)
	}
	// through copies too
	for name, c := range map[string]*diecorev1.PodDieMut{
		"DeepCopy": die.DeepCopy(d), "Immutable": d.DieImmutable().DieMutable(), "Tare": die.Tare(die.DeepCopy(d)),
	} {
		if got := envs(t, die.MustReleaseJSON(c)); got != "A=first/1 B=b/2 A=last/3 C=/4" {
			t.Errorf("%s: %s", name, got)
		}
	}
	// and a feed from Go
	fed := diecorev1.PodBlank.DieMutable()
	die.Feed(fed, die.Release(d))
	if got := envs(t, die.MustReleaseJSON(fed)); got != "A=first B=b A=last C" {
		t.Errorf("fed %s", got)
	}
}

// Each write, with what the env is encoded as after it, and how every kind of
// patch takes the pod there from what it was.
func TestWritesOfRepeatedKeys(t *testing.T) {
	const as = "A=first/1 B=b/2 A=last/3 C=/4"
	other := diecorev1.PodBlank.DieMutable()
	dietesting.NoError(t, json.Unmarshal([]byte(repeatedEnv), other))
	other.Spec().Containers().At("app").Env().At("B").Value().Set("other")

	for name, tt := range map[string]struct {
		write func(c *diecorev1.ContainerDieMut)
		want  string
		// repeats is set where what's written has a key twice, which an apply
		// can't send
		repeats bool
	}{
		"another field":      {write: func(c *diecorev1.ContainerDieMut) { c.Image().Set("app:2") }, want: as},
		"another key":        {write: func(c *diecorev1.ContainerDieMut) { c.Env().At("B").Value().Set("x") }, want: "A=first/1 B=x/2 A=last/3 C=/4"},
		"a new key":          {write: func(c *diecorev1.ContainerDieMut) { c.Env().At("D").Value().Set("d") }, want: as + " D=d"},
		"removing another":   {write: func(c *diecorev1.ContainerDieMut) { c.Env().Remove("B") }, want: "A=first/1 A=last/3 C=/4"},
		"the key":            {write: func(c *diecorev1.ContainerDieMut) { c.Env().At("A").Value().Set("x") }, want: "A=x/3 B=b/2 C=/4"},
		"the key, as it is":  {write: func(c *diecorev1.ContainerDieMut) { c.Env().At("A").Value().Set("last") }, want: "A=last/3 B=b/2 C=/4"},
		"the key, whole":     {write: func(c *diecorev1.ContainerDieMut) { c.Env().Set(corev1.EnvVar{Name: "A", Value: "last"}) }, want: "A=last/3 B=b/2 C=/4"},
		"removing the key":   {write: func(c *diecorev1.ContainerDieMut) { c.Env().Remove("A") }, want: "B=b/2 C=/4"},
		"clearing the list":  {write: func(c *diecorev1.ContainerDieMut) { c.Env().Clear() }, want: ""},
		"stamping elsewhere": {write: func(c *diecorev1.ContainerDieMut) { die.StampValue(c, func(r *corev1.Container) { r.Image = "x" }) }, want: as},
		"stamping the first": {write: func(c *diecorev1.ContainerDieMut) {
			die.StampValue(c, func(r *corev1.Container) { r.Env[0].Value = "x" })
		}, want: "A=x/1 B=b/2 A=last/3 C=/4", repeats: true},
		"stamping one out": {write: func(c *diecorev1.ContainerDieMut) {
			die.StampValue(c, func(r *corev1.Container) { r.Env = slices.Delete(r.Env, 0, 1) })
		}, want: "B=b/2 A=last/3 C=/4"},
		"replacing the list":  {write: func(c *diecorev1.ContainerDieMut) { c.Env().Replace(app(other).Env()) }, want: "A=first/1 B=other/2 A=last/3 C=/4"},
		"by index, a field":   {write: func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).At(0).Value().Set("x") }, want: "A=x/1 B=b/2 A=last/3 C=/4", repeats: true},
		"by index, removing":  {write: func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).Remove(0) }, want: "B=b/2 A=last/3 C=/4"},
		"by index, renaming":  {write: func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).At(0).Name().Set("Z") }, want: "Z=first/1 B=b/2 A=last/3 C=/4"},
		"by index, appending": {write: func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).AppendValue(corev1.EnvVar{Name: "D"}) }, want: as + " D", repeats: true},
		"by index, reordering": {write: func(c *diecorev1.ContainerDieMut) {
			l := die.AtomicListMutOf(c.Env())
			l.Set(l.At(3), l.At(2), l.At(1))
		}, want: "C=/4 A=last/3 B=b/2"},
		"by index, replacing": {write: func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).Replace(app(other).Env()) }, want: "A=first/1 B=other/2 A=last/3 C=/4", repeats: true},
	} {
		t.Run(name, func(t *testing.T) {
			d := repeatedPod(t)
			tt.write(app(d))
			after := die.MustReleaseJSON(d)
			if got := envs(t, after); got != tt.want {
				t.Errorf("env %s, want %s", got, tt.want)
			}
			if got := die.MustReleaseJSON(die.Tare(die.DeepCopy(d))); !reflect.DeepEqual(generic(t, got), generic(t, after)) {
				t.Errorf("tared, it is\n%s, want\n%s", got, after)
			}
			// without the unknown fields, which merge patches of a list drop
			want := generic(t, mustJSON(t, die.Release(d)))
			base := repeatedPod(t)

			merged, err := jsonpatch.MergePatch(mustJSON(t, die.Release(base)), die.MustReleaseMergePatch(d))
			dietesting.NoError(t, err)
			if got := typedJSON(t, merged); !reflect.DeepEqual(got, want) {
				t.Errorf("merge patch %s gives\n%v, want\n%v", die.MustReleaseMergePatch(d), got, want)
			}
			strategic, err := strategicpatch.StrategicMergePatch(mustJSON(t, die.Release(base)), die.MustReleaseStrategicMergePatch(d), &corev1.Pod{})
			dietesting.NoError(t, err)
			// of a list that's sent, the server puts the elements that share a
			// key together
			if got := typedJSON(t, strategic); !reflect.DeepEqual(got, want) && !reflect.DeepEqual(got, grouped(t, d)) {
				t.Errorf("strategic patch %s gives\n%v, want\n%v", die.MustReleaseStrategicMergePatch(d), got, want)
			}
			patch, err := die.ReleaseApplyPatch(d)
			if tt.repeats {
				if err == nil || !strings.Contains(err.Error(), "has more than one element [name=A], which an apply can't send") {
					t.Errorf("an apply of a repeated key: %v", err)
				}
				return
			}
			dietesting.NoError(t, err)
			if strings.Contains(name, "removing") || strings.Contains(name, "clearing") || strings.Contains(name, "renaming") || strings.Contains(name, "reordering") || strings.Contains(name, "stamping one") {
				// an apply can't remove or move what another manager owns
				return
			}
			if got := serverApplied(t, die.Release(base), patch); !reflect.DeepEqual(got, want) {
				t.Errorf("apply %s gives\n%v, want\n%v", patch, got, want)
			}
		})
	}
}

// grouped is a pod with each env after the others of its name.
func grouped(t *testing.T, d *diecorev1.PodDieMut) any {
	p := die.Release(d)
	env := &p.Spec.Containers[0].Env
	first := map[string]int{}
	for i, e := range *env {
		if _, ok := first[e.Name]; !ok {
			first[e.Name] = i
		}
	}
	slices.SortStableFunc(*env, func(a, b corev1.EnvVar) int { return first[a.Name] - first[b.Name] })
	return generic(t, mustJSON(t, p))
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	dietesting.NoError(t, err)
	return b
}

func typedJSON(t *testing.T, b []byte) any {
	t.Helper()
	var p corev1.Pod
	dietesting.NoError(t, json.Unmarshal(b, &p))
	return generic(t, mustJSON(t, p))
}

// serverApplied merges an apply patch into a live pod as the server does.
func serverApplied(t *testing.T, live *corev1.Pod, patch []byte) any {
	t.Helper()
	c := applyconfigurations.NewTypeConverter(scheme.Scheme)
	lv, err := c.ObjectToTyped(live, typed.AllowDuplicates)
	dietesting.NoError(t, err)
	var p corev1.Pod
	dietesting.NoError(t, json.Unmarshal(patch, &p))
	pv, err := c.ObjectToTyped(&p)
	dietesting.NoError(t, err)
	m, err := lv.Merge(pv)
	dietesting.NoError(t, err)
	return typedJSON(t, mustJSON(t, m.AsValue().Unstructured()))
}

// What code writes may not repeat a key, or repeat one more.
func TestWritesMayNotRepeatKeys(t *testing.T) {
	twice := []corev1.EnvVar{{Name: "B"}, {Name: "B"}}
	for name, write := range map[string]func(c *diecorev1.ContainerDieMut){
		"stamping": func(c *diecorev1.ContainerDieMut) { die.StampValue(c, func(r *corev1.Container) { r.Env = twice }) },
		"stamping one more": func(c *diecorev1.ContainerDieMut) {
			die.StampValue(c, func(r *corev1.Container) { r.Env = append(r.Env, r.Env[0]) })
		},
		"renaming":                func(c *diecorev1.ContainerDieMut) { c.Env().At("B").Name().Set("C") },
		"by index, renaming":      func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).At(1).Name().Set("C") },
		"by index, appending":     func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).AppendValue(corev1.EnvVar{Name: "B"}) },
		"by index, appending die": func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).Append(c.Env().At("B")) },
		"by index, setting":       func(c *diecorev1.ContainerDieMut) { die.AtomicListMutOf(c.Env()).SetValue(twice...) },
	} {
		d := repeatedPod(t)
		assertDuplicatePanics(t, name, func() { write(app(d)) })
		if got := envs(t, die.MustReleaseJSON(d)); got != "A=first/1 B=b/2 A=last/3 C=/4" {
			t.Errorf("%s: a refused write changed the die: %s", name, got)
		}
	}
}

func TestAtomicListOf(t *testing.T) {
	d := repeatedPod(t)
	var got []string
	for i, e := range die.AtomicListOf(d.DieImmutable().Spec().Containers().At("app").Env()).All() {
		got = append(got, string('0'+rune(i))+e.Name().Get()+"="+e.Value().Get()+" "+e.DiePath().String())
	}
	if want := []string{
		"0A=first .spec.containers[name=app].env[0]", "1B=b .spec.containers[name=app].env[1]",
		"2A=last .spec.containers[name=app].env[2]", "3C= .spec.containers[name=app].env[3]",
	}; !slices.Equal(got, want) {
		t.Errorf("all %q", got)
	}
	env := die.AtomicListMutOf(app(d).Env())
	var _ die.ListMut[corev1.EnvVar, *diecorev1.EnvVarDieMut] = env
	if n := env.Len(); n != 4 {
		t.Errorf("len %d", n)
	}
	// what JSONPath finds is each, exactly
	at, err := jsonpath.Find(d, `$.spec.containers[0].env[?(@.name=="A")].value`)
	dietesting.NoError(t, err)
	if len(at) != 2 || at[0].String() != ".spec.containers[name=app].env[0].value" {
		t.Errorf("found %v", at)
	}
	// it observes as the list
	var seen int
	app(d).Env().DieObserve(func(*diecorev1.EnvVarListMapMut, die.Change[*diecorev1.EnvVarListMap]) { seen++ })
	env.Remove(0)
	env.SetValue(env.Get()...)
	if seen != 1 {
		t.Errorf("observed %d changes, want 1", seen)
	}
	env.Empty()
	if !env.Has() || env.Len() != 0 {
		t.Errorf("emptied, it has %d", env.Len())
	}
	env.Append(app(repeatedPod(t)).Env().At("A"))
	if got := envs(t, die.MustReleaseJSON(d)); got != "A=last/3" {
		t.Errorf("appended %s", got)
	}
}
