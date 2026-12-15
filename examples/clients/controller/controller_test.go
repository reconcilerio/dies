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

package controller_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	eventsv1 "k8s.io/api/events/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	_ "reconciler.io/dies/apis/v2/events/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/examples/clients/controller"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var deploymentGVK = schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}

func deployment(t *testing.T, name string, replicas int32) *dieappsv1.DeploymentDie {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set(name),
			m.Spec().Replicas().Set(replicas),
			m.Spec().Selector().MatchLabels().Set("app", name),
			m.Spec().Template().Metadata().Labels().Set("app", name),
			m.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.

		// The controller reports each Deployment's replicas, retrying a conflict,
		// and reports them again when they change.
		NoError(t, err)
	return stamped

}

func TestController(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f := fake.New(schemes.Default(), fake.WithObjects(deployment(t, "web", 2)))
	// the first report conflicts, as of a change the controller hadn't seen
	f.InduceFailure("patch", deploymentGVK, apierrors.NewConflict(appsv1.Resource("deployments"), "web", nil), fake.Named("default", "web"), fake.Times(1))
	go func() { _ = controller.New(ctx, cache.New(f)).Run(ctx) }()

	deployments := client.For[*appsv1.Deployment](f)
	key := client.ObjectKey{Namespace: "default", Name: "web"}
	eventually(t, "the replicas are reported", func() bool {
		d, err := deployments.Get(ctx, key)
		return err == nil && d.Annotations[controller.Annotation] == "2"
	})
	if patches := len(f.ActionsOf(deploymentGVK, "patch")); patches < 2 {
		t.Errorf("%d patches, want a retry", patches)
	}

	d, err := deployments.Get(ctx, key)
	dietesting.NoError(t, err)
	*d.Spec.Replicas = 5
	_, err = deployments.Update(ctx, d)
	dietesting.NoError(t, err)
	eventually(t, "the change is reported", func() bool {
		d, err := deployments.Get(ctx, key)
		return err == nil && d.Annotations[controller.Annotation] == "5"
	})
	eventually(t, "events are recorded", func() bool {
		l, err := client.For[*eventsv1.Event](f).List(ctx, client.InNamespace("default"))
		return err == nil && len(l.Items) == 2
	})
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
