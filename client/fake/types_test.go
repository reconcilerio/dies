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
	"fmt"
	"reflect"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	appsv1ac "k8s.io/client-go/applyconfigurations/apps/v1"
	corev1ac "k8s.io/client-go/applyconfigurations/core/v1"
	metav1ac "k8s.io/client-go/applyconfigurations/meta/v1"
	"k8s.io/utils/ptr"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// representation is how a test makes, reads and changes a deployment of
// type O: an immutable die, a mutable die or the Go type.
type representation[O client.Object] struct {
	// make returns a valid deployment of a name, with its kind
	make func(t *testing.T, name string, replicas int32) O
	// replicas and observed read its spec's replicas and status's observed
	// generation
	replicas func(O) int32
	observed func(O) int64
	// scaled returns a copy with its replicas changed, and observe one with
	// its observed generation changed
	scaled  func(t *testing.T, o O, replicas int32) O
	observe func(t *testing.T, o O, generation int64) O
	// patch returns a patch of its replicas
	patch func(t *testing.T, o O, replicas int32) client.Patch
	// apply returns an apply configuration of a deployment's replicas
	apply func(t *testing.T, name string, replicas int32) runtime.ApplyConfiguration
}

func immutableDie(t *testing.T, name string, replicas int32) *dieappsv1.DeploymentDie {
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
	dietesting.NoError(t, err)
	return stamped

}

var immutableDies = representation[*dieappsv1.DeploymentDie]{
	make:     immutableDie,
	replicas: func(d *dieappsv1.DeploymentDie) int32 { return d.Spec().Replicas().Get() },
	observed: func(d *dieappsv1.DeploymentDie) int64 { return d.Status().ObservedGeneration().Get() },
	scaled: func(t *testing.T, d *dieappsv1.DeploymentDie, n int32) *dieappsv1.DeploymentDie {
		stamped2, err := d.DieStamp(func(m *dieappsv1.DeploymentDieMut) error { return m.Spec().Replicas().Set(n) })
		dietesting.NoError(t, err)
		return stamped2
	},
	observe: func(t *testing.T, d *dieappsv1.DeploymentDie, g int64) *dieappsv1.DeploymentDie {
		stamped3, err := d.DieStamp(func(m *dieappsv1.DeploymentDieMut) error { return m.Status().ObservedGeneration().Set(g) })
		dietesting.NoError(t, err)
		return stamped3
	},
	patch: func(t *testing.T, d *dieappsv1.DeploymentDie, n int32) client.Patch {
		stamped4, err := d.DieStamp(func(m *dieappsv1.DeploymentDieMut) error { return m.Spec().Replicas().Set(n) })
		dietesting.NoError(t, err)
		return client.Intent(stamped4)
	},
	apply: func(t *testing.T, name string, n int32) runtime.ApplyConfiguration {
		return immutableDie(t, name, n).DieMustReleaseApplyConfiguration()
	},
}

var mutableDies = representation[*dieappsv1.DeploymentDieMut]{
	make: func(t *testing.T, name string, n int32) *dieappsv1.DeploymentDieMut {
		return immutableDie(t, name, n).DieMutable()
	},
	replicas: func(d *dieappsv1.DeploymentDieMut) int32 { return d.Spec().Replicas().Get() },
	observed: func(d *dieappsv1.DeploymentDieMut) int64 { return d.Status().ObservedGeneration().Get() },
	scaled: func(t *testing.T, d *dieappsv1.DeploymentDieMut, n int32) *dieappsv1.DeploymentDieMut {
		c := d.DeepCopy()
		dietesting.NoError(t, c.Spec().Replicas().Set(n))
		return c
	},
	observe: func(t *testing.T, d *dieappsv1.DeploymentDieMut, g int64) *dieappsv1.DeploymentDieMut {
		c := d.DeepCopy()
		dietesting.NoError(t, c.Status().ObservedGeneration().Set(g))
		return c
	},
	patch: func(t *testing.T, d *dieappsv1.DeploymentDieMut, n int32) client.Patch {
		c := d.DeepCopy()
		dietesting.NoError(t, c.Spec().Replicas().Set(n))
		return client.Intent(c)
	},
	apply: func(t *testing.T, name string, n int32) runtime.ApplyConfiguration {
		return immutableDie(t, name, n).DieMutable().DieMustReleaseApplyConfiguration()
	},
}

var goTypes = representation[*appsv1.Deployment]{
	make: func(t *testing.T, name string, n int32) *appsv1.Deployment {
		return &appsv1.Deployment{
			// the type metadata, as the scheme may not say the kind
			TypeMeta:   metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
			ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name},
			Spec: appsv1.DeploymentSpec{
				Replicas: ptr.To(n),
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": name}},
					Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:1"}}},
				},
			},
		}
	},
	replicas: func(d *appsv1.Deployment) int32 { return ptr.Deref(d.Spec.Replicas, 0) },
	observed: func(d *appsv1.Deployment) int64 { return d.Status.ObservedGeneration },
	scaled: func(_ *testing.T, d *appsv1.Deployment, n int32) *appsv1.Deployment {
		c := d.DeepCopy()
		c.Spec.Replicas = ptr.To(n)
		return c
	},
	observe: func(_ *testing.T, d *appsv1.Deployment, g int64) *appsv1.Deployment {
		c := d.DeepCopy()
		c.Status.ObservedGeneration = g
		return c
	},
	patch: func(_ *testing.T, _ *appsv1.Deployment, n int32) client.Patch {
		return client.RawPatch(types.MergePatchType, fmt.Appendf(nil, `{"spec":{"replicas":%d}}`, n))
	},
	apply: func(_ *testing.T, name string, n int32) runtime.ApplyConfiguration {
		return appsv1ac.Deployment(name, "default").WithSpec(appsv1ac.DeploymentSpec().
			WithReplicas(n).
			WithSelector(metav1ac.LabelSelector().WithMatchLabels(map[string]string{"app": name})).
			WithTemplate(corev1ac.PodTemplateSpec().
				WithLabels(map[string]string{"app": name}).
				WithSpec(corev1ac.PodSpec().WithContainers(corev1ac.Container().WithName("app").WithImage("app:1")))))
	},
}

