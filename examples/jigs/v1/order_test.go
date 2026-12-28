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
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	corev1 "k8s.io/api/core/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// An order given to a list that a jig aggregates is that of each of its source
// lists, whose elements stay in the list they're in.
func TestOrderThroughAnAggregate(t *testing.T) {
	const source = `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": {
		"containers": [{"name": "a", "f": 1}, {"name": "b"}],
		"initContainers": [{"name": "c"}, {"name": "d", "f": 2}, {"name": "e", "image": "e:1"}]}}}}`
	const want = `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": {
		"containers": [{"name": "b"}, {"name": "a", "f": 1}],
		"initContainers": [{"name": "e", "image": "e:2"}, {"name": "d", "f": 2}]}}}}`
	reorder := func(w *jigsv1.WorkloadDieMut) {
		die.StampValue(w, func(r *jigsv1.Workload) {
			slices.Reverse(r.Containers)
			r.Containers[0].Image = "e:2"
			r.Containers = slices.DeleteFunc(r.Containers, func(c corev1.Container) bool { return c.Name == "c" })
		})
	}

	d := dieappsv1.DeploymentDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(source)))
	w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
	reorder(w)
	got, err := die.ReleaseJSON(d)
	assertJSON(t, got, err, want)

	u := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(u, []byte(source)))
	w, _ = jigsv1.WorkloadJig.MustHoldMut(u)
	reorder(w)
	got, err = die.ReleaseJSON(u)
	assertJSON(t, got, err, want)

	o := &unstructured.Unstructured{}
	dietesting.NoError(t, o.UnmarshalJSON([]byte(source)))
	w, _ = jigsv1.WorkloadJig.MustHoldUnstructured(o)
	reorder(w)
	got, err = o.MarshalJSON()
	assertJSON(t, got, err, want)
}

// A new element is put where it was given in an atomic list.
func TestInsertThroughAnAggregate(t *testing.T) {
	d := jigsv1.BatchDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(`{"containers": [{"name": "a", "f": 1}, {"name": "b", "f": 2}]}`)))
	w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
	die.StampValue(w, func(r *jigsv1.Workload) {
		r.Containers = slices.Insert(r.Containers, 1, corev1.Container{Name: "n"})
	})
	got, err := die.ReleaseJSON(d)
	assertJSON(t, got, err, `{"containers": [{"name": "a", "f": 1}, {"name": "n"}, {"name": "b", "f": 2}]}`)
}
