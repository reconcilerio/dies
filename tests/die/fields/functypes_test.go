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

package fields_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/fields"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// funcsDeployment is a deployment read from the API server, with a list map,
// atomic lists of dies and of values, and maps of string and other keys.
func funcsDeployment(t *testing.T) *dieappsv1.DeploymentDieMut {
	t.Helper()
	d := dieappsv1.DeploymentBlank.DieMutable()
	r := &appsv1.Deployment{}
	r.Labels = map[string]string{"a": "1", "b": "2", "c": "3"}
	r.Spec.Template.Spec = corev1.PodSpec{
		Containers: []corev1.Container{
			{Name: "app", Image: "app:1", Args: []string{"-v", "x", "-q"}, Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{
				corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("1Gi"),
			}}},
			{Name: "proxy", Image: "proxy:1"},
			{Name: "log", Image: "log:1"},
		},
		Tolerations: []corev1.Toleration{{Key: "x"}, {Key: "y"}, {Key: "z"}},
	}
	dietesting.NoError(t, die.Feed(d, r))
	return d
}

func TestFuncsOfListMap(t *testing.T) {
	m := funcsDeployment(t)
	containers := die.Immutable(m).Spec().Template().Spec().Containers()

	images := containers.Map(func(c *diecorev1.ContainerDie) string { return c.Name().Get() + "=" + c.Image().Get() })
	if want := []string{"app=app:1", "proxy=proxy:1", "log=log:1"}; !reflect.DeepEqual(images, want) {
		t.Errorf("mapped %v, want %v", images, want)
	}
	args := containers.Reduce(0, func(n int, c *diecorev1.ContainerDie) int { return n + c.Args().Len() })
	if args != 3 {
		t.Errorf("reduced to %d args, want 3", args)
	}
	noArgs := func(c *diecorev1.ContainerDie) bool { return !c.Args().Has() }
	var names []string
	for name := range containers.Filter(noArgs) {
		names = append(names, name)
	}
	if want := []string{"proxy", "log"}; !reflect.DeepEqual(names, want) {
		t.Errorf("filtered %v, want %v", names, want)
	}
	// what Filter returns can be mapped in turn
	images = fields.MapSeq(containers.Filter(noArgs), func(_ string, c *diecorev1.ContainerDie) string { return c.Image().Get() })
	if want := []string{"proxy:1", "log:1"}; !reflect.DeepEqual(images, want) {
		t.Errorf("filtered and mapped %v, want %v", images, want)
	}
	if c, ok := containers.Find(noArgs); !ok || c.Name().Get() != "proxy" || c.Image().Get() != "proxy:1" {
		t.Errorf("found %v %v", c, ok)
	}
	if c, ok := containers.Find(func(*diecorev1.ContainerDie) bool { return false }); ok || c != nil {
		t.Errorf("found %v %v, want none", c, ok)
	}
	if !containers.Any(noArgs) || containers.Every(noArgs) {
		t.Error("want any without args, and not every")
	}
}

// A list map's functions take an element's die, which has its key as it was
// set: a default that the key All and Filter yield has is absent from it.
func TestFuncsOfDefaultedKey(t *testing.T) {
	c := diecorev1.ContainerBlank.DieMutable()
	dietesting.NoError(t, die.Feed(c, &corev1.Container{Ports: []corev1.ContainerPort{{ContainerPort: 80}}}))
	var keys []diecorev1.ContainerPortKey
	for key := range c.Ports().Filter(func(p *diecorev1.ContainerPortDieMut) bool {
		return p.ContainerPort().Get() == 80 && !p.Protocol().Has()
	}) {
		keys = append(keys, key)
	}
	if want := []diecorev1.ContainerPortKey{{ContainerPort: 80, Protocol: corev1.ProtocolTCP}}; !slices.Equal(keys, want) {
		t.Errorf("filtered %v, want %v", keys, want)
	}
}

