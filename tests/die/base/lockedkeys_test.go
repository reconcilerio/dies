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
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	corev1 "k8s.io/api/core/v1"
	applycorev1 "k8s.io/client-go/applyconfigurations/core/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

const keyedSpec = `{"containers": [
	{"name": "a", "image": "a:1", "env": [{"name": "A", "value": "a"}], "f": 1, "ports": [
		{"containerPort": 53, "name": "dns", "f": 1}, {"containerPort": 53, "protocol": "UDP", "name": "udp"}
	]},
	{"name": "x", "image": "x:1", "f": 2}
]}`

func keyedDie(t *testing.T) *diecorev1.PodSpecDieMut {
	t.Helper()
	d := diecorev1.PodSpecDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(keyedSpec)))
	return d
}

func portKey(port int32, p corev1.Protocol) diecorev1.ContainerPortDieKey {
	return diecorev1.ContainerPortDieKey{ContainerPort: port, Protocol: p}
}

func assertReleases(t *testing.T, d die.Die, want string) {
	t.Helper()
	got, err := die.ReleaseJSON(d)
	assertJSON(t, got, err, want)
}

// assertLocked asserts that fn panics, as it would change a key an element is
// found by.
func assertLocked(t *testing.T, name, key string, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		if r := fmt.Sprint(recover()); !strings.Contains(r, "is found by its "+key+", so writing through it can't change it") {
			t.Errorf("%s: %v", name, r)
		}
	}()
	fn()
}

// A write through an element can't change a key it's found by, and changes
// nothing.
func TestKeysAreLocked(t *testing.T) {
	const name, port, protocol = "name", "containerPort", "protocol"
	for what, tt := range map[string]struct {
		key   string
		write func(c *diecorev1.ContainerDieMut)
	}{
		"a new key":         {name, func(c *diecorev1.ContainerDieMut) { c.Name().Set("b") }},
		"another's key":     {name, func(c *diecorev1.ContainerDieMut) { c.Name().Set("x") }},
		"no key":            {name, func(c *diecorev1.ContainerDieMut) { c.Name().Clear() }},
		"an empty key":      {name, func(c *diecorev1.ContainerDieMut) { c.Name().Set("") }},
		"the whole element": {name, func(c *diecorev1.ContainerDieMut) { die.Feed(c, &corev1.Container{Name: "b"}) }},
		"a stamp": {name, func(c *diecorev1.ContainerDieMut) {
			die.StampValue(c, func(r *corev1.Container) { r.TTY, r.Name = true, "b" })
		}},
		"another element's die": {name, func(c *diecorev1.ContainerDieMut) {
			die.Replace(c, diecorev1.ContainerDieBlank.DieStamp(func(d *diecorev1.ContainerDieMut) { d.Name().Set("b") }))
		}},
		"an element within":      {name, func(c *diecorev1.ContainerDieMut) { c.Env().At("A").DieMut().Name().Set("B") }},
		"the first of two keys":  {port, func(c *diecorev1.ContainerDieMut) { c.Ports().At(portKey(53, "")).DieMut().ContainerPort().Set(54) }},
		"the second of two keys": {protocol, func(c *diecorev1.ContainerDieMut) { c.Ports().At(portKey(53, "UDP")).DieMut().Protocol().Set("TCP") }},
		"a defaulted key":        {protocol, func(c *diecorev1.ContainerDieMut) { c.Ports().At(portKey(53, "")).DieMut().Protocol().Set("UDP") }},
		"clearing one of two":    {protocol, func(c *diecorev1.ContainerDieMut) { c.Ports().At(portKey(53, "UDP")).DieMut().Protocol().Clear() }},
		"a new element's key":    {port, func(c *diecorev1.ContainerDieMut) { c.Ports().At(portKey(80, "")).DieMut().ContainerPort().Set(81) }},
	} {
		t.Run(what, func(t *testing.T) {
			d := keyedDie(t)
			assertLocked(t, what, tt.key, func() { tt.write(d.Containers().At("a").DieMut()) })
			assertReleases(t, d, keyedSpec)
			if p := string(die.MustReleaseMergePatch(d)); p != "{}" {
				t.Errorf("a refused write is in the patch %s", p)
			}
		})
	}

	// what is decoded is an error
	d := keyedDie(t)
	if err := die.FeedJSON(d.Containers().At("a"), []byte(`{"name": "b"}`)); err == nil || !strings.Contains(err.Error(), "found by its name") {
		t.Errorf("decoding another name: %v", err)
	}
	if err := die.FeedApplyConfiguration(d.Containers().At("a"), applycorev1.Container().WithName("b")); err == nil || !strings.Contains(err.Error(), "found by its name") {
		t.Errorf("an apply configuration of another name: %v", err)
	}
	assertReleases(t, d, keyedSpec)
}

