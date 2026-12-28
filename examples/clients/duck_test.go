//go:build duck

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

// The tests of reconciler.io/runtime's duck client, which build only with
// the duck tag: reconciler.io/runtime v0.26 is built against
// controller-runtime v0.25, whose client interface this module's
// controller-runtime, for Kubernetes 1.38, has changed. Drop the tag when
// reconciler.io/runtime supports controller-runtime v0.26.

package clients_test

import (
	"context"
	"testing"

	"reconciler.io/runtime/duck"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// reconciler.io/runtime's duck wrapper converts an object the scheme doesn't
// know, with its kind set, through unstructured, so a typed die needs no
// registration either.
func TestDuckClientTakesDies(t *testing.T) {
	ctx := context.Background()
	deploy := &unstructured.Unstructured{}
	deploy.SetGroupVersionKind(schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"})
	deploy.SetNamespace("default")
	deploy.SetName("web")
	_ = unstructured.SetNestedField(deploy.Object, int64(3), "spec", "replicas")
	c := newClient(t, stored(t), deploy)
	reader := duck.NewDuckAwareAPIReaderWrapper(c, c)

	// a typed die for a type the scheme doesn't have
	typed := dieappsv1.DeploymentDieBlank.DieMutable()
	if !duck.IsDuck(typed, c.Scheme()) {
		t.Fatal("expected a duck")
	}
	if err := reader.Get(ctx, key(), typed); err != nil {
		t.Fatal(err)
	}
	if got := typed.Spec().Replicas().Get(); got != 3 {
		t.Errorf("replicas %d", got)
	}

	// an unstructured die isn't a duck: schemes know any runtime.Unstructured
	// by its kind, so the wrapper passes it straight to the client
	unstructuredDie := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieMutable()
	if duck.IsDuck(unstructuredDie, c.Scheme()) {
		t.Fatal("did not expect a duck")
	}
	if err := reader.Get(ctx, key(), unstructuredDie); err != nil {
		t.Fatal(err)
	}
	if got := unstructuredDie.GetName(); got != "web" {
		t.Errorf("name %q", got)
	}
}

// Through reconciler.io/runtime's duck wrapper, lists of dies need no
// registration: a list the scheme doesn't know is a duck, listed as an
// unstructured list and converted, items and all, through the list's JSON
// methods, which decode immutable dies too. As the wrapped reader only sees unstructured objects, a cache
// behind it serves typed dies too. An unstructured die isn't a duck, so a
// cache still sees it as itself, and can't fill it from the unstructured
// objects its informers hold.
func TestDuckClientListsIntoListDies(t *testing.T) {
	seed := &unstructured.Unstructured{}
	seed.SetGroupVersionKind(schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"})
	seed.SetNamespace("default")
	seed.SetName("web")
	_ = unstructured.SetNestedSlice(seed.Object, []any{map[string]any{"name": "app", "image": "app:1"}}, "spec", "template", "spec", "containers")
	c := newClient(t, seed, stored(t))
	reader := duck.NewDuckAwareAPIReaderWrapper(c, c)
	ctx := context.Background()

	deployments := dieappsv1.NewDeploymentListDie()
	if !duck.IsDuck(deployments, c.Scheme()) {
		t.Fatal("expected a duck")
	}
	if err := reader.List(ctx, deployments, client.InNamespace("default")); err != nil {
		t.Fatal(err)
	}
	if len(deployments.Items) != 1 || deployments.Items[0].Spec().Template().Spec().Containers().At("app").Image().Get() != "app:1" {
		t.Errorf("deployments %v", deployments.Items)
	}

	// an unstructured list die isn't a duck, and the client lists into it
	// unregistered
	workloads := dieunstructured.NewList("acme.dev/v1", "WorkloadList")
	if duck.IsDuck(workloads, c.Scheme()) {
		t.Error("expected an unstructured list die not to be a duck")
	}
	if err := reader.List(ctx, workloads, client.InNamespace("default")); err != nil {
		t.Fatal(err)
	}
	if len(workloads.Items) != 1 || workloads.Items[0].GetName() != "web" {
		t.Errorf("workloads %v", workloads.Items)
	}
}
