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
	"errors"
	"fmt"
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	appsv1ac "k8s.io/client-go/applyconfigurations/apps/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diefake "reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/examples/clients/crclient"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// reconcile is a controller's loop over a Deployment: get it, work out the
// status this controller owns, and apply only that, from a blank, to the
// status subresource.
func reconcile(ctx context.Context, c client.Client, key client.ObjectKey) error {
	actual, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return c.Get(ctx, key, d)
	})
	if err != nil {
		return err
	}

	status, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		available := d.Status().Conditions().At(dieappsv1.DeploymentAvailable)
		return errors.Join(
			d.Metadata().Namespace().Set(actual.GetNamespace()),
			d.Metadata().Name().Set(actual.GetName()),
			d.Status().ObservedGeneration().Set(actual.GetGeneration()),
			d.Status().Replicas().Set(actual.Spec().Replicas().Get()),
			available.Status().Set(diecorev1.ConditionTrue),
			available.Reason().Set("Reconciled"),
		)
	})
	if err != nil {
		return err
	}
	body, err := die.ReleaseApplyPatch(status, die.Subresource("status"))
	if err != nil {
		return err
	}
	// the client decodes the server's response into the die it's given
	applied, err := status.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return c.Status().Patch(ctx, d, client.RawPatch(types.ApplyPatchType, body), client.FieldOwner("litmus"), client.ForceOwnership)
	})
	if err != nil {
		return err
	}
	if applied.Status().ObservedGeneration().Get() != actual.GetGeneration() {
		return fmt.Errorf("the server has observed generation %d, applied %d", applied.Status().ObservedGeneration().Get(), actual.GetGeneration())
	}
	return nil
}

// The same controller, written for controller-runtime's client, reconciles
// through controller-runtime's fake client and through the dies fake client,
// adapted to controller-runtime's interface, which needs no status
// subresources declared.
func TestReconcileAppliesOnlyWhatItOwns(t *testing.T) {
	for name, newClient := range map[string]func(t *testing.T, seed client.Object) client.Client{
		"controller-runtime's fake": func(t *testing.T, seed client.Object) client.Client {
			gvk := schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}
			scheme := runtime.NewScheme()
			if err := dieappsv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			mapper := meta.NewDefaultRESTMapper(nil)
			mapper.Add(gvk, meta.RESTScopeNamespace)
			return fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).
				WithObjects(seed).WithStatusSubresource(&dieappsv1.DeploymentDieMut{}).WithReturnManagedFields().Build()
		},
		"the dies fake, adapted": func(t *testing.T, seed client.Object) client.Client {
			return crclient.New(diefake.New(schemes.Default(), diefake.WithObjects(seed)))
		},
	} {
		t.Run(name, func(t *testing.T) { testReconcileAppliesOnlyWhatItOwns(t, newClient) })
	}
}