// The client and fake work with immutable dies, mutable dies and Go types,
// of a kind the scheme registers, by a client of For, or of one it doesn't,
// by a client of ForKind, which a seed of it says for the fake.
func TestRepresentations(t *testing.T) {
	t.Run("registered", func(t *testing.T) {
		registered := func(t *testing.T, seeds ...client.Object) client.Client {
			return fake.New(schemes.Default(), fake.WithObjects(seeds...))
		}
		t.Run("immutable dies", func(t *testing.T) { exercise(t, registered, client.For, immutableDies) })
		t.Run("mutable dies", func(t *testing.T) { exercise(t, registered, client.For, mutableDies) })
		t.Run("Go types", func(t *testing.T) { exercise(t, registered, client.For, goTypes) })
	})
	t.Run("unregistered", func(t *testing.T) {
		unregistered := func(t *testing.T, seeds ...client.Object) client.Client {
			cs := schemes.NewComposite()
			if cs.Recognizes(deploymentGVK) {
				t.Fatal("the scheme registers deployments")
			}
			return fake.New(cs, fake.WithObjects(seeds...))
		}
		t.Run("immutable dies", func(t *testing.T) { exercise(t, unregistered, forKind[*dieappsv1.DeploymentDie], immutableDies) })
		t.Run("mutable dies", func(t *testing.T) { exercise(t, unregistered, forKind[*dieappsv1.DeploymentDieMut], mutableDies) })
		t.Run("Go types", func(t *testing.T) { exercise(t, unregistered, forKind[*appsv1.Deployment], goTypes) })
	})
}

// forKind makes a client of deployments, of a type the scheme doesn't
// register.
func forKind[O client.Object](c client.Retypeable) client.TypedClient[O] {
	return client.ForKind[O](c, deploymentGVK)
}

// exercise reads and writes deployments of type O, each operation
// returning an O.
func exercise[O client.Object](t *testing.T, newClient func(*testing.T, ...client.Object) client.Client, typed func(client.Retypeable) client.TypedClient[O], r representation[O]) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// a seed of the kind, which an unregistered kind's fake needs to know it
	c := newClient(t, r.make(t, "seed", 1))
	deployments := typed(c)
	want := reflect.TypeFor[O]()

	w, err := deployments.Watch(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	defer w.Stop()

	created, err := deployments.Create(ctx, r.make(t, "web", 2))
	dietesting.NoError(t, err)
	if r.replicas(created) != 2 || created.GetUID() == "" {
		t.Fatalf("created %d replicas, uid %q", r.replicas(created), created.GetUID())
	}
	// a watch from no resource version starts with the objects there are
	for _, name := range []string{"seed", "web"} {
		select {
		case e := <-w.ResultChan():
			dietesting.NoError(t, e.Err)
			if e.Type != watch.Added || e.Object.GetName() != name {
				t.Errorf("event %s %s, want ADDED %s", e.Type, e.Object.GetName(), name)
			}
		case <-ctx.Done():
			t.Fatal("no event")
		}
	}

	got, err := deployments.Get(ctx, client.KeyOf(r.make(t, "web", 0)))
	dietesting.NoError(t, err)
	if r.replicas(got) != 2 {
		t.Errorf("got %d replicas", r.replicas(got))
	}

	updated, err := deployments.Update(ctx, r.scaled(t, got, 3))
	dietesting.NoError(t, err)
	if r.replicas(updated) != 3 {
		t.Errorf("updated to %d replicas", r.replicas(updated))
	}

	patched, err := deployments.Patch(ctx, client.KeyOf(updated), r.patch(t, updated, 4))
	dietesting.NoError(t, err)
	if r.replicas(patched) != 4 {
		t.Errorf("patched to %d replicas", r.replicas(patched))
	}

	applied, err := deployments.Apply(ctx, r.apply(t, "web", 5), client.FieldOwner("applier"), client.ForceOwnership)
	dietesting.NoError(t, err)
	if r.replicas(applied) != 5 {
		t.Errorf("applied %d replicas", r.replicas(applied))
	}

	status, err := deployments.SubResource("status").Update(ctx, r.observe(t, applied, 7))
	dietesting.NoError(t, err)
	if r.observed(status) != 7 {
		t.Errorf("observed generation %d", r.observed(status))
	}

	list, err := deployments.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	if len(list.Items) != 2 {
		t.Errorf("%d items", len(list.Items))
	}
	for _, item := range list.Items {
		if reflect.TypeOf(item) != want {
			t.Errorf("an item is a %T", item)
		}
	}

	// the untyped client is of unstructured objects, of the kind it's given
	untyped, err := c.Get(ctx, client.KeyOf(created), client.OfKind(deploymentGVK))
	dietesting.NoError(t, err)
	if untyped.GroupVersionKind() != deploymentGVK || untyped.GetUID() != created.GetUID() {
		t.Errorf("the untyped client returned a %s, uid %s", untyped.GroupVersionKind(), untyped.GetUID())
	}

	dietesting.NoError(t, deployments.Delete(ctx, client.KeyOf(status)))
	if _, err := deployments.Get(ctx, client.KeyOf(r.make(t, "web", 0))); !apierrors.IsNotFound(err) {
		t.Errorf("after a delete: %v", err)
	}
}
