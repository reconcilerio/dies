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
	"reflect"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/jigs"
	"reconciler.io/dies/v2/die/jsonpath"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A location within every element is observed in each: only a change there,
// not elsewhere in the element, calls the observer.
func TestAtEachField(t *testing.T) {
	var log []string
	expect := func(want ...string) {
		t.Helper()
		if !slices.Equal(log, want) {
			t.Errorf("observed %q, want %q", log, want)
		}
		log = nil
	}
	m := dieappsv1.DeploymentDieBlank.DieMutable()
	m.Spec().Template().Spec().Containers().At("old").Image().Set("old:1")
	pod := m.Spec().Template().Spec()
	pod.DieObserveAt(pod.Containers().AtEach().Image(), func(i *die.StringValueMut, c die.Change[*die.StringValue]) {
		log = append(log, fmt.Sprintf("%s %q to %q", i.DiePath(), c.Before.Get(), c.After.Get()))
	})
	containers := pod.Containers()
	containers.At("app").Args().AppendValue("x") // added, with no image
	expect()
	containers.At("app").Image().Set("app:1")
	expect(`.spec.template.spec.containers[name=app].image "" to "app:1"`)
	containers.At("app").Image().Set("app:1")
	containers.At("app").Command().AppendValue("y")
	expect()
	containers.Remove("old")
	expect(`.spec.template.spec.containers[name=old].image "old:1" to ""`)

	// a copy of the die it is registered on observes its own
	c := pod.DieImmutable().DieMutable()
	c.Containers().At("app").Image().Set("app:2")
	expect(`.containers[name=app].image "app:1" to "app:2"`)
	if got := containers.At("app").Image().Get(); got != "app:1" {
		t.Errorf("the copied die has image %q", got)
	}
}