func testReconcileAppliesOnlyWhatItOwns(t *testing.T, newClient func(t *testing.T, seed client.Object) client.Client) {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set("default"),
			d.Metadata().Name().Set("web"),
			d.Spec().Replicas().Set(2),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.NoError(t, err)
	seed := die.Tare(stamped).
		DieMutable()
	c := newClient(t, seed)
	ctx := context.Background()

	// another controller owns a condition of its own
	other, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set("default"),
			d.Metadata().Name().Set("web"),
			d.Status().Conditions().At(dieappsv1.DeploymentProgressing).Status().Set(diecorev1.ConditionTrue),
		)
	})
	dietesting.NoError(t, err)
	body, err := die.ReleaseApplyPatch(other, die.Subresource("status"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Status().Patch(ctx, other.DieMutable(), client.RawPatch(types.ApplyPatchType, body), client.FieldOwner("other")); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := reconcile(ctx, c, key()); err != nil {
			t.Fatal(err)
		}
	}

	got := dieappsv1.DeploymentBlank.DieMutable()
	if err := c.Get(ctx, key(), got); err != nil {
		t.Fatal(err)
	}
	status := got.Status()
	if status.Replicas().Get() != 2 {
		t.Errorf("replicas %d", status.Replicas().Get())
	}
	conditions := status.Conditions()
	if conditions.At(dieappsv1.DeploymentAvailable).Reason().Get() != "Reconciled" {
		t.Errorf("available %+v", *conditions.At(dieappsv1.DeploymentAvailable).DieRelease())
	}
	// the other owner's condition, and the spec, are as they were
	if conditions.At(dieappsv1.DeploymentProgressing).Status().Get() != diecorev1.ConditionTrue {
		t.Errorf("progressing %+v", *conditions.At(dieappsv1.DeploymentProgressing).DieRelease())
	}
	if got.Spec().Template().Spec().Containers().At("app").Image().Get() != "app:1" {
		t.Errorf("spec %+v", *got.Spec().DieRelease())
	}
	// each controller applied as its own field owner (the fake client does not
	// record the subresource an apply was made to)
	owners := map[string]bool{}
	for _, mf := range got.GetManagedFields() {
		if mf.Operation == "Apply" {
			owners[mf.Manager] = true
		}
	}
	if !owners["litmus"] || !owners["other"] {
		t.Errorf("owners %v", owners)
	}
}

// A typed die keeps the fields its Go type doesn't have, such as those of a
// newer API, so an update doesn't remove them.
func TestUpdateKeepsUnknownFields(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := dieappsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	gvk := schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(gvk, meta.RESTScopeNamespace)
	seed := dieappsv1.DeploymentBlank.DieMutable()
	if err := json.Unmarshal([]byte(`{
		"apiVersion": "apps/v1", "kind": "Deployment", "metadata": {"namespace": "default", "name": "web"},
		"spec": {"futureField": "from a newer API", "template": {"spec": {"containers": [{"name": "app", "image": "app:1"}]}}}
	}`), seed); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).WithObjects(seed).Build()
	ctx := context.Background()

	d := dieappsv1.DeploymentBlank.DieMutable()
	if err := c.Get(ctx, key(), d); err != nil {
		t.Fatal(err)
	}
	dietesting.NoError(t, d.Spec().Replicas().Set(3))
	if err := c.Update(ctx, d); err != nil {
		t.Fatal(err)
	}

	var stored unstructured.Unstructured
	stored.SetGroupVersionKind(gvk)
	if err := c.Get(ctx, key(), &stored); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := unstructured.NestedString(stored.Object, "spec", "futureField"); got != "from a newer API" {
		t.Errorf("futureField %q in %v", got, stored.Object["spec"])
	}
	if got, _, _ := unstructured.NestedInt64(stored.Object, "spec", "replicas"); got != 3 {
		t.Errorf("replicas %d", got)
	}
}

// What a manager applied comes back from the server as an apply
// configuration, through client-go's Extract, and is fed to a die as its
// intent: the die's apply is what was applied, whatever else has changed.
func TestApplyConfigurationRoundTrip(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := dieappsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	gvk := schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(gvk, meta.RESTScopeNamespace)
	c := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).WithReturnManagedFields().Build()
	ctx := context.Background()

	applied, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set("default"),
			d.Metadata().Name().Set("web"),
			d.Spec().Replicas().Set(2),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.NoError(t, err)
	if err := c.Apply(ctx, applied.DieMustReleaseApplyConfiguration(), client.FieldOwner("litmus")); err != nil {
		t.Fatal(err)
	}
	// another manager changes something else
	if err := c.Apply(ctx, appsv1ac.Deployment("web", "default").WithLabels(map[string]string{"team": "a"}), client.FieldOwner("other")); err != nil {
		t.Fatal(err)
	}

	live := dieappsv1.DeploymentBlank.DieMutable()
	if err := c.Get(ctx, key(), live); err != nil {
		t.Fatal(err)
	}
	obj := *live.DieRelease()
	owned, err := appsv1ac.ExtractDeployment(&obj, "litmus")
	if err != nil {
		t.Fatal(err)
	}
	mine, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error { return d.DieFeedApplyConfiguration(owned) })
	dietesting.NoError(t, err)
	got, err := die.ReleaseApplyPatch(mine)
	if err != nil {
		t.Fatal(err)
	}
	// exactly what Extract found, which is what was applied, but for the
	// empty status Extract adds, which claims nothing, and so isn't sent
	want, _ := json.Marshal(owned)
	var g, w map[string]any
	_ = json.Unmarshal(got, &g)
	_ = json.Unmarshal(want, &w)
	if status, ok := w["status"].(map[string]any); ok && len(status) == 0 {
		delete(w, "status")
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("owned\n got %s\nwant %s", got, want)
	}
	if !reflect.DeepEqual(mine.DieRelease().Spec, applied.DieRelease().Spec) || mine.GetLabels() != nil {
		t.Errorf("owned spec %+v, labels %v", mine.DieRelease().Spec, mine.GetLabels())
	}
	if live.GetLabels()["team"] != "a" {
		t.Errorf("labels %v", live.GetLabels())
	}
}

