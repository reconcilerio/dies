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

package v1_test

import (
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// An element renamed through a jig is read and written by the name it has, and
// one with the name it had is another.
func TestRenameThroughAJig(t *testing.T) {
	object := func(containers string) string {
		return `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": {"containers": [` + containers + `]}}}}`
	}
	source := object(`{"name": "a", "image": "a:1", "f": 1}`)
	const renamed = `{"name": "b", "image": "b:1", "tty": true, "f": 1}, `
	want := object(renamed + `{"name": "a", "image": "new"}`)
	// what has no types is as Go encodes the container
	wantUntyped := object(renamed + `{"name": "a", "image": "new", "resources": {}}`)
	rename := func(t *testing.T, p *jigsv1.PodSpecableDieMut) {
		var saw []string
		l := p.Template().Spec().Containers()
		l.At("b").Image().DieObserve(func(v *die.StringValueMut, _ die.Change[*die.StringValue]) { saw = append(saw, v.Get()) })
		// the name isn't the first of what a stamp changes
		die.StampValue(l.At("a"), func(c *corev1.Container) { c.Name, c.TTY = "b", true })
		l.At("b").Image().Set("b:1")
		die.StampValue(p.Template().Spec(), func(s *corev1.PodSpec) {
			s.Containers = append(s.Containers, corev1.Container{Name: "a", Image: "new"})
		})
		if len(saw) != 2 || saw[0] != "a:1" || saw[1] != "b:1" {
			t.Errorf("saw %v", saw)
		}
	}
	t.Run("a die", func(t *testing.T) {
		d := dieappsv1.DeploymentBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(source)))
		p, _ := jigsv1.PodSpecableJig.MustHoldMut(d)
		rename(t, p)
		got, err := die.ReleaseJSON(d)
		assertJSON(t, got, err, want)
	})
	t.Run("an unstructured die", func(t *testing.T) {
		d := dieunstructured.Blank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(source)))
		p, _ := jigsv1.PodSpecableJig.MustHoldMut(d)
		rename(t, p)
		got, err := die.ReleaseJSON(d)
		assertJSON(t, got, err, wantUntyped)
	})
	t.Run("an object", func(t *testing.T) {
		u := &unstructured.Unstructured{}
		dietesting.NoError(t, u.UnmarshalJSON([]byte(source)))
		p, _, err := jigsv1.PodSpecableJig.HoldUnstructured(u)
		dietesting.NoError(t, err)
		rename(t, p)
		got, err := u.MarshalJSON()
		assertJSON(t, got, err, wantUntyped)
	})
}

// The same, of a list that a jig aggregates.
func TestRenameThroughAnAggregate(t *testing.T) {
	d := jigsv1.BatchBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(futureBatch)))
	w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
	w.Containers().At("extract").Name().Set("fetch")
	if got := w.Containers().At("fetch").Image().Get(); got != "extract:1" {
		t.Errorf("read %q", got)
	}
	w.Containers().At("fetch").Image().Set("fetch:1")
	w.Containers().Set(corev1.Container{Name: "extract", Image: "extract:2"})
	got, err := die.ReleaseJSON(d)
	assertJSON(t, got, err, `{"init": {"name": "prepare", "f": 4}, "containers": [
		{"name": "fetch", "image": "fetch:1", "tty": false, "f": 1},
		{"name": "load", "image": "load:1", "env": [{"name": "A", "value": "a", "f": 2}], "f": 3},
		{"name": "extract", "image": "extract:2"}
	]}`)
}

// A die of an element made before it was renamed is still of it, through any
// jig, and so is one of an element of a list within it.
func TestRenamedThroughAnEarlierDie(t *testing.T) {
	const container = `{"name": "load", "image": "load:1", "env": [{"name": "A", "value": "a", "f": 2}], "f": 1}`
	const want = `{"name": "store", "image": "store:1", "tty": true, "env": [{"name": "B", "value": "b", "f": 2}], "f": 1}`
	workload := func(containers string) string {
		return `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": ` + containers + `}}}`
	}
	rename := func(l *diecorev1.ContainerListMapMut) {
		c := l.At("load")
		c.Name().Set("store")
		c.Image().Set("store:1")
		env := c.Env().At("A")
		env.Name().Set("B")
		env.Value().Set("b")
		die.StampValue(c, func(c *corev1.Container) { c.TTY = true })
		if l.Has("load") || !l.Has("store") || c.Name().Get() != "store" || c.Env().Len() != 1 {
			t.Errorf("containers %+v", l.Get())
		}
	}
	untyped := func(t *testing.T, source string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		dietesting.NoError(t, u.UnmarshalJSON([]byte(source)))
		return u
	}
	for _, list := range []string{`{"containers": [%s]}`, `{"init": %s}`} {
		d := jigsv1.BatchBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(strings.ReplaceAll(list, "%s", container))))
		w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
		rename(w.Containers())
		got, err := die.ReleaseJSON(d)
		assertJSON(t, got, err, strings.ReplaceAll(list, "%s", want))
	}
	for _, list := range []string{`{"containers": [%s]}`, `{"initContainers": [%s]}`} {
		d := dieappsv1.DeploymentBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(workload(strings.ReplaceAll(list, "%s", container)))))
		w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
		rename(w.Containers())
		got, err := die.ReleaseJSON(d)
		assertJSON(t, got, err, workload(strings.ReplaceAll(list, "%s", want)))
	}
	u := untyped(t, workload(`{"containers": [`+container+`]}`))
	p, _, err := jigsv1.PodSpecableJig.HoldUnstructured(u)
	dietesting.NoError(t, err)
	rename(p.Template().Spec().Containers())
	got, err := u.MarshalJSON()
	assertJSON(t, got, err, workload(`{"containers": [`+want+`]}`))
}

// So is one within an element found by its index, but not once another element
// is there.
func TestRenamedWithinAnAtomicList(t *testing.T) {
	d := futureBatchDie(t)
	env := d.Containers().At(1).Env().At("A")
	env.Name().Set("B")
	d.Containers().At(1).Image().Set("load:2")
	env.Value().Set("b")
	got, err := die.ReleaseJSON(d.Containers().At(1))
	assertJSON(t, got, err, `{"name": "load", "image": "load:2", "env": [{"name": "B", "value": "b", "f": 2}], "f": 3}`)

	d.Containers().Set(d.Containers().At(0), d.Containers().At(0))
	d.Containers().At(1).Env().At("B").Value().Set("other")
	env.Value().Set("a")
	if got := d.Containers().At(1).Env().Keys(); len(got) != 2 {
		t.Errorf("env %v of another container", got)
	}
}

// A stamp that fails undoes a rename, and what it led to.
func TestAFailedStampUndoesARenameThroughAJig(t *testing.T) {
	d := futureBatchDie(t)
	w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
	was := w.Containers().At("load")
	if _, err := d.DieStampAtomic(func(*jigsv1.BatchDieMut) error {
		was.Name().Set("store")
		return errors.New("no")
	}); err == nil {
		t.Fatal("the stamp didn't fail")
	}
	was.Image().Set("load:2")
	got, err := die.ReleaseJSON(d.Containers().At(1))
	assertJSON(t, got, err, `{"name": "load", "image": "load:2", "env": [{"name": "A", "value": "a", "f": 2}], "f": 3}`)
}