// A path may pass through the elements of several lists.
func TestAtEachNested(t *testing.T) {
	var log []string
	m := dieappsv1.DeploymentDieBlank.DieMutable()
	containers := m.Spec().Template().Spec().Containers()
	m.DieObserveAt(containers.AtEach().Ports().AtEach(), func(p *diecorev1.ContainerPortDieElemMut, c die.Change[*diecorev1.ContainerPortDie]) {
		log = append(log, fmt.Sprintf("%s %t to %t", p.DiePath()[4:], die.Has(c.Before), die.Has(c.After)))
	})
	port := diecorev1.ContainerPortDieKey{ContainerPort: 80, Protocol: "TCP"}
	containers.At("a").Image().Set("a") // no ports
	containers.At("a").Ports().At(port).Name().Set("http")
	containers.At("b").Ports().At(port).Name().Set("web")
	containers.At("a").Ports().At(port).Name().Set("www")
	containers.Remove("b")
	want := []string{
		"[name=a].ports[containerPort=80,protocol=TCP] false to true",
		"[name=b].ports[containerPort=80,protocol=TCP] false to true",
		"[name=a].ports[containerPort=80,protocol=TCP] true to true",
		"[name=b].ports[containerPort=80,protocol=TCP] true to false",
	}
	if !slices.Equal(log, want) {
		t.Errorf("observed\n%s\nwant\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
	if got := die.Observers(m)[0].Target.String(); got != ".spec.template.spec.containers[*].ports[*]" {
		t.Errorf("target %s", got)
	}
}

// It is a location to observe, of no one element.
func TestAtEachOnlyObserves(t *testing.T) {
	m := dieappsv1.DeploymentDieBlank.DieMutable()
	m.Spec().Template().Spec().Containers().At("app").Image().Set("app")
	each := m.Spec().Template().Spec().Containers().AtEach()
	for name, fn := range map[string]func(){
		"read":          func() { each.Image().Get() },
		"has":           func() { each.Image().Has() },
		"die has":       func() { die.Has(each) },
		"write":         func() { each.Image().Set("x") },
		"clear":         func() { each.Image().Clear() },
		"list write":    func() { each.Args().SetValue("x") },
		"element write": func() { each.Env().At("x").Value().Set("y") },
		"remove":        func() { each.Env().Remove("x") },
		"replace":       func() { each.Env().Replace(m.Spec().Template().Spec().Containers().At("app").Env()) },
		"release":       func() { die.Release(each) },
		"feed":          func() { die.Feed(each, nil) },
		"immutable":     func() { each.DieImmutable() },
		"read only":     func() { each.DieReadOnly().Image().Get() },
		"locations":     func() { die.Locations(each)[0].Image().Set("app"); each.Image().Get() },
		"bind": func() {
			jigs.NewJig(diecorev1.ContainerDieBlank).MustClamp(dieappsv1.DeploymentDieBlank,
				jigs.Bind(diecorev1.ContainerDieBlank.Image(), dieappsv1.DeploymentDieBlank.Spec().Template().Spec().Containers().AtEach().Image()))
		},
		"stamp value": func() { die.StampValue(each, func(c *diecorev1.Container) { c.Image = "x" }) },
		"jsonpath": func() {
			if _, err := jsonpath.FindValues[string](each, ".image"); err != nil {
				panic(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) { panicsWith(t, "every element", fn) })
	}
	if got := m.Spec().Template().Spec().Containers().Len(); got != 1 || len(die.Observers(m)) != 0 {
		t.Errorf("%d containers and %d observers after", got, len(die.Observers(m)))
	}
}

// What a location within each element reads doesn't depend on how the element
// was written: fed or not, present and empty included.
func TestAtEachPresence(t *testing.T) {
	var log []string
	m := dieappsv1.DeploymentDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedYAML(m, []byte(`{spec: {template: {spec: {containers: [{name: fed, args: []}, {name: bare}]}}}}`)))
	containers := m.Spec().Template().Spec().Containers()
	m.DieObserveAt(containers.AtEach().Args(), func(a *die.StringItemsMut, c die.Change[*die.StringItems]) {
		log = append(log, fmt.Sprintf("%s %t%v to %t%v", a.DiePath()[4:], c.Before.Has(), c.Before.Get(), c.After.Has(), c.After.Get()))
	})
	containers.At("bare").Args().Empty()
	containers.At("fed").Args().Clear()
	containers.At("new").Args().Empty()
	containers.At("set").Args().SetValue("x")
	containers.At("set").Args().AppendValue("y")
	m.Spec().Template().Spec().Containers().Clear()
	want := []string{
		"[name=bare].args false[] to true[]",
		"[name=fed].args true[] to false[]",
		"[name=new].args false[] to true[]",
		"[name=set].args false[] to true[x]",
		"[name=set].args true[x] to true[x y]",
		"[name=bare].args true[] to false[]",
		"[name=new].args true[] to false[]",
		"[name=set].args true[x y] to false[]",
	}
	if !slices.Equal(log, want) {
		t.Errorf("observed\n%s\nwant\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
}

// Values are those present, of each element, or of a location as it is.
func TestValues(t *testing.T) {
	pod := diecorev1.PodDieBlank.DieStamp(func(m *diecorev1.PodDieMut) {
		cs := m.Spec().Containers()
		cs.At("a").Image().Set("a:1")
		cs.At("a").Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: 80, Protocol: "TCP"}).Name().Set("http")
		cs.At("b").Args().AppendValue("x")
		cs.At("c").Image().Set("c:1")
		cs.At("c").Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: 90, Protocol: "TCP"}).Name().Set("admin")
		cs.At("c").SecurityContext().RunAsUser().Set(0)
	}).Spec()
	each := pod.Containers().AtEach()
	for name, c := range map[string]struct{ got, want any }{
		"fields":          {die.Values(each.Image()), []string{"a:1", "c:1"}},
		"lists":           {die.Values(each.Args()), [][]string{{"x"}}},
		"elements":        {die.Values(each), pod.Containers().Get()},
		"nested":          {len(die.Values(each.Ports().AtEach())), 2},
		"nested fields":   {die.Values(each.Ports().AtEach().Name()), []string{"http", "admin"}},
		"optional":        {*die.Values(each.SecurityContext().RunAsUser())[0], int64(0)},
		"none":            {die.Values(each.WorkingDir()), []string{}},
		"no list":         {die.Values(pod.InitContainers().AtEach().Image()), []string{}},
		"one":             {die.Values(pod.Containers().At("a").Image()), []string{"a:1"}},
		"one absent":      {die.Values(pod.Containers().At("b").Image()), []string{}},
		"one list":        {len(die.Values(pod.Containers())), 1},
		"a mutable die's": {die.Values(pod.DieMutable().Containers().AtEach().Image()), []string{"a:1", "c:1"}},
		"root":            {len(die.Values(diecorev1.PodDieBlank)), 1},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: got %#v, want %#v", name, c.got, c.want)
		}
	}
	// they are copies
	die.Values(each.Args())[0][0] = "y"
	if got := pod.Containers().At("b").Args().Get()[0]; got != "x" {
		t.Errorf("the die's args changed to %s", got)
	}
}

