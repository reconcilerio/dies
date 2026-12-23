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
	"fmt"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/fields"
	"reconciler.io/dies/v2/die/unstructured"
)

// countSpec is a named type of observer, which DieObserve takes as it does a
// literal.
type countSpec func(m *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie])

// A mutable die's DieObserve observes the die in place, as part of its root,
// and in the copies of its root.
func TestDieObserveOfAMutableDie(t *testing.T) {
	m := dieappsv1.DeploymentBlank.DieMutable()
	var log []string
	m.Spec().DieObserve(countSpec(func(spec *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie]) {
		log = append(log, fmt.Sprintf("%d to %d", c.Before.MinReadySeconds().Get(), c.After.MinReadySeconds().Get()))
		die.Root(spec).(*dieappsv1.DeploymentDieMut).Metadata().Labels().Set("ready", fmt.Sprint(spec.MinReadySeconds().Get()))
	}))
	m.Metadata().Name().Set("web") // not the spec
	m.Spec().MinReadySeconds().Set(3)
	stamped := m.DieImmutable().DieStamp(func(m *dieappsv1.DeploymentDieMut) { m.Spec().MinReadySeconds().Set(5) })
	if want := []string{"0 to 3", "3 to 5"}; !slices.Equal(log, want) {
		t.Errorf("observed %q, want %q", log, want)
	}
	if got, was := stamped.Metadata().Labels().At("ready"), m.Metadata().Labels().At("ready"); got != "5" || was != "3" {
		t.Errorf("labels %q of the stamp and %q of the die, want 5 and 3", got, was)
	}
}

// Unstructured dies have it too.
func TestDieObserveOfAnUnstructuredDie(t *testing.T) {
	calls := 0
	m := unstructured.Blank.DieMutable()
	m.DieObserve(func(m *unstructured.ObjectMut, c die.Change[*unstructured.Object]) { calls++ })
	m.SetName("web")
	if calls != 1 {
		t.Errorf("the observer was called %d times, want 1", calls)
	}
}

// Every kind of handle has it, as a die does.
func TestDieObserveOfHandles(t *testing.T) {
	var log []string
	note := func(f string, a ...any) { log = append(log, fmt.Sprintf(f, a...)) }
	m := diecorev1.PodBlank.DieMutable()
	pod := m.Spec()
	app := pod.Containers().At("app")
	pod.Containers().DieObserve(func(l *diecorev1.ContainerListMapMut, c die.Change[*diecorev1.ContainerListMap]) {
		note("containers %q to %q", c.Before.Keys(), l.Keys())
	})
	pod.Tolerations().DieObserve(func(l *diecorev1.TolerationItemsMut, c die.Change[*diecorev1.TolerationItems]) {
		note("tolerations %d to %d", c.Before.Len(), l.Len())
	})
	m.Metadata().Labels().DieObserve(func(l *fields.StringMapMut, c die.Change[*fields.StringMap]) {
		note("labels %q to %q", c.Before.Keys(), l.Keys())
	})
	m.Metadata().Labels().Entry("a").DieObserve(func(v *fields.StringValueMut, c die.Change[*fields.StringValue]) {
		note("a %q to %q", c.Before.Get(), v.Get())
	})
	pod.HostNetwork().DieObserve(func(v *fields.BoolValueMut, c die.Change[*fields.BoolValue]) {
		note("host network %t to %t", c.Before.Get(), v.Get())
	})
	pod.TerminationGracePeriodSeconds().DieObserve(func(v *fields.Int64OptionalMut, c die.Change[*fields.Int64Optional]) {
		note("grace period %t to %t", c.Before.Has(), v.Has())
		// a handle's observer writes anywhere in the die
		v.DieRoot().(*diecorev1.PodDieMut).Metadata().Annotations().Set("grace", fmt.Sprint(v.Get()))
	})
	fields.EntryMutOf(m.Metadata().Annotations(), "grace").DieObserve(func(v *fields.AnyValueMut[string], c die.Change[*fields.AnyValue[string]]) {
		note("annotation %q to %q", c.Before.Get(), v.Get())
	})

	for _, c := range []struct {
		write func()
		want  []string
	}{
		{func() { app.Image().Set("app:1") }, []string{`containers [] to ["app"]`}},
		{func() { pod.Tolerations().AppendValue(corev1.Toleration{Key: "k"}) }, []string{"tolerations 0 to 1"}},
		{func() { m.Metadata().Labels().Set("a", "1") }, []string{`labels [] to ["a"]`, `a "" to "1"`}},
		{func() { pod.HostNetwork().Set(true) }, []string{"host network false to true"}},
		{func() { pod.TerminationGracePeriodSeconds().Set(0) }, []string{"grace period false to true", `annotation "" to "0"`}},
		{func() { m.Metadata().Name().Set("web") }, nil},
	} {
		log = nil
		c.write()
		if !slices.Equal(log, c.want) {
			t.Errorf("observed %q, want %q", log, c.want)
		}
	}
}

