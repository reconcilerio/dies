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
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clienttesting "k8s.io/client-go/testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var podGVK = schema.GroupVersionKind{Version: "v1", Kind: "Pod"}

// An induced failure fails the requests of a kind it matches, as many
// times as it's told.
func TestInduceFailure(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(pod(t, "web"), pod(t, "api")))
	pods := client.For[*diecorev1.PodDie](c)
	boom := errors.New("boom")
	c.InduceFailure("update", podGVK, boom, fake.Named("default", "web"), fake.Times(1))
	c.InduceFailure("*", schema.GroupVersionKind{Kind: "Pod"}, boom, fake.Subresource("status"))

	web, err := pods.Get(ctx, client.KeyOf(pod(t, "web")))
	dietesting.NoError(t, err)
	if _, err := pods.Update(ctx, web); !errors.Is(err, boom) {
		t.Errorf("the first update: %v", err)
	}
	if _, err := pods.Update(ctx, web); err != nil {
		t.Errorf("the second update: %v", err)
	}
	api, err := pods.Get(ctx, client.KeyOf(pod(t, "api")))
	dietesting.NoError(t, err)
	if _, err := pods.Update(ctx, api); err != nil {
		t.Errorf("an update of another pod: %v", err)
	}
	// of any version, of the status subresource only
	if _, err := pods.SubResource("status").Get(ctx, client.KeyOf(api)); !errors.Is(err, boom) {
		t.Errorf("a status get: %v", err)
	}
	if _, err := client.For[*appsv1.Deployment](c).List(ctx); err != nil {
		t.Errorf("a list of another kind: %v", err)
	}

	if got := len(c.ActionsOf(podGVK, "update")); got != 3 {
		t.Errorf("%d updates", got)
	}
	if got := len(c.ActionsOf(schema.GroupVersionKind{Group: "apps", Kind: "Deployment"})); got != 1 {
		t.Errorf("%d requests of deployments", got)
	}
}

// A typed reaction is given what a request sends, and returns what it
// responds with.
func TestReact(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(pod(t, "web")))
	pods := client.For[*diecorev1.PodDie](c)

	// observes what's created, and passes it on
	var created []string
	fake.React(c, "create", func(_ clienttesting.Action, p *diecorev1.PodDie) (bool, *diecorev1.PodDie, error) {
		created = append(created, p.Spec().NodeName().Get())
		return false, nil, nil
	})
	_, err := pods.Create(ctx, pod(t, "api", func(m *diecorev1.PodDieMut) error { return m.Spec().NodeName().Set("node-1") }))
	dietesting.NoError(t, err)
	if len(created) != 1 || created[0] != "node-1" {
		t.Errorf("created %v", created)
	}

	// responds to a get of a pod as a Go type, without the fake serving it
	fake.React(c, "get", func(_ clienttesting.Action, _ *corev1.Pod) (bool, *corev1.Pod, error) {
		p := &corev1.Pod{}
		p.Namespace, p.Name = "default", "web"
		p.Spec.NodeName = "reacted"
		return true, p, nil
	}, fake.Named("default", "web"))
	got, err := pods.Get(ctx, client.KeyOf(pod(t, "web")))
	dietesting.NoError(t, err)
	if got.Spec().NodeName().Get() != "reacted" {
		t.Errorf("got %s", die.Intent(got))
	}
	// and a not found
	fake.React(c, "delete", func(clienttesting.Action, *corev1.Pod) (bool, *corev1.Pod, error) {
		return true, nil, apierrors.NewNotFound(corev1.Resource("pods"), "web")
	})
	if err := pods.Delete(ctx, client.KeyOf(pod(t, "web"))); !apierrors.IsNotFound(err) {
		t.Errorf("delete: %v", err)
	}
}

// Watches are counted, interrupted and failed, and an informer resumes.
func TestWatches(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := fake.New(scheme(t), fake.WithObjects(pod(t, "web")))
	c.InduceFailure("watch", podGVK, apierrors.NewServiceUnavailable("interrupted"), fake.Times(1))
	cached := cache.New(c)
	i, err := cached.Inform(ctx, podGVK, cache.Namespace("default"))
	dietesting.NoError(t, err)
	dietesting.NoError(t, i.WaitForSync(ctx))
	eventually := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("never: %s", what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	eventually("the informer watches, after a failed watch", func() bool {
		return c.OpenWatches(podGVK, fake.InNamespace("default")) == 1
	})
	if n := c.OpenWatches(podGVK, fake.InNamespace("other")); n != 0 {
		t.Errorf("%d watches of another namespace", n)
	}
	if n := c.InterruptWatches(podGVK); n != 1 {
		t.Errorf("interrupted %d", n)
	}
	eventually("the informer watches again", func() bool { return c.OpenWatches(podGVK) == 1 })
	watches := len(c.ActionsOf(podGVK, "watch"))
	if watches < 3 {
		t.Errorf("%d watches", watches)
	}
	cancel()
	eventually("the informer stops watching", func() bool { return c.OpenWatches(podGVK) == 0 })
}
