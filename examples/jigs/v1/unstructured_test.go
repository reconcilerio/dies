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
	"encoding/json"
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

func unstructuredFromJSON(t *testing.T, s string) *unstructured.Unstructured {
	t.Helper()
	u := &unstructured.Unstructured{}
	if err := json.Unmarshal([]byte(s), &u.Object); err != nil {
		t.Fatal(err)
	}
	return u
}

func assertObject(t *testing.T, u *unstructured.Unstructured, want string) {
	t.Helper()
	got, _ := json.Marshal(u.Object)
	assertJSON(t, got, nil, want)
}

// A kind with no Go types: the jig works on the part it knows, and the rest,
// including fields its types don't know inside the parts it changes, is kept.
func TestStructuredJigOfAnUnstructuredObject(t *testing.T) {
	u := unstructuredFromJSON(t, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web"},
		"spec": {
			"replicas": 3,
			"rollout": {"strategy": "canary"},
			"template": {"spec": {"containers": [{
				"name": "app", "image": "app:1",
				"ports": [{"containerPort": 8080}],
				"futureField": {"from": "a newer API"}
			}]}}
		}
	}`)
	ps, ok := jigsv1.PodSpecableJig.MustHoldUnstructured(u)
	if !ok {
		t.Fatal("no jig of an unknown kind")
	}

	// reads are typed
	app := ps.Template().Spec().Containers().At("app")
	if app.Image().Get() != "app:1" || ps.Metadata().Name().Get() != "web" {
		t.Errorf("read image %q, name %q", app.Image().Get(), ps.Metadata().Name().Get())
	}
	// the port has no protocol; its default still identifies it
	app.Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: 8080}).Name().Set("http")

	injectSidecar(ps)

	assertObject(t, u, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web"},
		"spec": {
			"replicas": 3,
			"rollout": {"strategy": "canary"},
			"template": {
				"metadata": {"annotations": {"sidecar.example.dev/injected": "true"}},
				"spec": {"containers": [
					{
						"name": "app", "image": "app:1",
						"ports": [{"containerPort": 8080, "name": "http"}],
						"futureField": {"from": "a newer API"}
					},
					{"name": "sidecar", "image": "proxy:1"}
				]}
			}
		}
	}`)
}

func TestUnstructuredBindingsByKind(t *testing.T) {
	u := unstructuredFromJSON(t, `{"apiVersion": "batch/v1", "kind": "CronJob", "metadata": {"name": "nightly"}}`)
	ps, _ := jigsv1.PodSpecableJig.MustHoldUnstructured(u)
	injectSidecar(ps)
	containers, found, _ := unstructured.NestedSlice(u.Object, "spec", "jobTemplate", "spec", "template", "spec", "containers")
	if !found || len(containers) != 1 {
		t.Errorf("containers %v", containers)
	}
	if _, found, _ := unstructured.NestedFieldNoCopy(u.Object, "spec", "template"); found {
		t.Errorf("a CronJob uses its own bindings, not the fallback")
	}
}

// The ServiceBinding aggregate works on unstructured workloads too.
func TestAggregateOfAnUnstructuredObject(t *testing.T) {
	u := unstructuredFromJSON(t, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"spec": {"template": {"spec": {
			"containers": [{"name": "app"}],
			"initContainers": [{"name": "migrate", "futureField": true}]
		}}}
	}`)
	w, _ := jigsv1.WorkloadJig.MustHoldUnstructured(u)
	if got := w.Containers().Keys(); !reflect.DeepEqual(got, []string{"app", "migrate"}) {
		t.Errorf("containers %v", got)
	}
	for _, name := range w.Containers().Keys() {
		w.Containers().At(name).VolumeMounts().At("/bindings/db").Name().Set("db")
	}
	w.Volumes().At("db").Secret().SecretName().Set("db-credentials")
	assertObject(t, u, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"spec": {"template": {"spec": {
			"containers": [{"name": "app", "volumeMounts": [{"mountPath": "/bindings/db", "name": "db"}]}],
			"initContainers": [{"name": "migrate", "futureField": true, "volumeMounts": [{"mountPath": "/bindings/db", "name": "db"}]}],
			"volumes": [{"name": "db", "secret": {"secretName": "db-credentials"}}]
		}}}
	}`)
	// adding an element that could go to either list: a fact of the jig
	assertPanicsWith(t, "ambiguous", func() {
		w.Containers().At("new").Image().Set("x")
	})
}

// A key a list repeats reads as the last element with it, as in a typed die.
func TestUnstructuredKeysCanRepeat(t *testing.T) {
	u := unstructuredFromJSON(t, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"spec": {"template": {"spec": {"containers": [{"name": "app"}, {"name": "app", "image": "last"}]}}}
	}`)
	w, _ := jigsv1.PodSpecableJig.MustHoldUnstructured(u)
	if got := w.Template().Spec().Containers(); got.Len() != 1 || got.At("app").Image().Get() != "last" {
		t.Errorf("containers %v", got.Get())
	}
}

// A typed jig over an unstructured die records what it writes as intent on
// the die, so it has exact patches, for a kind with no Go types.
func TestStructuredJigOfAnUnstructuredDie(t *testing.T) {
	stamped := dieunstructured.Blank.DieStamp(func(d *dieunstructured.ObjectMut) {
		dietesting.NoError(t, die.FeedUnstructured(d, unstructuredFromJSON(t, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web"},
		"spec": {
			"replicas": 3,
			"template": {"spec": {"containers": [{
				"name": "app", "image": "app:1",
				"ports": [{"containerPort": 8080}],
				"futureField": {"from": "a newer API"}
			}]}}
		}
	}`)))
	})
	d := stamped.DieMutable()

	ps, ok := jigsv1.PodSpecableJig.MustHoldMut(d)
	if !ok {
		t.Fatal("no jig of an unstructured die")
	}
	if got := ps.Template().Spec().Containers().At("app").Image().Get(); got != "app:1" {
		t.Errorf("image %q", got)
	}
	ps.Template().Spec().Containers().At("app").Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: 8080}).Name().Set("http")
	injectSidecar(ps)

	// the server's schema isn't known, so the list is sent whole
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload", "metadata": {"name": "web"},
		"spec": {"template": {
			"metadata": {"annotations": {"sidecar.example.dev/injected": "true"}},
			"spec": {"containers": [
				{"name": "app", "image": "app:1", "ports": [{"containerPort": 8080, "name": "http"}], "futureField": {"from": "a newer API"}},
				{"name": "sidecar", "image": "proxy:1"}
			]}
		}}
	}`)
	// the whole object keeps what the jig doesn't know
	u := die.MustReleaseUnstructured(d)
	if future, _, _ := unstructured.NestedMap(u.Object, "spec", "template", "spec"); len(future) == 0 {
		t.Errorf("spec lost")
	}
	containers, _, _ := unstructured.NestedSlice(u.Object, "spec", "template", "spec", "containers")
	if containers[0].(map[string]any)["futureField"] == nil || len(containers) != 2 {
		t.Errorf("containers %v", containers)
	}

	// and the same jig of an immutable die reads
	stamped2 := dieunstructured.Blank.DieStamp(func(d *dieunstructured.ObjectMut) { dietesting.NoError(t, die.FeedUnstructured(d, u)) })
	ro, _ := jigsv1.PodSpecableJig.MustHold(stamped2)
	if ro.Template().Spec().Containers().Len() != 2 {
		t.Errorf("containers %d", ro.Template().Spec().Containers().Len())
	}
}
