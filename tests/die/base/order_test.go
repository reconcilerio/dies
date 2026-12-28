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

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/jigs"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

func orderedPod(t *testing.T) *diecorev1.PodDieMut {
	t.Helper()
	d := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(`{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"initContainers": [
		{"name": "a", "image": "a:1", "tty": true, "future": 1}, {"name": "b", "image": "b:1", "future": 2}, {"name": "c", "image": "c:1", "tty": false}]}}`)))
	return d
}

// A list map given in another order than writes by key would leave it in is
// in that order, in the die and in what its patches make, with what is only
// known of its elements from the wire. In the same order, only what differs is
// written.
func TestListMapOrder(t *testing.T) {
	stamp := func(fn func(l []corev1.Container) []corev1.Container) func(d *diecorev1.PodDieMut) {
		return func(d *diecorev1.PodDieMut) {
			die.StampValue(d, func(p *corev1.Pod) { p.Spec.InitContainers = fn(p.Spec.InitContainers) })
		}
	}
	added := corev1.Container{Name: "n", Image: "n:1"}
	for name, tt := range map[string]struct {
		write func(d *diecorev1.PodDieMut)
		want  string // the names, with the future fields
		whole bool   // set whole
	}{
		"swapped": {write: stamp(func(l []corev1.Container) []corev1.Container {
			l[0], l[1] = l[1], l[0]
			return l
		}), want: "b=2 a=1 c", whole: true},
		"swapped, and changed": {write: stamp(func(l []corev1.Container) []corev1.Container {
			l[0], l[1] = l[1], l[0]
			l[1].Image = "a:2"
			return l
		}), want: "b=2 a=1 c", whole: true},
		"added first":    {write: stamp(func(l []corev1.Container) []corev1.Container { return slices.Insert(l, 0, added) }), want: "n a=1 b=2 c", whole: true},
		"added last":     {write: stamp(func(l []corev1.Container) []corev1.Container { return append(l, added) }), want: "a=1 b=2 c n"},
		"removed":        {write: stamp(func(l []corev1.Container) []corev1.Container { return slices.Delete(l, 1, 2) }), want: "a=1 c"},
		"changed":        {write: stamp(func(l []corev1.Container) []corev1.Container { l[1].Image = "b:2"; return l }), want: "a=1 b=2 c"},
		"removed, added": {write: stamp(func(l []corev1.Container) []corev1.Container { return append(slices.Delete(l, 1, 2), added) }), want: "a=1 c n"},
		"replaced from a die": {write: func(d *diecorev1.PodDieMut) {
			d.Spec().InitContainers().Replace(diecorev1.PodSpecDieBlank.DieStamp(func(s *diecorev1.PodSpecDieMut) {
				s.InitContainers().At("c").Image().Set("c:1")
				s.InitContainers().At("a").Image().Set("a:1")
			}).InitContainers())
		}, want: "c a=1", whole: true},
		"put back after it was removed": {write: func(d *diecorev1.PodDieMut) {
			d.Spec().InitContainers().Remove("a")
			stamp(func(l []corev1.Container) []corev1.Container { return append(l, corev1.Container{Name: "a"}) })(d)
		}, want: "b=2 c a", whole: true},
	} {
		t.Run(name, func(t *testing.T) {
			d := orderedPod(t)
			tt.write(d)
			released := die.MustReleaseJSON(d)
			var got []string
			list, _ := generic(t, released).(map[string]any)["spec"].(map[string]any)["initContainers"].([]any)
			for _, e := range list {
				c := e.(map[string]any)
				s := c["name"].(string)
				if f, ok := c["future"]; ok {
					s += "=" + string(mustJSON(t, f))
				}
				got = append(got, s)
			}
			if got := strings.Join(got, " "); got != tt.want {
				t.Errorf("init containers %s, want %s", got, tt.want)
			}
			if whole := strings.Contains(die.Intent(d), "set .spec.initContainers = "); whole != tt.whole {
				t.Errorf("set whole: %t, want %t:\n%s", whole, tt.whole, die.Intent(d))
			}

			want := mustJSON(t, die.Release(d).Spec.InitContainers)
			base := orderedPod(t)
			merged, err := jsonpatch.MergePatch(die.MustReleaseJSON(base), die.MustReleaseMergePatch(d))
			dietesting.NoError(t, err)
			if !reflect.DeepEqual(generic(t, merged), generic(t, released)) {
				t.Errorf("a merge patch gives\n%s, want\n%s", merged, released)
			}
			strategic, err := strategicpatch.StrategicMergePatch(mustJSON(t, die.Release(base)), die.MustReleaseStrategicMergePatch(d), &corev1.Pod{})
			dietesting.NoError(t, err)
			if got := typedJSON(t, strategic).(map[string]any)["spec"].(map[string]any)["initContainers"]; !reflect.DeepEqual(got, generic(t, want)) {
				t.Errorf("a strategic merge patch gives\n%v, want\n%s", got, want)
			}
			if strings.Contains(name, "remove") || strings.Contains(name, "replaced") {
				// an apply can't remove what another manager owns
				return
			}
			applied := serverApplied(t, die.Release(base), die.MustReleaseApplyPatch(d)).(map[string]any)["spec"].(map[string]any)["initContainers"]
			if !reflect.DeepEqual(applied, generic(t, want)) {
				t.Errorf("an apply gives\n%v, want\n%s", applied, want)
			}
		})
	}
}