// Any root die is an apply configuration for clients, with or without an
// apply configuration type: here a typed die, and an unstructured die for a
// kind with no Go type at all.
func TestApplyingAnyDie(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := dieappsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	deployGVK := schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(deployGVK, meta.RESTScopeNamespace)
	mapper.Add(workloadGVK, meta.RESTScopeNamespace)
	c := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).Build()
	ctx := context.Background()

	deploy, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set("default"),
			d.Metadata().Name().Set("web"),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.NoError(t, err)
	ac := deploy.DieMustReleaseApplyConfiguration()
	if err := c.Apply(ctx, ac, client.FieldOwner("litmus")); err != nil {
		t.Fatal(err)
	}
	// the object as the server returned it, a die of the type applied, even
	// though the fake zeroes the apply configuration before decoding into it
	applied := ac.MustApplied()
	_ = (*dieappsv1.DeploymentDie)(applied) // of the type it is
	if applied.GetResourceVersion() == "" || applied.Spec().Template().Spec().Containers().At("app").Image().Get() != "app:1" || die.Intent(applied) != "" {
		t.Errorf("result %s, intent %s", ac.Result(), die.Intent(applied))
	}
	// and of a mutable die, a mutable die
	mac := deploy.DieMutable().DieMustReleaseApplyConfiguration()
	if err := c.Apply(ctx, mac, client.FieldOwner("litmus")); err != nil {
		t.Fatal(err)
	}
	appliedMut := mac.MustApplied()
	_ = (*dieappsv1.DeploymentDieMut)(appliedMut) // of the type it is
	if appliedMut.GetResourceVersion() == "" {
		t.Errorf("result %s", mac.Result())
	}

	workload, err := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieStamp(func(d *dieunstructured.ObjectMut) error {
		d.SetNamespace("default")
		d.SetName("web")
		return d.Node().Field("spec").Field("replicas").Set(2)
	})
	dietesting.NoError(t, err)
	wac := workload.DieMustReleaseApplyConfiguration()
	if err := c.Apply(ctx, wac, client.FieldOwner("litmus")); err != nil {
		t.Fatal(err)
	}
	// the fake zeroed the apply configuration, so its result is an
	// unstructured die without the source's mold, had it one
	result := wac.MustApplied()
	if replicas := result.Node().Field("spec").Field("replicas").Get(); replicas != int64(2) {
		t.Errorf("applied workload replicas %v", replicas)
	}
	if wac.Source() != nil {
		t.Error("the fake no longer zeroes the apply configuration; its source, and mold, survive")
	}
	var got unstructured.Unstructured
	got.SetGroupVersionKind(workloadGVK)
	if err := c.Get(ctx, key(), &got); err != nil {
		t.Fatal(err)
	}
	if replicas, _, _ := unstructured.NestedInt64(got.Object, "spec", "replicas"); replicas != 2 {
		t.Errorf("workload %v", got.Object)
	}
}
