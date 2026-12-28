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
	"math/rand"
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func keyedPod(t *testing.T) *diecorev1.PodDieMut {
	t.Helper()
	d := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(`{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": `+keyedSpec+`}`)))
	return d
}

// released is a die's value and each patch of it.
func released(t *testing.T, d *diecorev1.PodDieMut) [4]string {
	t.Helper()
	return [4]string{
		string(die.MustReleaseJSON(d)), string(die.MustReleaseApplyPatch(d)),
		string(die.MustReleaseMergePatch(d)), string(die.MustReleaseStrategicMergePatch(d)),
	}
}

// writeContainer makes one of a few writes of a container.
func writeContainer(c *diecorev1.ContainerDieMut, r *rand.Rand) {
	switch r.Intn(12) {
	case 0:
		c.Image().Set("a:1")
	case 1:
		c.Image().Set("a:2")
	case 2:
		c.Image().Clear()
	case 3:
		c.TTY().Set(false)
	case 4:
		c.TTY().Clear()
	case 5:
		c.Env().At("A").Value().Set("b")
	case 6:
		c.Env().Remove("A")
	case 7:
		c.Ports().Remove(portKey(53, ""))
	case 8:
		c.Args().Empty()
	case 9:
		c.SecurityContext().RunAsUser().Clear()
	case 10:
		c.Resources().Limits().Clear()
	case 11:
		die.StampValue(c, func(r *corev1.Container) { r.Stdin = true })
	}
}

// Removing an element and setting it, as it is, changes nothing: not the value,
// nor what any patch says.
func TestRemoveAndSetIsNoChange(t *testing.T) {
	for seed := range 500 {
		r := rand.New(rand.NewSource(int64(seed)))
		d := keyedPod(t)
		if r.Intn(4) == 0 {
			d = diecorev1.PodDieBlank.DieMutable()
		}
		l, names := d.Spec().Containers(), []string{"a", "x", "new"}
		for range r.Intn(6) {
			writeContainer(l.At(names[r.Intn(3)]).DieMut(), r)
		}
		before, keys := released(t, d), l.Keys()
		for _, k := range keys {
			l.Set(l.Remove(k))
			if after := released(t, d); after != before {
				t.Fatalf("seed %d: removing and setting %s of\n%q\ngives\n%q", seed, k, before, after)
			}
		}
	}
}

// Writes to an element while it's removed are as if it had been in the list.
func TestWritesWhileRemoved(t *testing.T) {
	for seed := range 500 {
		r := rand.New(rand.NewSource(int64(seed)))
		d := keyedPod(t)
		for range r.Intn(4) {
			writeContainer(d.Spec().Containers().At("a").DieMut(), r)
		}
		if !d.Spec().Containers().Has("a") {
			continue
		}
		in, writes := die.DeepCopy(d), r.Int63()
		c := d.Spec().Containers().Remove("a")
		for i, c := range []*diecorev1.ContainerDieMut{c, in.Spec().Containers().At("a").DieMut()} {
			r := rand.New(rand.NewSource(writes))
			for range 3 {
				writeContainer(c, r)
			}
			if i == 0 && d.Spec().Containers().Has("a") {
				t.Fatal("a write to a removed element put it back")
			}
		}
		d.Spec().Containers().Set(c)
		if got, want := released(t, d), released(t, in); got != want {
			t.Fatalf("seed %d:\n%q, want\n%q", seed, got, want)
		}
	}
}

// Renaming an element is removing it, changing its key, and setting it. It's new
// to the server, so an apply has all of it.
func TestRenameByRemoveAndSet(t *testing.T) {
	d := keyedPod(t)
	l := d.Spec().Containers()
	c := l.Remove("x")
	if p := c.DiePath().String(); p != "." {
		t.Errorf("a removed element is at %q", p)
	}
	c.Name().Set("y")
	c.TTY().Set(true)
	l.Set(c)
	if got := l.Keys(); !slices.Equal(got, []string{"a", "y"}) {
		t.Errorf("keys %v", got)
	}
	assertReleases(t, l.At("y"), `{"name": "y", "image": "x:1", "tty": true, "f": 2}`)
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [{"name": "y", "image": "x:1", "tty": true, "f": 2}]}}`)

	// what was set is the list's: the die removed is still its own
	c.Image().Set("other")
	if got := l.At("y").Image().Get(); got != "x:1" {
		t.Errorf("a write to a die that was set changed the list: %q", got)
	}
}

// Keys of several fields change together, even to one another's.
func TestSwapKeysByRemoveAndSet(t *testing.T) {
	d := keyedPod(t)
	ports := d.Spec().Containers().At("a").Ports()
	tcp, udp := ports.Remove(portKey(53, "")), ports.Remove(portKey(53, "UDP"))
	tcp.Protocol().Set("UDP")
	udp.Protocol().Set("TCP")
	ports.Set(tcp)
	ports.Set(udp)
	if got := ports.Len(); got != 2 {
		t.Errorf("%d ports", got)
	}
	assertReleases(t, ports.At(portKey(53, "UDP")), `{"containerPort": 53, "protocol": "UDP", "name": "dns", "f": 1}`)
	assertReleases(t, ports.At(portKey(53, "TCP")), `{"containerPort": 53, "protocol": "TCP", "name": "udp"}`)
}

func TestRemoveOfNoElement(t *testing.T) {
	d := keyedPod(t)
	if c := d.Spec().Containers().Remove("b"); c != nil {
		t.Errorf("removed %+v", die.Release(c))
	}
	if p := string(die.MustReleaseMergePatch(d)); p != "{}" {
		t.Errorf("patch %s", p)
	}
}

// A list is set to have an element of any die, and one that has its key is
// replaced, where it is.
func TestSetAnotherDiesElement(t *testing.T) {
	const y, x = `{"name": "a", "image": "y:1", "f": 9}`, `{"name": "x", "image": "x:1", "f": 2}`
	other := diecorev1.PodSpecDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(other, []byte(`{"containers": [`+y+`]}`)))
	root := diecorev1.ContainerDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(root, []byte(y)))
	for name, src := range map[string]die.LocatedAs[corev1.Container]{
		"in a list": other.Containers().At("a"), "a root": root, "immutable": root.DieImmutable(),
		"removed": die.DeepCopy(other).Containers().Remove("a"),
	} {
		t.Run(name, func(t *testing.T) {
			d := keyedDie(t)
			d.Containers().Set(src)
			assertReleases(t, d, `{"containers": [`+y+`, `+x+`]}`)
		})
	}
	assertReleases(t, other, `{"containers": [`+y+`]}`)
}

func BenchmarkRemoveAndSet(b *testing.B) {
	d := diecorev1.PodSpecDieBlank.DieMutable()
	if err := die.FeedJSON(d, []byte(keyedSpec)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		l := die.DeepCopy(d).Containers()
		l.Set(l.Remove("a"))
	}
}
