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
)

// DieObserveAt observes any kind of location, on the die and on copies of it,
// whose observers are called with the copy's locations.
func TestDieObserveAt(t *testing.T) {
	var log []string
	note := func(f string, a ...any) { log = append(log, fmt.Sprintf(f, a...)) }
	expect := func(want ...string) {
		t.Helper()
		if !slices.Equal(log, want) {
			t.Errorf("observed %q, want %q", log, want)
		}
		log = nil
	}
	m := dieappsv1.DeploymentBlank.DieMutable()
	pod := m.Spec().Template().Spec()
	m.DieObserveAt(m.Spec().Replicas(), func(r *fields.Int32OptionalMut, c die.Change[*fields.Int32Optional]) {
		note("replicas %d to %d", c.Before.Get(), c.After.Get())
		r.DieRoot().(*dieappsv1.DeploymentDieMut).Metadata().Labels().Set("replicas", fmt.Sprint(r.Get()))
	})
	m.DieObserveAt(m.Metadata().Labels(), func(l *fields.StringMapMut, c die.Change[*fields.StringMap]) {
		note("labels %d to %d", c.Before.Len(), c.After.Len())
	})
	m.DieObserveAt(pod.Containers(), func(l *diecorev1.ContainerListMapMut, c die.Change[*diecorev1.ContainerListMap]) {
		note("containers %q to %q", c.Before.Keys(), c.After.Keys())
	})
	m.DieObserveAt(pod.Containers().At("a").Args(), func(l *fields.StringItemsMut, c die.Change[*fields.StringItems]) {
		note("args %q to %q", c.Before.Get(), l.Get())
	})
	m.DieObserveAt(pod.SecurityContext(), func(d *diecorev1.PodSecurityContextDieMut, c die.Change[*diecorev1.PodSecurityContextDie]) {
		note("security context %v to %v", die.Has(c.Before), die.Has(d))
	})
	pod.DieObserveAt(pod.Tolerations(), func(l *diecorev1.TolerationItemsMut, c die.Change[*diecorev1.TolerationItems]) {
		note("tolerations %d to %d", c.Before.Len(), l.Len())
	})

	for _, d := range []*dieappsv1.DeploymentDieMut{m.DieImmutable().DieMutable(), m} {
		d.Spec().Replicas().Set(3)
		expect("replicas 0 to 3", "labels 0 to 1")
		pod := d.Spec().Template().Spec()
		pod.Containers().At("a").Args().AppendValue("x")
		expect(`containers [] to ["a"]`, `args [] to ["x"]`)
		pod.SecurityContext().RunAsNonRoot().Set(true)
		expect("security context false to true")
		pod.Tolerations().AppendValue(corev1.Toleration{Key: "k"})
		expect("tolerations 0 to 1")
	}

	// a copy of a die within another keeps the observers registered on it
	c := pod.DieImmutable().DieMutable()
	c.Tolerations().Remove(0)
	c.Containers().Remove("a")
	expect("tolerations 1 to 0")
}

// A target has to be a location of the die itself.
func TestDieObserveAtOfAnother(t *testing.T) {
	d, other := dieappsv1.DeploymentBlank.DieMutable(), dieappsv1.DeploymentBlank.DieMutable()
	none := func(*fields.StringValueMut, die.Change[*fields.StringValue]) {}
	for name, c := range map[string]struct {
		observe func()
		want    string
	}{
		"another die":           {func() { d.DieObserveAt(other.Metadata().Name(), none) }, ".metadata.name, is within another"},
		"a die of another type": {func() { d.DieObserveAt(diecorev1.PodBlank.DieMutable().Metadata().Name(), none) }, "is within v1.Pod, not v1.Deployment"},
		"outside the die":       {func() { d.Spec().DieObserveAt(d.Metadata().Name(), none) }, ".metadata.name, isn't within the die it is observed on, at .spec"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if got := fmt.Sprint(recover()); !strings.Contains(got, c.want) {
					t.Errorf("panicked with %q, want %q", got, c.want)
				}
			}()
			c.observe()
		})
	}
	if n := len(die.Observers(d)); n != 0 {
		t.Errorf("%d observers registered, want none", n)
	}
}