// An observer of every element, or of a location in each, is registered on
// each, so a copy of any die with the list in it keeps it.
func TestDieObserveOfEveryElement(t *testing.T) {
	var log []string
	d := dieappsv1.DeploymentBlank.DieMutable()
	pod := d.Spec().Template().Spec()
	pod.Containers().AtEach().DieObserve(func(m *diecorev1.ContainerDieMut, c die.Change[*diecorev1.ContainerDie]) {
		log = append(log, fmt.Sprintf("%s %t to %t", m.DiePath(), die.Has(c.Before), die.Has(c.After)))
	})
	pod.Containers().AtEach().Image().DieObserve(func(v *fields.StringValueMut, c die.Change[*fields.StringValue]) {
		log = append(log, fmt.Sprintf("%s %q to %q", v.DiePath(), c.Before.Get(), c.After.Get()))
	})
	d.Metadata().Labels().AtEach().DieObserve(func(v *fields.StringValueMut, c die.Change[*fields.StringValue]) {
		log = append(log, fmt.Sprintf("%s %q to %q", v.DiePath(), c.Before.Get(), c.After.Get()))
	})
	for _, o := range die.Observers(d) {
		log = append(log, fmt.Sprintf("%s at %s", o.Target, o.At))
	}
	pod.Containers().At("app").Image().Set("app:1")
	pod.Containers().At("app").WorkingDir().Set("/")
	d.Metadata().Labels().Set("a", "1")

	c := pod.DieImmutable().DieMutable()
	c.Containers().At("app").Image().Set("app:2")
	c.Containers().Remove("app")

	want := []string{
		".spec.template.spec.containers[*] at .spec.template.spec.containers[*]",
		".spec.template.spec.containers[*].image at .spec.template.spec.containers[*].image",
		".metadata.labels[*] at .metadata.labels[*]",
		".spec.template.spec.containers[name=app] false to true",
		`.spec.template.spec.containers[name=app].image "" to "app:1"`,
		".spec.template.spec.containers[name=app] true to true",
		`.metadata.labels["a"] "" to "1"`,
		".containers[name=app] true to true",
		`.containers[name=app].image "app:1" to "app:2"`,
		".containers[name=app] true to false",
		`.containers[name=app].image "app:2" to ""`,
	}
	if !slices.Equal(log, want) {
		t.Errorf("observed\n%s\nwant\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
}

// A copy of a die keeps the observers registered at or below it: one of a
// handle is at the handle, and one of DieObserveAt at the die it's called on.
func TestCopiesKeepHandlesObservers(t *testing.T) {
	calls := map[string]int{}
	d := dieappsv1.DeploymentBlank.DieMutable()
	image := d.Spec().Template().Spec().Containers().At("app").Image()
	image.DieObserve(func(*fields.StringValueMut, die.Change[*fields.StringValue]) { calls["handle"]++ })
	d.DieObserveAt(image, func(*fields.StringValueMut, die.Change[*fields.StringValue]) { calls["root"]++ })
	d.Spec().Template().Spec().DieImmutable().DieStamp(func(m *diecorev1.PodSpecDieMut) { m.Containers().At("app").Image().Set("x") })
	if calls["handle"] != 1 || calls["root"] != 0 {
		t.Errorf("a pod spec's copy called %v, want only the handle's", calls)
	}
	// the die that ObserveMut takes may be of every element too
	each := d.Spec().Template().Spec().Containers().AtEach()
	die.ObserveMut(each, func(*diecorev1.ContainerDieMut, die.Change[*diecorev1.ContainerDie]) { calls["each"]++ })
	image.Set("y")
	if calls["handle"] != 2 || calls["root"] != 1 || calls["each"] != 1 {
		t.Errorf("the die called %v", calls)
	}
}

// An observer registered on every element is each one's own, so a copy of one
// keeps it, as an observer of the copy alone.
func TestCopiesOfAnElementKeepItsObservers(t *testing.T) {
	var log []string
	note := func(who string) func(*fields.StringValueMut, die.Change[*fields.StringValue]) {
		return func(v *fields.StringValueMut, c die.Change[*fields.StringValue]) {
			log = append(log, fmt.Sprintf("%s %s %q to %q", who, v.DiePath(), c.Before.Get(), c.After.Get()))
		}
	}
	d := dieappsv1.DeploymentBlank.DieMutable()
	pod := d.Spec().Template().Spec()
	each := pod.Containers().AtEach()
	pod.Containers().At("app").Image().Set("app:1")
	pod.Containers().At("app").Env().At("A").Value().Set("a")
	pod.Containers().At("app").Ports().At(diecorev1.ContainerPortKey{ContainerPort: 80}).Name().Set("http")
	pod.Containers().At("proxy").Image().Set("proxy:1")

	each.DieObserve(func(m *diecorev1.ContainerDieMut, c die.Change[*diecorev1.ContainerDie]) {
		log = append(log, fmt.Sprintf("die %s %q to %q", m.DiePath(), c.Before.Image().Get(), c.After.Image().Get()))
	})
	each.Image().DieObserve(note("image"))
	each.DieObserveAt(each.Image(), note("at"))
	each.Env().AtEach().Value().DieObserve(note("env"))
	each.DieObserveAt(each.Env().AtEach().Value(), note("env at"))
	pod.DieObserveAt(each.Image(), note("pod"))
	pod.Containers().At("proxy").Image().DieObserve(note("proxy"))

	expect := func(want ...string) {
		t.Helper()
		if !slices.Equal(log, want) {
			t.Errorf("observed\n%s\nwant\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
		}
		log = nil
	}

	c := pod.Containers().At("app").DieImmutable().DieMutable()
	for _, o := range die.Observers(c) {
		log = append(log, fmt.Sprintf("%s at %s", o.Target, o.At))
	}
	expect(". at .", ".image at .image", ".image at .", ".env[*].value at .env[*].value", ".env[*].value at .")
	// what a copy doesn't change isn't observed, though it was of more
	c.WorkingDir().Set("/")
	expect(`die . "app:1" to "app:1"`)
	c.Image().Set("app:2")
	expect(`die . "app:1" to "app:2"`, `image .image "app:1" to "app:2"`, `at .image "app:1" to "app:2"`)
	c.Env().At("B").Value().Set("b")
	expect(`die . "app:2" to "app:2"`, `env .env[name=B].value "" to "b"`, `env at .env[name=B].value "" to "b"`)

	// a copy of an element within an element, and of the copy
	e := c.Env().At("A").DieImmutable().DieStamp(func(m *diecorev1.EnvVarDieMut) { m.Value().Set("x") })
	expect(`env .value "a" to "x"`)
	e.DieStamp(func(m *diecorev1.EnvVarDieMut) { m.Value().Set("y") })
	expect(`env .value "x" to "y"`)

	// the die itself isn't changed, and observes its own
	pod.Containers().At("app").Image().Set("app:3")
	app := ".spec.template.spec.containers[name=app]"
	expect("die "+app+` "app:1" to "app:3"`, "image "+app+`.image "app:1" to "app:3"`, "at "+app+`.image "app:1" to "app:3"`, "pod "+app+`.image "app:1" to "app:3"`)

	// one added since is each too, within an atomic stamp included, where the
	// observers haven't seen it yet
	if _, err := die.StampMutAtomic(d, func(d *dieappsv1.DeploymentDieMut) error {
		added := d.Spec().Template().Spec().Containers().At("new")
		added.Image().Set("new:1")
		log = nil
		added.DieImmutable().DieStamp(func(m *diecorev1.ContainerDieMut) { m.Image().Set("new:2") })
		if !slices.Contains(log, `image .image "" to "new:2"`) {
			t.Errorf("a copy within the stamp observed %q", log)
		}
		log = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The target is within every element, as the die it is registered on is.
func TestDieObserveAtEveryElementOfAnother(t *testing.T) {
	m := diecorev1.PodBlank.DieMutable()
	containers := m.Spec().Containers()
	fn := func(*fields.StringValueMut, die.Change[*fields.StringValue]) {}
	panicsWith(t, "isn't within", func() { containers.AtEach().DieObserveAt(containers.At("app").Image(), fn) })
	panicsWith(t, "isn't within", func() { containers.At("app").DieObserveAt(containers.AtEach().Image(), fn) })
}
