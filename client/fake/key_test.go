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
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var deploymentGVK = appsv1.SchemeGroupVersion.WithKind("Deployment")

// A key is an object's namespace and name, which a client reads and
// deletes by, whatever its type.
func TestKeyOf(t *testing.T) {
	ctx := context.Background()
	d := immutableDie(t, "web", 2)
	c := fake.New(schemes.Default(), fake.WithObjects(d))
	if key := client.KeyOf(d); key != (client.ObjectKey{Namespace: "default", Name: "web"}) {
		t.Fatalf("key %v", key)
	}
	t.Run("immutable dies", func(t *testing.T) { keyed(t, client.For[*dieappsv1.DeploymentDie](c)) })
	t.Run("mutable dies", func(t *testing.T) { keyed(t, client.For[*dieappsv1.DeploymentDieMut](c)) })
	t.Run("Go types", func(t *testing.T) { keyed(t, client.For[*appsv1.Deployment](c)) })
	t.Run("unstructured", func(t *testing.T) { keyed(t, client.ForKind[*unstructured.Unstructured](c, deploymentGVK)) })

	deployments := client.For[*dieappsv1.DeploymentDie](c)
	read, err := deployments.Get(ctx, client.KeyOf(d))
	dietesting.NoError(t, err)
	dietesting.NoError(t, deployments.Delete(ctx, client.KeyOf(read), client.PreconditionsOf(read)))
	if _, err := deployments.Get(ctx, client.KeyOf(d)); err == nil {
		t.Error("got a deleted deployment")
	}

	// a cluster-scoped object's key is its name alone
	ns, err := diecorev1.NamespaceBlank.DieStamp(func(m *diecorev1.NamespaceDieMut) error {
		return m.Metadata().Name().Set("team-a")
	})
	dietesting.NoError(t, err)
	namespaces := client.For[*diecorev1.NamespaceDie](fake.New(schemes.Default(), fake.WithObjects(ns)))
	got, err := namespaces.Get(ctx, client.ObjectKey{Name: "team-a"})
	dietesting.NoError(t, err)
	if got.GetName() != "team-a" {
		t.Errorf("got %q", got.GetName())
	}
}

func keyed[O client.Object](t *testing.T, c client.TypedClient[O]) {
	ctx := context.Background()
	if c.Kind() != deploymentGVK {
		t.Errorf("kind %s", c.Kind())
	}
	got, err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: "web"})
	dietesting.NoError(t, err)
	if got.GetName() != "web" || got.GetUID() == "" {
		t.Errorf("got %s, uid %q", got.GetName(), got.GetUID())
	}
	list, err := c.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	if len(list.Items) != 1 {
		t.Errorf("%d items", len(list.Items))
	}
	if list, err := c.List(ctx, client.InNamespace("other")); err != nil || len(list.Items) != 0 {
		t.Errorf("other namespace: %v, %v", list, err)
	}
	if _, err := c.Get(ctx, client.ObjectKey{Namespace: "other", Name: "web"}); err == nil {
		t.Error("got a deployment of another namespace")
	}
}

// For makes a client of the kind the scheme registers a type as, and only
// of a type it registers.
func TestFor(t *testing.T) {
	c := fake.New(scheme(t))
	if got := client.For[*diecorev1.PodDie](c).Kind(); got != (schema.GroupVersionKind{Version: "v1", Kind: "Pod"}) {
		t.Errorf("kind %s", got)
	}
	if _, err := client.ForE[*podSpecable](c); err == nil || !strings.Contains(err.Error(), "ForKind") {
		t.Errorf("an unregistered type: %v", err)
	}
	if _, err := client.ForE[*unstructured.Unstructured](c); err == nil {
		t.Error("made a client of unstructured objects without a kind")
	}
	if _, err := client.ForKindE[*unstructured.Unstructured](c, schema.GroupVersionKind{Kind: "Pod"}); err == nil {
		t.Error("made a client of a kind without a version")
	}
	defer func() {
		if recover() == nil {
			t.Error("For of an unregistered type didn't panic")
		}
	}()
	client.For[*podSpecable](c)
}

// Any call may be sent to another kind than its client's.
func TestOfKind(t *testing.T) {
	ctx := context.Background()
	c := fake.New(schemes.Default(), fake.WithObjects(immutableDie(t, "web", 2), pod(t, "web")))
	key := client.ObjectKey{Namespace: "default", Name: "web"}

	// the untyped client, of no kind, reads any
	if _, err := c.Get(ctx, key); err == nil || !strings.Contains(err.Error(), "OfKind") {
		t.Errorf("got without a kind: %v", err)
	}
	for _, gvk := range []schema.GroupVersionKind{deploymentGVK, {Version: "v1", Kind: "Pod"}} {
		got, err := c.Get(ctx, key, client.OfKind(gvk))
		dietesting.NoError(t, err)
		if got.GroupVersionKind() != gvk {
			t.Errorf("got %s, want %s", got.GroupVersionKind(), gvk)
		}
	}

	// and a typed client's call overrides its kind
	us := client.ForKind[*unstructured.Unstructured](c, deploymentGVK)
	got, err := us.Get(ctx, key, client.OfKind(schema.GroupVersionKind{Version: "v1", Kind: "Pod"}))
	dietesting.NoError(t, err)
	if got.GetKind() != "Pod" {
		t.Errorf("got a %s", got.GetKind())
	}
	list, err := us.List(ctx, client.OfKind(schema.GroupVersionKind{Version: "v1", Kind: "Pod"}))
	dietesting.NoError(t, err)
	if len(list.Items) != 1 || list.Items[0].GetKind() != "Pod" {
		t.Errorf("listed %v", list.Items)
	}
	// a created object is of the request's kind
	cm := &unstructured.Unstructured{}
	cm.SetNamespace("default")
	cm.SetName("cfg")
	created, err := us.Create(ctx, cm, client.OfKind(schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"}))
	dietesting.NoError(t, err)
	if created.GetKind() != "ConfigMap" || cm.GetKind() != "" {
		t.Errorf("created a %s, of %q", created.GetKind(), cm.GetKind())
	}
}

// podSpecable is a duck type, of any kind with a pod template, which the
// scheme doesn't register.
type podSpecable struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              struct {
		Template corev1.PodTemplateSpec `json:"template"`
	} `json:"spec"`
}

func (p *podSpecable) DeepCopyObject() runtime.Object {
	out := *p
	p.DeepCopyInto(&out.ObjectMeta)
	p.Spec.Template.DeepCopyInto(&out.Spec.Template)
	return &out
}

// A duck type reads any kind it is a view of.
func TestDuckType(t *testing.T) {
	ctx := context.Background()
	c := fake.New(schemes.Default(), fake.WithObjects(immutableDie(t, "web", 2)))
	ducks := client.ForKind[*podSpecable](c, deploymentGVK)
	got, err := ducks.Get(ctx, client.ObjectKey{Namespace: "default", Name: "web"})
	dietesting.NoError(t, err)
	if containers := got.Spec.Template.Spec.Containers; len(containers) != 1 {
		t.Errorf("containers %v", containers)
	}
	list, err := ducks.List(ctx)
	dietesting.NoError(t, err)
	if len(list.Items) != 1 || list.Items[0].Name != "web" {
		t.Errorf("listed %v", list.Items)
	}
}