// Locations are live, and in each element whether or not it has a value.
func TestLocations(t *testing.T) {
	pod := diecorev1.PodDieBlank.DieMutable().Spec()
	pod.Containers().At("a").ImagePullPolicy().Set(corev1.PullNever)
	pod.Containers().At("b").Image().Set("b")
	each := pod.Containers().AtEach()
	for _, p := range die.Locations(each.ImagePullPolicy()) {
		p.Set(corev1.PullAlways)
	}
	if got := die.Values(each.ImagePullPolicy()); !slices.Equal(got, []corev1.PullPolicy{corev1.PullAlways, corev1.PullAlways}) {
		t.Errorf("policies %q", got)
	}
	// elements can be removed while ranging
	for _, c := range die.Locations(each) {
		if c.Name().Get() == "a" {
			pod.Containers().Remove("a")
		}
	}
	if got := pod.Containers().Keys(); !slices.Equal(got, []string{"b"}) {
		t.Errorf("containers %q", got)
	}
	one := pod.Containers().At("b").Image()
	if ls := die.Locations(one); len(ls) != 1 || ls[0].DiePath().String() != one.DiePath().String() || ls[0].Get() != "b" {
		t.Errorf("one location's are %v", ls)
	}
}

// A jig binds what every element of a source's list has: the env of every
// container is one list, each variable read, written and removed where it is.
func TestAtEachInAJig(t *testing.T) {
	jig := jigs.NewJig(diecorev1.ContainerDieBlank).MustClamp(diecorev1.PodDieBlank,
		jigs.BindAll(diecorev1.ContainerDieBlank.Env(), jigs.Each(diecorev1.PodDieBlank.Spec().Containers().AtEach().Env())))
	pod := diecorev1.PodDieBlank.DieMutable()
	cs := pod.Spec().Containers()
	cs.At("a").Env().At("A").Value().Set("1")
	cs.At("b").Env().At("B").Value().Set("2")
	all, _ := jig.MustHoldMut(pod)
	if got := die.Values(all.Env().AtEach().Name()); !slices.Equal(got, []string{"A", "B"}) {
		t.Errorf("env %q", got)
	}

	// the jig's own list has every element too, to observe
	var log []string
	all.DieObserveAt(all.Env().AtEach().Value(), func(v *die.StringValueMut, c die.Change[*die.StringValue]) {
		log = append(log, fmt.Sprintf("%s %s to %s", v.DiePath(), c.Before.Get(), c.After.Get()))
	})
	all.Env().At("B").Value().Set("3")
	all.Env().Remove("A")
	if want := []string{".env[name=B].value 2 to 3", ".env[name=A].value 1 to "}; !slices.Equal(log, want) {
		t.Errorf("observed %q, want %q", log, want)
	}
	if got := cs.At("b").Env().At("B").Value().Get(); got != "3" || cs.At("a").Env().Len() != 0 {
		t.Errorf("the pod has B=%s and %d variables of a", got, cs.At("a").Env().Len())
	}
	if intent := die.Intent(all); !strings.Contains(intent, "B") {
		t.Errorf("the jig's intent is %q", intent)
	}
	// which container it would go to is unknown
	panicsWith(t, "no source list takes new elements", func() { all.Env().At("C").Value().Set("4") })
}

// One of every element is each that has it, as AllIn's matches are.
func TestOneAtEachInAJig(t *testing.T) {
	spec := dieappsv1.DeploymentDieBlank.Spec().Template().Spec()
	jig := jigs.NewJig(jigsv1.WorkloadDieBlank).MustClamp(dieappsv1.DeploymentDieBlank,
		jigs.BindAll(jigsv1.WorkloadDieBlank.Containers(),
			jigs.One(spec.Containers().AtEach()), jigs.One(spec.InitContainers().AtEach())))
	d := dieappsv1.DeploymentDieBlank.DieMutable()
	d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1")
	d.Spec().Template().Spec().InitContainers().At("init").Image().Set("init:1")
	w, _ := jig.MustHoldMut(d)
	for _, image := range die.Locations(w.Containers().AtEach().Image()) {
		image.Set(strings.Replace(image.Get(), ":1", ":2", 1))
	}
	got := append(die.Values(d.Spec().Template().Spec().Containers().AtEach().Image()), die.Values(d.Spec().Template().Spec().InitContainers().AtEach().Image())...)
	if want := []string{"app:2", "init:2"}; !slices.Equal(got, want) {
		t.Errorf("images %q, want %q", got, want)
	}
}

