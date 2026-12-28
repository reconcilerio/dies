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

package clients_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

var workloadGVK = schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Workload"}

// a kind with no Go types, stored as unstructured
func stored(t *testing.T) *unstructured.Unstructured {
	t.Helper()
	u := &unstructured.Unstructured{}
	if err := json.Unmarshal([]byte(`{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web", "namespace": "default"},
		"spec": {
			"rollout": {"strategy": "canary"},
			"template": {"spec": {"containers": [{"name": "app", "image": "app:1", "futureField": true}]}}
		}
	}`), &u.Object); err != nil {
		t.Fatal(err)
	}
	return u
}

func newClient(t *testing.T, objs ...client.Object) client.WithWatch {
	t.Helper()
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(workloadGVK, meta.RESTScopeNamespace)
	mapper.Add(schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}, meta.RESTScopeNamespace)
	// a scheme that knows neither the workload kind nor the dies
	return fake.NewClientBuilder().WithScheme(runtime.NewScheme()).WithRESTMapper(mapper).WithObjects(objs...).Build()
}

func key() client.ObjectKey { return client.ObjectKey{Namespace: "default", Name: "web"} }

// controller-runtime's client sends any runtime.Unstructured through its
// unstructured client, so an unstructured die needs no registration to read.
// The fake client's writes depend on the concrete unstructured type, so they
// are tested with the die registered, below; the real client's writes route
// by the interface too.
func TestClientReadsAnUnregisteredUnstructuredDie(t *testing.T) {
	c := newClient(t, stored(t))
	d, err := die.StampE(dieunstructured.BlankFor("acme.dev/v1", "Workload"), func(d *dieunstructured.ObjectMut) error {
		return c.Get(context.Background(), key(), d)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Node().Field("spec").Field("template").Field("spec").Field("containers").Item("name", "app").Field("image").Get(); got != "app:1" {
		t.Errorf("image %v", got)
	}
}

// Registered in a scheme for a kind, an unstructured die is that kind's Go
// type: clients decode into it, and informers create it, so the cache can
// hand it out.
func TestClientTakesARegisteredUnstructuredDie(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	scheme.AddKnownTypeWithName(workloadGVK, &dieunstructured.ObjectMut{})
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(workloadGVK, meta.RESTScopeNamespace)
	seed := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedUnstructured(seed, stored(t)))
	c := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).WithObjects(seed).Build()

	d := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieMutable()
	if err := c.Get(ctx, key(), d); err != nil {
		t.Fatal(err)
	}

	// change it through a typed jig, and write it back with an exact patch
	ps, _ := jigsv1.PodSpecableJig.MustHoldMut(d)
	ps.Template().Spec().Containers().At("app").Image().Set("app:2")
	patch, err := die.ReleaseMergePatch(d)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, patch, `{"spec": {"template": {"spec": {"containers": [{"name": "app", "image": "app:2", "futureField": true}]}}}}`)
	if err := c.Patch(ctx, d, client.RawPatch(types.MergePatchType, patch)); err != nil {
		t.Fatal(err)
	}

	got := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieMutable()
	if err := c.Get(ctx, key(), got); err != nil {
		t.Fatal(err)
	}
	app := got.Node().Field("spec").Field("template").Field("spec").Field("containers").Item("name", "app")
	if app.Field("image").Get() != "app:2" || app.Field("futureField").Get() != true {
		t.Errorf("container %v", app.Get())
	}
	if got.Node().Field("spec").Field("rollout").Field("strategy").Get() != "canary" {
		t.Errorf("rollout lost")
	}

	// update and create take it too
	got.Node().Field("metadata").Field("labels").Field("tier").Set("web")
	if err := c.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	stamped := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieStamp(func(d *dieunstructured.ObjectMut) {
		d.SetNamespace("default")
		d.SetName("api")
		d.Node().Field("spec").Field("replicas").Set(1)
	})
	created := stamped.DieMutable()
	if err := c.Create(ctx, created); err != nil {
		t.Fatal(err)
	}
	if created.GetResourceVersion() == "" {
		t.Errorf("the client should decode the created object back into the die")
	}
}

func assertJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	_ = json.Unmarshal(got, &g)
	_ = json.Unmarshal([]byte(want), &w)
	if !reflect.DeepEqual(g, w) {
		t.Errorf("json mismatch\n got: %s\nwant: %s", got, want)
	}
}

// Lists of dies are lists, as Kubernetes lists are, so clients that fill a
// list by reflecting on its items, as the fake client and the informer cache
// do through apimachinery's meta.SetList, list into them, once a kind's
// mutable dies, and lists of them, are registered as its types.
func TestClientListsIntoRegisteredListDies(t *testing.T) {
	deployGVK := schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}
	scheme := runtime.NewScheme()
	scheme.AddKnownTypeWithName(workloadGVK, &dieunstructured.ObjectMut{})
	scheme.AddKnownTypeWithName(workloadGVK.GroupVersion().WithKind("WorkloadList"), &dieunstructured.ObjectList{})
	scheme.AddKnownTypeWithName(deployGVK, &dieappsv1.DeploymentDieMut{})
	scheme.AddKnownTypeWithName(deployGVK.GroupVersion().WithKind("DeploymentList"), &dieappsv1.DeploymentListDieMut{})
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(workloadGVK, meta.RESTScopeNamespace)
	mapper.Add(deployGVK, meta.RESTScopeNamespace)

	// the fake client keeps objects as they are given; seeded as unstructured
	// objects, they would list as unstructured objects, which aren't dies
	web := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedUnstructured(web, stored(t)))
	api := die.DeepCopy(web)
	api.SetName("api")
	stamped := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
		d.Metadata().Namespace().Set("default")
		d.Metadata().Name().Set("web")
		d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1")
	})
	deploy := die.Tare(stamped).
		DieMutable()
	c := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).WithObjects(web, api, deploy).Build()
	ctx := context.Background()

	workloads := dieunstructured.NewList("acme.dev/v1", "WorkloadList")
	if err := c.List(ctx, workloads, client.InNamespace("default")); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, item := range workloads.Items {
		names = append(names, item.GetName())
	}
	if !reflect.DeepEqual(names, []string{"api", "web"}) {
		t.Errorf("names %v", names)
	}
	// items keep fields no Go type describes
	if got := workloads.Items[1].Node().Field("spec").Field("template").Field("spec").Field("containers").Index(0).Field("futureField").Get(); got != true {
		t.Errorf("futureField %v", got)
	}

	deployments := dieappsv1.NewDeploymentListDieMut()
	if err := c.List(ctx, deployments, client.InNamespace("default")); err != nil {
		t.Fatal(err)
	}
	if len(deployments.Items) != 1 || deployments.Items[0].Spec().Template().Spec().Containers().At("app").Image().Get() != "app:1" {
		t.Errorf("deployments %v", deployments.Items)
	}
	// items are mutable dies, ready to change and write back
	item := deployments.Items[0]
	item.Spec().Replicas().Set(3)
	if err := c.Update(ctx, item); err != nil {
		t.Fatal(err)
	}
	reloaded, err := die.StampE(dieappsv1.DeploymentDieBlank, func(d *dieappsv1.DeploymentDieMut) error {
		return c.Get(ctx, key(), d)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Spec().Replicas().Get(); got != 3 {
		t.Errorf("replicas %v", got)
	}
}
