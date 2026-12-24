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
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	clienttesting "k8s.io/client-go/testing"
	toolscache "k8s.io/client-go/tools/cache"
	crcache "sigs.k8s.io/controller-runtime/pkg/cache"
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

// A handler is told of an object once it converts, and that it's deleted even
// if it no longer does by then.
func TestInformerOfObjectsThatDoNotConvert(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gvk := schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}
	f := diefake.New(schemes.Default(), diefake.WithObjects(deployment(t)))
	dies := cache.New(f, cache.WithTransform(gvk, func(u *unstructured.Unstructured) (*unstructured.Unstructured, error) {
		if u.GetLabels()["bad"] == "" {
			return u, nil
		}
		return u, unstructured.SetNestedField(u.Object, "many", "spec", "replicas")
	}))
	set := func(labels string) {
		t.Helper()
		_, err := dieclient.For[*appsv1.Deployment](f).Patch(ctx, dieclient.ObjectKey(key), dieclient.RawPatch(types.MergePatchType, []byte(`{"metadata":{"labels":`+labels+`}}`)))
		dietesting.NoError(t, err)
	}
	set(`{"v":"1","bad":"true"}`)
	c, err := crclient.NewCache(dies, crcache.Options{})
	dietesting.NoError(t, err)
	go func() { _ = c.Start(ctx) }()
	i, err := c.GetInformer(ctx, &appsv1.Deployment{})
	dietesting.NoError(t, err)
	seen := make(chan string, 100)
	v := func(o any) string { return o.(*appsv1.Deployment).Labels["v"] }
	_, err = i.AddEventHandler(toolscache.ResourceEventHandlerFuncs{
		AddFunc:    func(o any) { seen <- "add " + v(o) },
		UpdateFunc: func(old, o any) { seen <- "update " + v(old) + " to " + v(o) },
		DeleteFunc: func(o any) { seen <- "delete " + v(o) },
	})
	dietesting.NoError(t, err)
	told := func(want string) {
		t.Helper()
		select {
		case got := <-seen:
			if got != want {
				t.Fatalf("told %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("not told %q", want)
		}
	}
	set(`{"v":"2","bad":null}`)
	told("add 2")
	set(`{"v":"3","bad":"true"}`)
	set(`{"v":"4","bad":null}`)
	told("update 2 to 4")
	set(`{"v":"5","bad":"true"}`)
	dietesting.NoError(t, dieclient.For[*appsv1.Deployment](f).Delete(ctx, dieclient.ObjectKey(key)))
	told("delete 4")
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
