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
	"fmt"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

const keyedDeployment = `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": {
	"initContainers": [{"name": "i", "image": "i:1", "f": 3}],
	"containers": [{"name": "a", "image": "a:1", "f": 1}, {"name": "x", "image": "x:1", "f": 2}]
}}}}`

func assertNameLocked(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		if r := fmt.Sprint(recover()); !strings.Contains(r, "found by its name, so writing through it can't change it") {
			t.Errorf("panicked with %v", r)
		}
	}()
	fn()
}

// An element's key is locked through a jig, of whatever source, including one
// that shows a list without keys as a list map.
func TestKeysAreLockedThroughAJig(t *testing.T) {
	check := func(t *testing.T, w *jigsv1.WorkloadDieMut, name string, release func() ([]byte, error)) {
		t.Helper()
		was, err := release()
		dietesting.NoError(t, err)
		c := w.Containers().At(name)
		assertNameLocked(t, func() { c.DieMut().Name().Set("b") })
		assertNameLocked(t, func() { die.StampValue(c, func(c *corev1.Container) { c.TTY, c.Name = true, "b" }) })
		got, err := release()
		assertJSON(t, got, err, string(was))
	}
	t.Run("a die", func(t *testing.T) {
		d := dieappsv1.DeploymentDieBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(keyedDeployment)))
		w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
		for _, name := range []string{"a", "i"} {
			check(t, w, name, func() ([]byte, error) { return die.ReleaseJSON(d) })
		}
	})
	t.Run("an unstructured die", func(t *testing.T) {
		d := dieunstructured.Blank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(keyedDeployment)))
		w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
		check(t, w, "a", func() ([]byte, error) { return die.ReleaseJSON(d) })
	})
	t.Run("an object", func(t *testing.T) {
		u := &unstructured.Unstructured{}
		dietesting.NoError(t, u.UnmarshalJSON([]byte(keyedDeployment)))
		w, _, err := jigsv1.WorkloadJig.HoldUnstructured(u)
		dietesting.NoError(t, err)
		check(t, w, "a", u.MarshalJSON)
	})
	t.Run("a list without keys", func(t *testing.T) {
		d := futureBatchDie(t)
		w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
		check(t, w, "load", func() ([]byte, error) { return die.ReleaseJSON(d) })
		// which the list itself doesn't have
		d.Containers().At(1).Name().Set("store")
		if !w.Containers().Has("store") {
			t.Errorf("containers %v", w.Containers().Keys())
		}
	})
}

// Removing an element through a jig and setting it, as it is, changes nothing:
// of a jig that combines several lists, it goes back to the one it's from.
func TestRemoveAndSetThroughAJig(t *testing.T) {
	for _, name := range []string{"a", "x", "i"} {
		d := dieappsv1.DeploymentDieBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(keyedDeployment)))
		w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
		w.Containers().At(name).TTY().Set(true)
		was, apply := die.MustReleaseJSON(d), die.MustReleaseApplyPatch(d)
		w.Containers().Set(w.Containers().Remove(name))
		got, err := die.ReleaseJSON(d)
		assertJSON(t, got, err, string(was))
		got, err = die.ReleaseApplyPatch(d)
		assertJSON(t, got, err, string(apply))
	}

	// an object has no intent to keep an element's place, so it goes last
	u := &unstructured.Unstructured{}
	dietesting.NoError(t, u.UnmarshalJSON([]byte(keyedDeployment)))
	p, _, err := jigsv1.PodSpecableJig.HoldUnstructured(u)
	dietesting.NoError(t, err)
	l := p.Template().Spec().Containers()
	l.Set(l.Remove("x"))
	got, err := u.MarshalJSON()
	assertJSON(t, got, err, keyedDeployment)
	l.Set(l.Remove("a"))
	if got := l.Keys(); len(got) != 2 || got[0] != "x" || got[1] != "a" {
		t.Errorf("keys %v", got)
	}
}

// Renamed elements go back to the list each is from.
func TestRenameThroughAJig(t *testing.T) {
	const want = `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": {
		"initContainers": [{"name": "j", "image": "i:1", "f": 3}],
		"containers": [{"name": "x", "image": "x:1", "f": 2}, {"name": "b", "image": "a:2", "f": 1}]
	}}}}`
	d := dieappsv1.DeploymentDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(keyedDeployment)))
	w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
	l := w.Containers()
	i, a := l.Remove("i"), l.Remove("a")
	i.Name().Set("j")
	a.Name().Set("b")
	a.Image().Set("a:2")
	l.Set(a)
	l.Set(i)
	got, err := die.ReleaseJSON(d)
	assertJSON(t, got, err, want)
}

// A stamp that fails puts back what was removed through a jig.
func TestAFailedStampUndoesARemoveThroughAJig(t *testing.T) {
	d := futureBatchDie(t)
	w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
	if _, err := d.DieStampAtomic(func(*jigsv1.BatchDieMut) error {
		c := w.Containers().Remove("load")
		c.Name().Set("store")
		w.Containers().Set(c)
		return errors.New("no")
	}); err == nil {
		t.Fatal("the stamp didn't fail")
	}
	got, err := die.ReleaseJSON(d)
	assertJSON(t, got, err, futureBatch)
}