// Scopes take the intent in every element there is any for, removed ones
// included.
func TestAtEachScopes(t *testing.T) {
	d := dieappsv1.DeploymentDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedYAML(d, []byte(`{apiVersion: apps/v1, kind: Deployment, metadata: {name: web, labels: {a: "1", b: "1"}}, spec: {template: {spec: {containers: [{name: app, image: "app:1"}, {name: old, image: "old:1"}]}}}}`)))
	cs := d.Spec().Template().Spec().Containers()
	cs.At("app").Image().Set("app:2")
	cs.At("app").Args().SetValue("x")
	cs.At("new").Image().Set("new:1")
	cs.At("new").Env().At("A").Value().Set("1")
	cs.Remove("old")
	d.Metadata().Labels().Set("a", "2")
	d.Metadata().Labels().Remove("b")
	d.Metadata().Annotations().Set("c", "3")
	each := cs.AtEach()
	for name, c := range map[string]struct {
		scope die.Scope
		want  string
	}{
		"only images": {die.Only(each.Image()),
			`{"spec":{"template":{"spec":{"$setElementOrder/containers":[{"name":"app"},{"name":"new"}],"containers":[{"image":"app:2","name":"app"},{"image":"new:1","name":"new"}]}}}}`},
		"only nested": {die.Only(each.Env().AtEach()),
			`{"spec":{"template":{"spec":{"$setElementOrder/containers":[{"name":"app"},{"name":"new"}],"containers":[{"env":[{"name":"A","value":"1"}],"name":"new"}]}}}}`},
		"only labels": {die.Only(d.Metadata().Labels().AtEach()),
			`{"metadata":{"labels":{"a":"2","b":null}}}`},
		"except labels and containers": {die.Except(d.Metadata().Labels().AtEach(), each),
			`{"metadata":{"annotations":{"c":"3"}}}`},
		"only elements": {die.Only(each),
			`{"spec":{"template":{"spec":{"$setElementOrder/containers":[{"name":"app"},{"name":"new"}],"containers":[{"args":["x"],"image":"app:2","name":"app"},{"env":[{"name":"A","value":"1"}],"image":"new:1","name":"new"},{"$patch":"delete","name":"old"}]}}}}`},
	} {
		if got := string(die.MustReleaseStrategicMergePatch(d, c.scope)); got != c.want {
			t.Errorf("%s: patch\n%s\nwant\n%s", name, got, c.want)
		}
	}
	images := func() string { return string(die.MustReleaseApplyPatch(d, die.Only(each.Image()))) }
	want := `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web"},"spec":{"template":{"spec":{"containers":[{"image":"app:2","name":"app"},{"image":"new:1","name":"new"}]}}}}`
	if got := images(); got != want {
		t.Errorf("apply\n%s\nwant\n%s", got, want)
	}
	// one set whole is intent for the element, as it is of an element by key
	cs.SetValue(corev1.Container{Name: "whole", Image: "whole:1"})
	if got := images(); got != want {
		t.Errorf("apply with an element set whole\n%s\nwant\n%s", got, want)
	}
}

// Every entry of a map is one of its values.
func TestAtEachOfAMap(t *testing.T) {
	m := diecorev1.PodDieBlank.DieMutable()
	labels := m.Metadata().Labels()
	labels.Set("b", "2")
	labels.Set("a", "1")
	if got := die.Values(labels.AtEach()); !slices.Equal(got, []string{"1", "2"}) {
		t.Errorf("values %q, want them by key", got)
	}
	var log []string
	m.DieObserveAt(labels.AtEach(), func(v *die.StringValueMut, c die.Change[*die.StringValue]) {
		log = append(log, fmt.Sprintf("%s %q %t to %q %t", v.DiePath(), c.Before.Get(), c.Before.Has(), c.After.Get(), c.After.Has()))
	})
	labels.Set("a", "")
	labels.Set("c.d/e]", "3")
	labels.Remove("b")
	m.Metadata().Name().Set("web")
	want := []string{
		`.metadata.labels["a"] "1" true to "" true`,
		`.metadata.labels["c.d/e]"] "" false to "3" true`,
		`.metadata.labels["b"] "2" true to "" false`,
	}
	if !slices.Equal(log, want) {
		t.Errorf("observed\n%s\nwant\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
	for _, v := range die.Locations(labels.AtEach()) {
		v.Set("x")
	}
	if got := labels.Get(); !reflect.DeepEqual(got, map[string]string{"a": "x", "c.d/e]": "x"}) {
		t.Errorf("labels %v", got)
	}

	// within every element, of a named key type
	c := m.Spec().Containers().At("app").Resources()
	c.Limits().Set(corev1.ResourceCPU, resource.MustParse("1"))
	c.Limits().Set(corev1.ResourceMemory, resource.MustParse("1Gi"))
	limits := die.Values(m.DieImmutable().Spec().Containers().AtEach().Resources().Limits().AtEach())
	if len(limits) != 2 || limits[0].String() != "1" || limits[1].String() != "1Gi" {
		t.Errorf("limits %v", limits)
	}
	if got := die.Values(diecorev1.PodDieBlank.Metadata().Labels().AtEach()); len(got) != 0 {
		t.Errorf("no labels are %q", got)
	}
	panicsWith(t, "every element", func() { labels.AtEach().Get() })
	panicsWith(t, "every element", func() { labels.AtEach().Set("x") })
}