// A zero value that code assigns is set, in a list whose order it changes too.
func TestReorderedElementsKeepAssignedZeros(t *testing.T) {
	for name, d := range map[string]*diecorev1.PodDieMut{
		"decoded": orderedPod(t),
		"fed":     fedPod(die.Release(orderedPod(t))),
	} {
		die.StampValue(d, func(p *corev1.Pod) {
			l := p.Spec.InitContainers
			l[0].TTY = false
			l[0], l[1] = l[1], l[0]
		})
		if !d.Spec().InitContainers().At("a").TTY().Has() || !strings.Contains(string(die.MustReleaseApplyPatch(d)), `"tty":false`) {
			t.Errorf("%s: the zero value wasn't sent: %s", name, die.MustReleaseApplyPatch(d))
		}
	}
}

func fedPod(p *corev1.Pod) *diecorev1.PodDieMut {
	d := diecorev1.PodDieBlank.DieMutable()
	die.Feed(d, p)
	return d
}

// A list map given through a jig is in the order given, too, where one of its
// elements was removed before: put back by its key, it would be where it was.
func TestListMapOrderThroughJigs(t *testing.T) {
	const pod = `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [{"name": "a"}, {"name": "b"}]}}`
	names := func(d die.Die) string {
		var p corev1.Pod
		dietesting.NoError(t, json.Unmarshal(die.MustReleaseJSON(d), &p))
		var out []string
		for _, c := range p.Spec.Containers {
			out = append(out, c.Name+c.Image)
		}
		return strings.Join(out, " ")
	}
	given := []corev1.Container{{Name: "b"}, {Name: "n"}, {Name: "a", Image: ":2"}}
	held := func(b jigs.Binding, src *diecorev1.PodDieMut) *jigsv1.WorkloadDieMut {
		w, _ := jigs.NewJig(jigsv1.WorkloadDieBlank).MustClamp(diecorev1.PodDieBlank, b).MustHoldMut(src)
		return w
	}
	typed := func() *diecorev1.PodDieMut {
		d := diecorev1.PodDieBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(pod)))
		return d
	}
	for name, hold := range map[string]func() (die.Die, *diecorev1.ContainerDieListMapMut, func()){
		"a binding": func() (die.Die, *diecorev1.ContainerDieListMapMut, func()) {
			d := typed()
			w := held(jigs.Bind(jigsv1.WorkloadDieBlank.Containers(), diecorev1.PodDieBlank.Spec().Containers()), d)
			return d, w.Containers(), func() { die.StampValue(w, func(w *jigsv1.Workload) { w.Containers = given }) }
		},
		"a binding of all of a list": func() (die.Die, *diecorev1.ContainerDieListMapMut, func()) {
			d := typed()
			w := held(jigs.BindAll(jigsv1.WorkloadDieBlank.Containers(), jigs.Each(diecorev1.PodDieBlank.Spec().Containers())), d)
			return d, w.Containers(), func() { die.StampValue(w, func(w *jigsv1.Workload) { w.Containers = given }) }
		},
		"an unstructured die": func() (die.Die, *diecorev1.ContainerDieListMapMut, func()) {
			u := dieunstructured.BlankFor("v1", "Pod").DieMutable()
			dietesting.NoError(t, die.FeedJSON(u, []byte(pod)))
			p := dieunstructured.JigAsMut[*diecorev1.PodDieMut](u)
			return u, p.Spec().Containers(), func() { die.StampValue(p.Spec(), func(s *corev1.PodSpec) { s.Containers = given }) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			src, containers, stamp := hold()
			containers.Remove("a")
			stamp()
			if got, want := names(src), "b n a:2"; got != want {
				t.Errorf("containers %q, want %q", got, want)
			}
		})
	}
}
