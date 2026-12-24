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
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

const renamedSpec = `{"containers": [
	{"name": "a", "image": "a:1", "env": [{"name": "A", "value": "a"}], "f": 1},
	{"name": "x", "image": "x:1", "f": 2}
]}`

func renamedDie(t *testing.T) *diecorev1.PodSpecDieMut {
	t.Helper()
	d := diecorev1.PodSpecBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(renamedSpec)))
	return d
}

func assertReleases(t *testing.T, d die.Die, want string) {
	t.Helper()
	got, err := die.ReleaseJSON(d)
	assertJSON(t, got, err, want)
}

// A renamed element is read and written by the name it has, and still by the
// dies made of it before.
func TestRenamedElement(t *testing.T) {
	d := renamedDie(t)
	l := d.Containers()
	was := l.At("a")
	was.Name().Set("b")
	if got := l.At("b").Image().Get(); got != "a:1" {
		t.Errorf("read %q by its new name", got)
	}
	if !l.Has("b") || l.Has("a") || !slices.Equal(l.Keys(), []string{"b", "x"}) {
		t.Errorf("keys %v", l.Keys())
	}
	l.At("b").Image().Set("b:1")
	was.TTY().Set(true)
	l.At("b").Env().At("A").Name().Set("B")
	l.At("b").Env().At("B").Value().Set("b")
	const b = `{"name": "b", "image": "b:1", "tty": true, "env": [{"name": "B", "value": "b"}], "f": 1}`
	const want = `{"containers": [` + b + `, {"name": "x", "image": "x:1", "f": 2}]}`
	assertReleases(t, d, want)
	assertReleases(t, l.At("b"), b)
	assertReleases(t, die.Tare(die.DeepCopy(d)), want)

	// what isn't of it any more is replaced
	l.Set(corev1.Container{Name: "b", Image: "b:2"})
	if got := l.At("b"); got.Image().Get() != "b:2" || got.TTY().Get() || got.Env().Len() != 0 {
		t.Errorf("set %+v", die.Release(got))
	}
	l.Remove("a")
	if l.Len() != 2 {
		t.Errorf("removing the old name removed %v", l.Keys())
	}
	l.Remove("b")
	assertReleases(t, d, `{"containers": [{"name": "x", "image": "x:1", "f": 2}]}`)
	l.At("b").Image().Set("b:3")
	l.At("a").Image().Set("a:3")
	if got := l.Keys(); len(got) != 3 || l.At("a").Image().Get() != "a:3" || l.At("b").Image().Get() != "b:3" {
		t.Errorf("added %+v", l.Get())
	}
}

// A new element may have the name that a renamed one had.
func TestElementWithARenamedOnesName(t *testing.T) {
	const want = `{"containers": [
		{"name": "b", "image": "a:1", "env": [{"name": "A", "value": "a"}], "f": 1},
		{"name": "x", "image": "x:1", "f": 2},
		{"name": "a", "image": "new"}
	]}`
	for name, add := range map[string]func(d *diecorev1.PodSpecDieMut){
		"set": func(d *diecorev1.PodSpecDieMut) { d.Containers().Set(corev1.Container{Name: "a", Image: "new"}) },
		"stamped": func(d *diecorev1.PodSpecDieMut) {
			die.StampValue(d, func(s *corev1.PodSpec) {
				s.Containers = append(s.Containers, corev1.Container{Name: "a", Image: "new"})
			})
		},
		"replaced": func(d *diecorev1.PodSpecDieMut) {
			src := diecorev1.PodSpecBlank.DieMutable()
			src.Containers().Replace(d.Containers())
			src.Containers().Set(corev1.Container{Name: "a", Image: "new"})
			d.Containers().Replace(src.Containers())
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := renamedDie(t)
			d.Containers().At("a").Name().Set("b")
			add(d)
			assertReleases(t, d, want)
			assertReleases(t, die.Tare(die.DeepCopy(d)), want)
			if got := d.Containers().At("a").Image().Get(); got != "new" {
				t.Errorf("read %q by the old name", got)
			}
		})
	}
}

// Elements may be renamed to each other's names, or to one that was removed.
func TestSwappedElements(t *testing.T) {
	d := renamedDie(t)
	l := d.Containers()
	l.At("a").Name().Set("tmp")
	l.At("x").Name().Set("a")
	l.At("tmp").Name().Set("x")
	l.At("a").TTY().Set(true)
	const want = `{"containers": [
		{"name": "x", "image": "a:1", "env": [{"name": "A", "value": "a"}], "f": 1},
		{"name": "a", "image": "x:1", "tty": true, "f": 2}
	]}`
	assertReleases(t, d, want)
	assertReleases(t, die.Tare(die.DeepCopy(d)), want)

	d = renamedDie(t)
	d.Containers().Remove("x")
	d.Containers().At("a").Name().Set("x")
	assertReleases(t, d, `{"containers": [{"name": "x", "image": "a:1", "env": [{"name": "A", "value": "a"}], "f": 1}]}`)
	if got := d.Containers().At("x").Image().Get(); got != "a:1" {
		t.Errorf("read %q", got)
	}
}