// A write of the key an element has already is fine, and of a value that leaves
// it out, which has the key it's found by.
func TestWritesOfAnElementsOwnKey(t *testing.T) {
	const x = `, {"name": "x", "image": "x:1", "f": 2}]}`
	for what, tt := range map[string]struct {
		write func(t *testing.T, c *diecorev1.ContainerDieMut)
		want  string
	}{
		"the key field": {func(_ *testing.T, c *diecorev1.ContainerDieMut) { c.Name().Set("a") }, keyedSpec},
		"a default": {func(_ *testing.T, c *diecorev1.ContainerDieMut) {
			c.Ports().SetValue(corev1.ContainerPort{ContainerPort: 53, Name: "d"})
			c.Ports().Remove(portKey(53, "UDP"))
			c.Ports().At(portKey(53, "TCP")).DieMut().Protocol().Set("TCP")
			c.Env().Clear()
		}, `{"containers": [{"name": "a", "image": "a:1", "f": 1, "ports": [{"containerPort": 53, "protocol": "TCP", "name": "d", "f": 1}]}` + x},
		"clearing a default": {func(_ *testing.T, c *diecorev1.ContainerDieMut) {
			c.Ports().At(portKey(53, "TCP")).DieMut().Protocol().Clear()
		}, keyedSpec},
		"a value without it": {func(_ *testing.T, c *diecorev1.ContainerDieMut) { die.Feed(c, &corev1.Container{Image: "a:2"}) },
			`{"containers": [{"name": "a", "image": "a:2"}` + x},
		"JSON without it": {func(t *testing.T, c *diecorev1.ContainerDieMut) {
			dietesting.NoError(t, die.FeedJSON(c, []byte(`{"image": "a:2", "tty": true}`)))
		}, `{"containers": [{"name": "a", "image": "a:2", "tty": true}` + x},
		"a new element": {func(_ *testing.T, c *diecorev1.ContainerDieMut) {
			c.Ports().Clear()
			c.Env().Clear()
			die.Feed(c.Env().At("B"), &corev1.EnvVar{Value: "b"})
		}, `{"containers": [{"name": "a", "image": "a:1", "f": 1, "env": [{"name": "B", "value": "b"}]}` + x},
	} {
		t.Run(what, func(t *testing.T) {
			d := keyedDie(t)
			tt.write(t, d.Containers().At("a").DieMut())
			assertReleases(t, d, tt.want)
			assertReleases(t, die.Tare(die.DeepCopy(d)), tt.want)
		})
	}
}

// An element found by its index has no key in its path, so it may be renamed.
func TestKeysByIndexAreNotLocked(t *testing.T) {
	d := keyedDie(t)
	die.AtomicListMutOf(d.Containers()).At(1).Name().Set("y")
	if got := d.Containers().Keys(); len(got) != 2 || got[1] != "y" {
		t.Errorf("keys %v", got)
	}
	// both keys at once, as one at a time is another port for a moment
	die.StampValue(die.AtomicListMutOf(d.Containers().At("a").Ports()).At(0), func(p *corev1.ContainerPort) {
		p.ContainerPort, p.Protocol = 54, "UDP"
	})
	if got := d.Containers().At("a").Ports(); !got.Has(portKey(54, "UDP")) || got.Has(portKey(53, "")) || got.Len() != 2 {
		t.Errorf("ports %+v", got.Get())
	}
}

// An unstructured element is found by the fields a step gives, which are locked,
// and the rest aren't.
func TestUnstructuredKeysAreLocked(t *testing.T) {
	d := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(keyedSpec)))
	l := d.Node().Field("containers")
	for what, write := range map[string]func(){
		"the field":  func() { l.Item("name", "a").Field("name").Set("b") },
		"clearing":   func() { l.Item("name", "a").Field("name").Clear() },
		"the object": func() { l.Item("name", "a").Set(map[string]any{"name": "b"}) },
	} {
		assertLocked(t, what, "name", write)
	}
	assertReleases(t, d, keyedSpec)
	l.Item("name", "a").Set(map[string]any{"image": "a:2"})
	l.Item("image", "x:1").Field("name").Set("y")
	l.Index(1).Field("name").Set("z")
	assertReleases(t, d, `{"containers": [{"name": "a", "image": "a:2"}, {"name": "z", "image": "x:1", "f": 2}]}`)
}

// An element's die has no methods that write its key, and otherwise is the
// element's die, for functions of any die too.
func TestElementsKeysOnlyRead(t *testing.T) {
	d := keyedDie(t)
	c := d.Containers().At("a")
	func(*die.StringValue, *die.Int32Value) {}(c.Name(), c.Ports().At(portKey(53, "")).ContainerPort())
	if c.Name().Get() != "a" || !c.Name().Has() || c.Name().DiePath().String() != ".containers[name=a].name" {
		t.Errorf("name %q at %s", c.Name().Get(), c.Name().DiePath())
	}
	var saw []string
	die.ObserveMut(c, func(m *diecorev1.ContainerDieElemMut, _ die.Change[*diecorev1.ContainerDie]) {
		saw = append(saw, m.Name().Get()+" "+m.Image().Get())
	})
	c.DieStamp(func(m *diecorev1.ContainerDieElemMut) { m.Image().Set("a:2") })
	_, err := c.DieStampAtomic(func(m *diecorev1.ContainerDieElemMut) error {
		m.Image().Set("a:3")
		return errors.New("no")
	})
	if err == nil || c.Image().Get() != "a:2" {
		t.Errorf("a stamp that failed left %q: %v", c.Image().Get(), err)
	}
	// its DieMut is the same element, not a copy
	c.DieMut().Image().Set("a:4")
	if want := []string{"a a:2", "a a:4"}; !slices.Equal(saw, want) {
		t.Errorf("saw %q, want %q", saw, want)
	}
	if got := die.Immutable(c).Image().Get(); got != "a:4" {
		t.Errorf("an immutable copy has %q", got)
	}
	if !c.Equal(d.Containers().At("a")) || c.Equal(d.Containers().At("x")) || !cmp.Equal(c, d.Containers().At("a")) {
		t.Error("an element isn't equal to itself, or is to another")
	}
	got, err := json.Marshal(c)
	assertJSON(t, got, err, string(die.MustReleaseJSON(c)))

	// a copy is a die of its own, so its key can be written, and the list's not
	o := c.DieImmutable().DieMutable()
	o.Name().Set("b")
	die.DeepCopy(c).DieMut().Name().Set("b")
	d.Containers().Set(o)
	if got := d.Containers().Keys(); !slices.Equal(got, []string{"a", "x", "b"}) {
		t.Errorf("keys %v", got)
	}
}
