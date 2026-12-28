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
	"encoding/json"
	"reflect"
	"testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

func fedThing(t *testing.T, spec string) *dieunstructured.ObjectMut {
	t.Helper()
	d := dieunstructured.BlankFor("acme.dev/v1", "Thing").DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(`{"apiVersion": "acme.dev/v1", "kind": "Thing", "spec": `+spec+`}`)))
	return d
}

func assertSame(t *testing.T, what string, got []byte, want string) {
	t.Helper()
	var g, w any
	dietesting.NoError(t, json.Unmarshal(got, &g))
	dietesting.NoError(t, json.Unmarshal([]byte(want), &w))
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s is\n%s, want\n%s", what, got, want)
	}
}

// Clearing what is within an absent field doesn't make the field, as it
// doesn't make a typed die's struct: null isn't a value that a custom
// resource's validation takes.
func TestClearWithinAbsentField(t *testing.T) {
	for name, tt := range map[string]struct {
		write func(spec *dieunstructured.NodeMut)
		want  string
		patch string
	}{
		"a field": {
			write: func(spec *dieunstructured.NodeMut) { spec.Field("absent").Field("a").Clear() },
			want:  `{"list": [{"name": "x"}]}`, patch: `{}`,
		},
		"a field, deeper": {
			write: func(spec *dieunstructured.NodeMut) { spec.Field("absent").Field("a").Field("b").Clear() },
			want:  `{"list": [{"name": "x"}]}`, patch: `{}`,
		},
		"an element": {
			write: func(spec *dieunstructured.NodeMut) { spec.Field("absent").Item("name", "a").Clear() },
			want:  `{"list": [{"name": "x"}]}`, patch: `{}`,
		},
		"an element of a list that was cleared": {
			write: func(spec *dieunstructured.NodeMut) {
				spec.Field("list").Clear()
				spec.Field("list").Item("name", "x").Clear()
			},
			want: `{}`, patch: `{"spec": {"list": null}}`,
		},
		"a field of an element that was removed": {
			write: func(spec *dieunstructured.NodeMut) {
				spec.Field("list").Item("name", "x").Clear()
				spec.Field("list").Item("name", "x").Field("absent").Field("a").Clear()
			},
			want: `{"list": [{"name": "x"}]}`, patch: `{}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := fedThing(t, `{"list": [{"name": "x"}]}`)
			tt.write(d.Node().Field("spec"))
			assertSame(t, "the die", die.MustReleaseJSON(d), `{"apiVersion": "acme.dev/v1", "kind": "Thing", "spec": `+tt.want+`}`)
			assertSame(t, "the merge patch", die.MustReleaseMergePatch(d), tt.patch)
			if d.Node().Field("spec").Field("absent").Has() {
				t.Error("has what was only cleared within")
			}
		})
	}
	d := fedThing(t, `{"list": [{"name": "x"}]}`)
	list := d.Node().Field("spec").Field("list")
	list.Clear()
	list.Item("name", "x").Clear()
	if list.Has() {
		t.Error("has a list that was cleared")
	}
}

// An element that is new to a list reads with its key, whether its list is
// there or not.
func TestNewElementReadsWithItsKey(t *testing.T) {
	d := fedThing(t, `{"there": []}`)
	for _, list := range []string{"there", "absent"} {
		e := d.Node().Field("spec").Field(list).Item("name", "x")
		if e.Has() {
			t.Errorf("%s: has an element that isn't there", list)
		}
		e.Field("value").Set("1")
		if got, want := e.Get(), (map[string]any{"name": "x", "value": "1"}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", list, got, want)
		}
		if got := e.Field("name").Get(); got != "x" {
			t.Errorf("%s: its key is %v", list, got)
		}
	}
}

// A typed jig of an unstructured die writes to it as to a typed die, also of an
// element that was removed, which is then a new one.
func TestJigAsOfRemovedElements(t *testing.T) {
	const pod = `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [{"name": "app", "image": "app:1", "tty": true}]}}`
	hold := func(t *testing.T, pod string) (*dieunstructured.ObjectMut, *diecorev1.ContainerDieListMapMut) {
		u := dieunstructured.BlankFor("v1", "Pod").DieMutable()
		dietesting.NoError(t, die.FeedJSON(u, []byte(pod)))
		return u, dieunstructured.JigAsMut[*diecorev1.PodDieMut](u).Spec().Containers()
	}

	t.Run("removed, then written", func(t *testing.T) {
		u, cs := hold(t, pod)
		cs.Remove("app")
		cs.At("app").TTY().Set(false)
		cs.At("app").Args().SetValue("x")
		cs.At("app").SecurityContext().RunAsUser().Set(1)
		want := `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [{"name": "app", "tty": false, "args": ["x"], "securityContext": {"runAsUser": 1}}]}}`
		assertSame(t, "the die", die.MustReleaseJSON(u), want)
		assertSame(t, "the apply", die.MustReleaseApplyPatch(u), want)
	})
	t.Run("removed, then set", func(t *testing.T) {
		u, cs := hold(t, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {}}`)
		cs.At("app").Image().Set("app:2")
		app := cs.Remove("app")
		if got := app.Name().Get(); got != "app" {
			t.Errorf("the element removed is named %q", got)
		}
		cs.Set(app)
		assertSame(t, "the die", die.MustReleaseJSON(u), `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [{"name": "app", "image": "app:2"}]}}`)
	})
}