// An apply has a renamed element whole, by its new name, as it's new to the
// server.
func TestApplyOfARenamedElement(t *testing.T) {
	pod := diecorev1.PodBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(pod, []byte(`{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": `+renamedSpec+`}`)))
	pod.Spec().Containers().At("a").Name().Set("b")
	got, err := die.ReleaseApplyPatch(pod)
	assertJSON(t, got, err, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [
		{"name": "b", "image": "a:1", "env": [{"name": "A", "value": "a"}], "f": 1}
	]}}`)

	// one the server doesn't have is only what is said of it
	pod = diecorev1.PodBlank.DieMutable()
	pod.Metadata().Name().Set("web")
	pod.Spec().Containers().At("a").Name().Set("b")
	pod.Spec().Containers().At("b").Image().Set("b:1")
	got, err = die.ReleaseApplyPatch(pod)
	assertJSON(t, got, err, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [{"name": "b", "image": "b:1"}]}}`)
}

// A rename is of the element that the new base has with the old name, or of the
// one that has the new name already.
func TestRebaseARename(t *testing.T) {
	spec := func(names ...string) *corev1.PodSpec {
		s := &corev1.PodSpec{}
		for _, n := range names {
			s.Containers = append(s.Containers, corev1.Container{Name: n, Image: "new"})
		}
		return s
	}
	for _, names := range [][]string{{"a"}, {"b"}, {}} {
		d := renamedDie(t)
		d.Containers().At("a").Name().Set("b")
		d.Containers().At("b").TTY().Set(true)
		dietesting.NoError(t, die.Rebase(d, spec(names...)))
		if got := d.Containers(); got.Len() != 1 || !got.At("b").TTY().Get() || len(names) > 0 && got.At("b").Image().Get() != "new" {
			t.Errorf("rebased on %v: %+v", names, got.Get())
		}
	}
	d := renamedDie(t)
	d.Containers().At("a").Name().Set("b")
	if err := die.Rebase(d, spec("a", "b")); err == nil || !strings.Contains(err.Error(), "renames") {
		t.Errorf("rebased on a value with both names: %v", err)
	}
	if got := d.Containers().Keys(); !slices.Equal(got, []string{"b", "x"}) {
		t.Errorf("a refused rebase changed the die: %v", got)
	}
}

// Part of the intent is kept of the element as it's named once the rest is
// folded.
func TestScopesOfARename(t *testing.T) {
	d := renamedDie(t)
	d.Containers().At("a").Name().Set("b")
	d.Containers().At("b").Image().Set("b:1")
	const want = `{"containers": [
		{"name": "b", "image": "b:1", "env": [{"name": "A", "value": "a"}], "f": 1},
		{"name": "x", "image": "x:1", "f": 2}
	]}`
	for name, at := range map[string]die.Located{
		"image": d.Containers().At("b").Image(), "name": d.Containers().At("b").Name(),
		"each image": d.Containers().AtEach().Image(), "each name": d.Containers().AtEach().Name(),
	} {
		t.Log(name)
		for _, scope := range []die.Scope{die.Only(at), die.Except(at)} {
			got, err := die.ReleaseMergePatch(d, scope)
			assertJSON(t, got, err, want)
		}
	}
}

// An observer by an element's new name is told once one has it, and of what is
// written by its old one.
func TestObserveARenamedElement(t *testing.T) {
	d := renamedDie(t)
	was := d.Containers().At("a")
	var saw []string
	d.Containers().At("b").Image().DieObserve(func(v *die.StringValueMut, _ die.Change[*die.StringValue]) {
		saw = append(saw, v.Get())
	})
	was.Name().Set("b")
	was.Image().Set("b:1")
	d.Containers().At("b").Image().Set("b:2")
	if want := []string{"a:1", "b:1", "b:2"}; !slices.Equal(saw, want) {
		t.Errorf("saw %v, want %v", saw, want)
	}
}

// A key of several fields, one of which has a default.
func TestRenamedPort(t *testing.T) {
	c := diecorev1.ContainerBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(c, []byte(`{"name": "dns", "ports": [{"containerPort": 53, "name": "dns", "f": 1}, {"containerPort": 53, "protocol": "UDP", "name": "udp"}]}`)))
	key := func(port int32, p corev1.Protocol) diecorev1.ContainerPortKey {
		return diecorev1.ContainerPortKey{ContainerPort: port, Protocol: p}
	}
	c.Ports().At(key(53, "")).ContainerPort().Set(54)
	c.Ports().At(key(54, "TCP")).HostPort().Set(5)
	c.Ports().At(key(54, "")).Protocol().Set("UDP")
	if got := c.Ports().At(key(54, "UDP")); got.Name().Get() != "dns" || got.HostPort().Get() != 5 {
		t.Errorf("read %+v", die.Release(got))
	}
	assertReleases(t, c, `{"name": "dns", "ports": [
		{"containerPort": 54, "protocol": "UDP", "name": "dns", "hostPort": 5, "f": 1}, {"containerPort": 53, "protocol": "UDP", "name": "udp"}
	]}`)
}

// An unstructured die's elements are found by the fields a step is given.
func TestRenamedUnstructuredElement(t *testing.T) {
	d := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(renamedSpec)))
	l := d.Node().Field("containers")
	was := l.Item("name", "a")
	was.Field("name").Set("b")
	was.Field("tty").Set(true)
	l.Item("name", "b").Field("image").Set("b:1")
	assertReleases(t, d, `{"containers": [
		{"name": "b", "image": "b:1", "tty": true, "env": [{"name": "A", "value": "a"}], "f": 1},
		{"name": "x", "image": "x:1", "f": 2}
	]}`)
}
