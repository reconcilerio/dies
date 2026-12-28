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
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func assertDuplicate(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "has more than one element") {
		t.Errorf("%s: error %v, want a duplicate key refused", name, err)
	}
}

// assertDuplicatePanics asserts that a write refuses a duplicate key, as a
// mistake in the code: it panics.
func assertDuplicatePanics(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		r := recover()
		err, _ := r.(error)
		assertDuplicate(t, name, err)
	}()
	fn()
}

// Content with a key twice is held as it is where it's fed, but a write may not
// repeat a key, nor may a feed of an element: that is a mistake in the code,
// which panics.
func TestWritesMayNotDuplicateKeys(t *testing.T) {
	dup := &corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "a"}, {Name: "app", Image: "b"}}}

	pod := diecorev1.PodSpecDieBlank.DieMutable()
	for name, feed := range map[string]func(d *diecorev1.PodSpecDieMut) error{
		"feeding a root": func(d *diecorev1.PodSpecDieMut) error { die.Feed(d, dup); return nil },
		"feeding JSON": func(d *diecorev1.PodSpecDieMut) error {
			return die.FeedJSON(d, []byte(`{"containers": [{"name": "app"}, {"name": "app", "image": "b"}]}`))
		},
		"decoding": func(d *diecorev1.PodSpecDieMut) error {
			return json.Unmarshal([]byte(`{"containers": [{"name": "app"}, {"name": "app", "image": "b"}]}`), d)
		},
		"feeding a die within another": func(d *diecorev1.PodSpecDieMut) error {
			t := diecorev1.PodTemplateSpecDieBlank.DieMutable()
			die.Feed(t.Spec(), dup)
			d.Containers().Replace(t.Spec().Containers())
			return nil
		},
	} {
		d := diecorev1.PodSpecDieBlank.DieMutable()
		dietesting.NoError(t, feed(d))
		if got := d.Containers(); got.Len() != 1 || len(got.Get()) != 2 || got.At("app").Image().Get() != "b" {
			t.Errorf("%s: containers %+v", name, got.Get())
		}
	}
	assertDuplicatePanics(t, "stamping the value", func() {
		die.StampValue(pod, func(r *corev1.PodSpec) {
			r.Containers = dup.Containers
		})
	})
	if pod.Containers().Len() != 0 {
		t.Errorf("a refused write changed the die: %+v", die.Release(pod))
	}

	d := dieappsv1.DeploymentDieBlank.DieMutable()
	// an element isn't renamed, to another's key or any other
	d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1")
	d.Spec().Template().Spec().Containers().At("sidecar").Image().Set("proxy:1")
	assertLocked(t, "renaming by the key field", "name", func() {
		d.Spec().Template().Spec().Containers().At("sidecar").DieMut().Name().Set("app")
	})
	assertLocked(t, "feeding an element", "name", func() {
		die.Feed(d.Spec().Template().Spec().Containers().At("sidecar"), &corev1.Container{Name: "app"})
	})
	if got := d.Spec().Template().Spec().Containers().Keys(); len(got) != 2 || got[0] != "app" || got[1] != "sidecar" {
		t.Errorf("a refused write changed the die: %v", got)
	}

	// a key left to its default and the default set are the same key
	c := diecorev1.ContainerDieBlank.DieMutable()
	assertDuplicatePanics(t, "a defaulted key", func() {
		die.StampValue(c, func(r *corev1.Container) {
			r.Ports = []corev1.ContainerPort{{ContainerPort: 80}, {ContainerPort: 80, Protocol: corev1.ProtocolTCP}}
		})
	})

	// distinct keys are fine, and reads of a die can't fail
	die.Feed(pod, &corev1.PodSpec{Containers: []corev1.Container{{Name: "app"}, {Name: "sidecar"}}})
	if !pod.Containers().Has("app") || pod.Containers().At("sidecar").Image().Get() != "" {
		t.Errorf("containers %v", pod.Containers().Keys())
	}
}
