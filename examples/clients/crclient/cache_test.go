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

package crclient_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clienttesting "k8s.io/client-go/testing"
	crc "sigs.k8s.io/controller-runtime/pkg/client"

	dieclient "reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	diefake "reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/examples/clients/crclient"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Code written for controller-runtime's client reads from a dies cache it
// is given, as from controller-runtime's, and writes through it.
func TestOverCache(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := diefake.New(schemes.Default(), diefake.WithObjects(deployment(t)))
	cached := cache.New(f)
	i, err := cached.Inform(ctx, schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"})
	dietesting.NoError(t, err)
	dietesting.NoError(t, i.WaitForSync(ctx))
	boom := errors.New("boom")
	f.Dynamic.PrependReactor("get", "deployments", func(clienttesting.Action) (bool, runtime.Object, error) { return true, nil, boom })

	var c crc.Client = crclient.New(cached)
	d := &appsv1.Deployment{}
	dietesting.NoError(t, c.Get(ctx, key, d))
	if *d.Spec.Replicas != 2 {
		t.Errorf("replicas %d", *d.Spec.Replicas)
	}
	list := &appsv1.DeploymentList{}
	dietesting.NoError(t, c.List(ctx, list, crc.InNamespace("default")))
	if len(list.Items) != 1 {
		t.Errorf("%d items", len(list.Items))
	}
	*d.Spec.Replicas = 3
	dietesting.NoError(t, c.Update(ctx, d))
	// the write reaches the cache by its watch
	deployments := dieclient.For[*appsv1.Deployment](cached)
	eventually(t, func() bool {
		got, err := deployments.Get(ctx, dieclient.KeyOf(d))
		return err == nil && *got.Spec.Replicas == 3
	})
}

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("never")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
