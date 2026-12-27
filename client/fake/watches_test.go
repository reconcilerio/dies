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

package fake_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A watch from a resource version older than the history the fake keeps
// is expired, as the API server's is once etcd compacts it.
func TestWatchExpired(t *testing.T) {
	ctx := context.Background()
	cms := client.For[*corev1.ConfigMap](fake.New(scheme(t)))
	first, err := cms.Create(ctx, &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web"},
	})
	dietesting.NoError(t, err)
	for i := range 1001 {
		_, err := cms.Patch(ctx, client.KeyOf(first), client.RawPatch(types.MergePatchType, fmt.Appendf(nil, `{"data":{"i":"%d"}}`, i)))
		dietesting.NoError(t, err)
	}
	if _, err := cms.Watch(ctx, client.InNamespace("default"), client.ResourceVersion(first.ResourceVersion)); !apierrors.IsResourceExpired(err) && !apierrors.IsGone(err) {
		t.Errorf("a watch from an expired version: %v", err)
	}
	latest, err := cms.Get(ctx, client.KeyOf(first))
	dietesting.NoError(t, err)
	w, err := cms.Watch(ctx, client.InNamespace("default"), client.ResourceVersion(latest.ResourceVersion))
	dietesting.NoError(t, err)
	w.Stop()
}

// A watch by a selector is told of an object as added when it starts to match,
// and as deleted when it stops, as the API server tells it.
func TestWatchBySelectorOfWhatChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cms := client.For[*corev1.ConfigMap](fake.New(scheme(t)))
	w, err := cms.Watch(ctx, client.InNamespace("default"), client.MatchingLabels{"app": "web"})
	dietesting.NoError(t, err)
	defer w.Stop()
	key := client.ObjectKey{Namespace: "default", Name: "one"}
	_, err = cms.Create(ctx, &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
	})
	dietesting.NoError(t, err)
	var versions []string
	for _, app := range []string{"web", "web", "api", "api", "web"} {
		cm, err := cms.Patch(ctx, key, client.RawPatch(types.MergePatchType, fmt.Appendf(nil, `{"metadata":{"labels":{"app":%q}},"data":{"i":"%d"}}`, app, len(versions))))
		dietesting.NoError(t, err)
		versions = append(versions, cm.ResourceVersion)
	}
	for _, want := range []struct {
		typ     watch.EventType
		version string
	}{{watch.Added, versions[0]}, {watch.Modified, versions[1]}, {watch.Deleted, versions[2]}, {watch.Added, versions[4]}} {
		select {
		case e := <-w.ResultChan():
			if e.Type != want.typ || e.Object.ResourceVersion != want.version {
				t.Fatalf("%s @%s, want %s @%s", e.Type, e.Object.ResourceVersion, want.typ, want.version)
			}
		case <-ctx.Done():
			t.Fatalf("no event, want %s @%s", want.typ, want.version)
		}
	}
}

// A delete of a collection by a field is only of the objects with it.
func TestDeleteAllOfByField(t *testing.T) {
	ctx := context.Background()
	on := func(node string) func(*diecorev1.PodDieMut) {
		return func(m *diecorev1.PodDieMut) { m.Spec().NodeName().Set(node) }
	}
	pods := client.For[*corev1.Pod](fake.New(scheme(t), fake.WithObjects(pod(t, "one", on("a")), pod(t, "two", on("b")))))
	dietesting.NoError(t, pods.DeleteAllOf(ctx, client.InNamespace("default"), client.MatchingFields{"spec.nodeName": "a"}))
	l, err := pods.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	if len(l.Items) != 1 || l.Items[0].Name != "two" {
		t.Errorf("%d pods left, want two", len(l.Items))
	}
}

// The kinds served can be asked for by several at once.
func TestDiscoveryAtOnce(t *testing.T) {
	d, err := client.DiscoveryOf(fake.New(scheme(t)))
	dietesting.NoError(t, err)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				if _, _, err := d.ServerGroupsAndResources(); err != nil {
					t.Error(err)
				}
				if _, err := d.ServerResourcesForGroupVersion("v1"); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
}