// An absent list has nothing to call the functions for, and calling them leaves
// it absent.
func TestFuncsOfAbsent(t *testing.T) {
	pod := diecorev1.PodBlank.DieMutable()
	called := func(*diecorev1.ContainerDieMut) bool { t.Error("called"); return true }
	l := pod.Spec().Containers()
	if got := l.Map(func(*diecorev1.ContainerDieMut) int { return 1 }); got != nil {
		t.Errorf("mapped %v, want nil", got)
	}
	if l.Any(called) || !l.Every(called) {
		t.Error("want none, and so every")
	}
	for range l.Filter(called) {
		t.Error("filtered an element")
	}
	if got := die.Intent(pod); got != die.Intent(diecorev1.PodBlank) {
		t.Errorf("intent %s, want none", got)
	}
}

func TestFuncsOfListAndMap(t *testing.T) {
	spec := funcsDeployment(t).Spec().Template().Spec()
	if i, d, ok := spec.Tolerations().Find(func(_ int, d *diecorev1.TolerationDieMut) bool { return d.Key().Get() == "y" }); !ok || i != 1 {
		t.Errorf("found %d %v", i, ok)
	} else {
		// what a mutable die's functions are called with, and return, is mutable
		d.Value().Set("v")
	}
	if got := spec.Tolerations().At(1).Value().Get(); got != "v" {
		t.Errorf("value %q, want v", got)
	}
	flags := spec.Containers().At("app").Args().Reduce("", func(s string, _ int, v *fields.StringValueMut) string { return s + v.Get() })
	if flags != "-vx-q" {
		t.Errorf("reduced to %q", flags)
	}
	limits := spec.Containers().At("app").Resources().Limits()
	got := maps.Collect(limits.Filter(func(k corev1.ResourceName, _ resource.Quantity) bool { return k == corev1.ResourceCPU }))
	if len(got) != 1 || got[corev1.ResourceCPU] != resource.MustParse("1") {
		t.Errorf("filtered %v", got)
	}
}

// Within an atomic stamp, removing what Filter returns is one change to an
// observer. A list map's and a map's keys can be removed as they are ranged
// over, and a list's indexes from the last to the first.
func TestFilterRemoveAtomic(t *testing.T) {
	type mut = *dieappsv1.DeploymentDieMut
	m := funcsDeployment(t)
	changes := 0
	die.ObserveMut(m, func(mut, die.Change[*dieappsv1.DeploymentDie]) { changes++ })
	_, err := die.StampMutAtomic(m, func(m mut) error {
		spec := m.Spec().Template().Spec()
		for name := range spec.Containers().Filter(func(c *diecorev1.ContainerDieMut) bool { return c.Name().Get() != "proxy" }) {
			spec.Containers().Remove(name)
		}
		for k := range m.Metadata().Labels().Filter(func(_, v string) bool { return v != "2" }) {
			m.Metadata().Labels().Remove(k)
		}
		var stale []int
		for i := range spec.Tolerations().Filter(func(_ int, d *diecorev1.TolerationDieMut) bool { return d.Key().Get() != "z" }) {
			stale = append(stale, i)
		}
		for _, i := range slices.Backward(stale) {
			spec.Tolerations().Remove(i)
		}
		return nil
	})
	dietesting.NoError(t, err)
	if changes != 1 {
		t.Errorf("observed %d changes, want 1", changes)
	}
	spec := m.Spec().Template().Spec()
	if got := spec.Containers().Keys(); !slices.Equal(got, []string{"proxy"}) {
		t.Errorf("containers %v", got)
	}
	if got := m.Metadata().Labels().Get(); !maps.Equal(got, map[string]string{"b": "2"}) {
		t.Errorf("labels %v", got)
	}
	if got := spec.Tolerations().Get(); len(got) != 1 || got[0].Key != "z" {
		t.Errorf("tolerations %v", got)
	}
}

// namesOf is generic code, which calls the functions with what All returns.
func namesOf[C, CD, K any](l die.ListMap[C, CD, K], fn func(K, CD) bool) []K {
	return fields.MapSeq(fields.FilterSeq(l.All(), fn), func(k K, _ CD) K { return k })
}

func TestGenericCodeTakesFuncs(t *testing.T) {
	got := namesOf(die.Immutable(funcsDeployment(t)).Spec().Template().Spec().Containers(), func(name string, _ *diecorev1.ContainerDie) bool { return name != "app" })
	if want := []string{"proxy", "log"}; !slices.Equal(got, want) {
		t.Errorf("names %v, want %v", got, want)
	}
}
