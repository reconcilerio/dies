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
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	clocktesting "k8s.io/utils/clock/testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	examplewidgetv1 "reconciler.io/dies/examples/widget/v1"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var epoch = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// A create without a name has one generated from its generateName, of a
// counter of the client's, so tests can expect it, and one without either is
// invalid.
func TestGenerateName(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t)))
	stamped, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().GenerateName().Set("web-"),
		)
	})
	dietesting.NoError(t, err)
	got, err := pods.Create(ctx, stamped)
	dietesting.NoError(t, err)
	if name := got.GetName(); name != "web-001" {
		t.Errorf("name %q", name)
	}
	if _, err := pods.Get(ctx, client.KeyOf(got)); err != nil {
		t.Errorf("get by the generated name: %v", err)
	}
	// the counter is the client's, of every kind
	stamped2, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().GenerateName().Set("config-"),
		)
	})
	dietesting.NoError(t, err)
	cm, err := client.For[*diecorev1.ConfigMapDie](pods.Untyped()).Create(ctx, stamped2)
	dietesting.NoError(t, err)
	if name := cm.GetName(); name != "config-002" {
		t.Errorf("name %q", name)
	}
	stamped3, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Namespace().Set("default")
	})
	dietesting.NoError(t, err)
	if _, err := pods.Create(ctx, stamped3); !apierrors.IsInvalid(err) {
		t.Errorf("without a name: %v", err)
	}
}

// The server sets an object's uid, creation timestamp and generation, which
// a write can't change; the generation advances with a write of more than
// the metadata, and the status of a kind with a status subresource.
func TestServerMetadata(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithClock(clocktesting.NewFakePassiveClock(epoch))))
	created, err := pods.Create(ctx, pod(t, "web", func(m *diecorev1.PodDieMut) error {
		return m.Metadata().UID().Set("mine")
	}))
	dietesting.NoError(t, err)
	uid := created.GetUID()
	if uid != "00000000-0000-0000-0000-000000000001" || !created.GetCreationTimestamp().Time.Equal(epoch) || created.GetGeneration() != 1 {
		t.Fatalf("uid %q, creationTimestamp %v, generation %d", uid, created.GetCreationTimestamp(), created.GetGeneration())
	}
	stamped, err := created.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Labels().Set("app", "web"),
			m.Metadata().UID().Set("theirs"),
		)
	})
	dietesting.NoError(t, err)
	labeled, err := pods.Update(ctx, stamped)
	dietesting.NoError(t, err)
	if labeled.GetGeneration() != 1 || labeled.GetUID() != uid {
		t.Errorf("after a metadata write: generation %d, uid %q", labeled.GetGeneration(), labeled.GetUID())
	}
	stamped2, err := labeled.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Status().Phase().Set(corev1.PodRunning)
	})
	dietesting.NoError(t, err)
	status, err := pods.SubResource("status").Update(ctx, stamped2)
	dietesting.NoError(t, err)
	if status.GetGeneration() != 1 {
		t.Errorf("after a status write: generation %d", status.GetGeneration())
	}
	stamped3, err := status.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Spec().NodeName().Set("node-1")
	})
	dietesting.NoError(t, err)
	spec, err := pods.Update(ctx, stamped3)
	dietesting.NoError(t, err)
	if spec.GetGeneration() != 2 {
		t.Errorf("after a spec write: generation %d", spec.GetGeneration())
	}

	// seeds have them too
	seeded := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(pod(t, "seed"))))
	got, err := seeded.Get(ctx, client.KeyOf(pod(t, "seed")))
	dietesting.NoError(t, err)
	if ts := got.GetCreationTimestamp(); got.GetUID() != "00000000-0000-0000-0000-000000000001" || ts.IsZero() || got.GetGeneration() != 1 {
		t.Errorf("seed: uid %q, creationTimestamp %v, generation %d", got.GetUID(), got.GetCreationTimestamp(), got.GetGeneration())
	}
}

// A delete of an object with finalizers holds it, with a deletion
// timestamp, until a write removes the last of them, which can't add more.
func TestFinalizers(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithClock(clocktesting.NewFakePassiveClock(epoch))))
	created, err := pods.Create(ctx, pod(t, "web", func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Finalizers().SetValue("example.dev/a", "example.dev/b")
	}))
	dietesting.NoError(t, err)
	dietesting.NoError(t, pods.Delete(ctx, client.KeyOf(created)))
	held, err := pods.Get(ctx, client.KeyOf(created))
	dietesting.NoError(t, err)
	if ts := held.GetDeletionTimestamp(); ts == nil || !ts.Time.Equal(epoch) {
		t.Fatalf("deletionTimestamp %v", ts)
	}
	// deleting again doesn't change it
	dietesting.NoError(t, pods.Delete(ctx, client.KeyOf(held)))

	stamped, err := held.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Finalizers().AppendValue("example.dev/c")
	})
	dietesting.NoError(t, err)
	if _, err := pods.Update(ctx, stamped); !apierrors.IsInvalid(err) {
		t.Errorf("adding a finalizer while deleting: %v", err)
	}
	stamped2, err := held.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Finalizers().SetValue("example.dev/b")
	})
	dietesting.NoError(t, err)
	one, err := pods.Update(ctx, stamped2)
	dietesting.NoError(t, err)
	if one.GetDeletionTimestamp() == nil {
		t.Error("the deletion timestamp went")
	}
	// removing the last returns the object, and removes it
	stamped3, err := one.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Finalizers().Clear()
	})
	dietesting.NoError(t, err)
	last, err := pods.Update(ctx, stamped3)
	dietesting.NoError(t, err)
	if last.GetDeletionTimestamp() == nil || len(last.GetFinalizers()) != 0 {
		t.Errorf("the last write: %v, %v", last.GetDeletionTimestamp(), last.GetFinalizers())
	}
	if _, err := pods.Get(ctx, client.KeyOf(created)); !apierrors.IsNotFound(err) {
		t.Errorf("after the last finalizer: %v", err)
	}
}

// A delete's preconditions must hold.
func TestDeletePreconditions(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(pod(t, "web")))
	pods := client.For[*diecorev1.PodDie](c)
	got, err := pods.Get(ctx, client.KeyOf(pod(t, "web")))
	dietesting.NoError(t, err)
	other := types.UID("other")
	if err := pods.Delete(ctx, client.KeyOf(got), client.Preconditions{UID: &other}); !apierrors.IsConflict(err) {
		t.Errorf("of another uid: %v", err)
	}
	stale := "0"
	if err := pods.Delete(ctx, client.KeyOf(got), client.Preconditions{ResourceVersion: &stale}); !apierrors.IsConflict(err) {
		t.Errorf("of a stale resource version: %v", err)
	}
	// an object read and since changed is stale
	stamped, err := got.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Labels().Set("app", "web")
	})
	dietesting.NoError(t, err)
	changed, err := pods.Update(ctx, stamped)
	dietesting.NoError(t, err)
	if err := pods.Delete(ctx, client.KeyOf(got), client.PreconditionsOf(got)); !apierrors.IsConflict(err) {
		t.Errorf("of an object changed since it was read: %v", err)
	}
	dietesting.NoError(t, pods.Delete(ctx, client.KeyOf(changed), client.PreconditionsOf(changed)))
}

// DeleteAllOf deletes the objects its selectors select, each as a delete
// would.
func TestDeleteAllOf(t *testing.T) {
	ctx := context.Background()
	labeled := func(name, app string, fns ...func(*diecorev1.PodDieMut) error) *diecorev1.PodDie {
		return pod(t, name, append(fns, func(m *diecorev1.PodDieMut) error { return m.Metadata().Labels().Set("app", app) })...)
	}
	elsewhere := labeled("elsewhere", "web", func(m *diecorev1.PodDieMut) error { return m.Metadata().Namespace().Set("other") })
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(
		labeled("a", "web"), labeled("b", "web"), labeled("c", "db"), elsewhere,
		labeled("held", "web", func(m *diecorev1.PodDieMut) error {
			return m.Metadata().Finalizers().SetValue("example.dev/x")
		}),
	)))
	dietesting.NoError(t, pods.DeleteAllOf(ctx, client.InNamespace("default"), client.MatchingLabels{"app": "web"}))
	list, err := pods.List(ctx)
	dietesting.NoError(t, err)
	var left []string
	for _, p := range list.Items {
		left = append(left, p.GetNamespace()+"/"+p.GetName())
		if p.GetName() == "held" && p.GetDeletionTimestamp() == nil {
			t.Error("the pod with a finalizer has no deletion timestamp")
		}
	}
	slices.Sort(left)
	if want := []string{"default/c", "default/held", "other/elsewhere"}; !slices.Equal(left, want) {
		t.Errorf("left %v, want %v", left, want)
	}
}

// A deleted object's dependents are collected: deleted, by default, in the
// background, or first, in the foreground; or orphaned.
func TestGarbageCollection(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		policy metav1.DeletionPropagation
		gone   bool
	}{
		{"", true},
		{metav1.DeletePropagationBackground, true},
		{metav1.DeletePropagationForeground, true},
		{metav1.DeletePropagationOrphan, false},
	} {
		t.Run(string(tc.policy), func(t *testing.T) {
			c := fake.New(scheme(t))
			cms := client.For[*diecorev1.ConfigMapDie](c)
			stamped, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
				return errors.Join(
					m.Metadata().Namespace().Set("default"),
					m.Metadata().Name().Set("owner"),
				)
			})
			dietesting.NoError(t, err)
			owner, err := cms.Create(ctx, stamped)
			dietesting.NoError(t, err)
			owned := func(name string) *diecorev1.PodDie {
				return pod(t, name, func(m *diecorev1.PodDieMut) error {
					ref := m.Metadata().OwnerReferences().At(owner.GetUID())
					return errors.Join(
						ref.APIVersion().Set("v1"),
						ref.Kind().Set("ConfigMap"),
						ref.Name().Set("owner"),
					)
				})
			}
			pods := client.For[*diecorev1.PodDie](c)
			_, err = pods.Create(ctx, owned("dependent"))
			dietesting.NoError(t, err)
			_, err = pods.Create(ctx, pod(t, "unrelated"))
			dietesting.NoError(t, err)

			var opts []client.DeleteOption
			if tc.policy != "" {
				opts = append(opts, client.PropagationPolicy(tc.policy))
			}
			dietesting.NoError(t, cms.Delete(ctx, client.KeyOf(owner), opts...))
			got, err := pods.Get(ctx, client.KeyOf(owned("dependent")))
			if tc.gone {
				if !apierrors.IsNotFound(err) {
					t.Errorf("the dependent: %v", err)
				}
			} else if err != nil || len(got.GetOwnerReferences()) != 0 {
				t.Errorf("the orphan: %v, owners %v", err, got.GetOwnerReferences())
			}
			if _, err := pods.Get(ctx, client.KeyOf(pod(t, "unrelated"))); err != nil {
				t.Errorf("the unrelated pod: %v", err)
			}
		})
	}
}

func widget(t *testing.T, fns ...func(*examplewidgetv1.WidgetDieMut) error) *examplewidgetv1.WidgetDie {
	t.Helper()
	d, err := examplewidgetv1.WidgetBlank.DieStamp(func(m *examplewidgetv1.WidgetDieMut) error {
		if err := errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("web"),
			m.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		); err != nil {
			return err
		}
		for _, fn := range fns {
			if err := fn(m); err != nil {
				return err
			}
		}
		return nil
	})
	dietesting.NoError(t, err)
	return d
}

func widgets(t *testing.T, opts ...fake.Option) client.TypedClient[*examplewidgetv1.WidgetDie] {
	t.Helper()
	cs := scheme(t)
	dietesting.NoError(t, examplewidgetv1.SchemeBuilder.AddToComposite(cs))
	return client.For[*examplewidgetv1.WidgetDie](fake.New(cs, opts...))
}

// A kind with dies is validated by them, by their markers and their own
// methods, unless told not to, and defaulted by them only when told to.
func TestAdmission(t *testing.T) {
	ctx := context.Background()
	http := func(m *examplewidgetv1.WidgetDieMut) error {
		return m.Spec().Ports().At("http").Name().Set("http")
	}

	// not defaulted by default
	plain, err := widgets(t).Create(ctx, widget(t, http))
	dietesting.NoError(t, err)
	if got := plain.Spec().Ports().At("http").Port().Get(); got != 0 {
		t.Errorf("port %d, defaulted without defaulting", got)
	}

	// a port's number defaults to 80, by its die
	ws := widgets(t, fake.WithDefaulting())
	created, err := ws.Create(ctx, widget(t, http))
	dietesting.NoError(t, err)
	if got := created.Spec().Ports().At("http").Port().Get(); got != 80 {
		t.Errorf("port %d, want the default", got)
	}

	// a reserved port is refused, by its die; a required field by its marker
	if _, err := ws.Create(ctx, widget(t, func(m *examplewidgetv1.WidgetDieMut) error {
		return errors.Join(
			m.Metadata().Name().Set("ssh"),
			m.Spec().Ports().At("ssh").Port().Set(22),
		)
	})); !apierrors.IsInvalid(err) || !strings.Contains(err.Error(), "reserved for ssh") {
		t.Errorf("port 22: %v", err)
	}
	stamped, err := examplewidgetv1.WidgetBlank.DieStamp(func(m *examplewidgetv1.WidgetDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("bare"),
		)
	})
	dietesting.NoError(t, err)
	if _, err := ws.Create(ctx, stamped); !apierrors.IsInvalid(err) || !strings.Contains(err.Error(), "spec.template") {
		t.Errorf("without a template: %v", err)
	}

	// an update's rules: a named port's number may not change, nor a port go
	stamped2, err := created.DieStamp(func(m *examplewidgetv1.WidgetDieMut) error {
		return m.Spec().Ports().At("http").Port().Set(8080)
	})
	dietesting.NoError(t, err)
	if _, err := ws.Update(ctx, stamped2); !apierrors.IsInvalid(err) {
		t.Errorf("changing a port's number: %v", err)
	}
	stamped3, err := created.DieStamp(func(m *examplewidgetv1.WidgetDieMut) error {
		return m.Spec().Ports().Clear()
	})
	dietesting.NoError(t, err)
	if _, err := ws.Update(ctx, stamped3); !apierrors.IsInvalid(err) {
		t.Errorf("removing a port: %v", err)
	}

	// without validation, nor defaulting, anything goes
	lax := widgets(t, fake.WithoutValidation())
	got, err := lax.Create(ctx, widget(t, func(m *examplewidgetv1.WidgetDieMut) error {
		return errors.Join(
			m.Spec().Ports().At("ssh").Port().Set(22),
			m.Spec().Ports().At("http").Name().Set("http"),
		)
	}))
	dietesting.NoError(t, err)
	if got.Spec().Ports().At("http").Port().Get() != 0 {
		t.Error("defaulted without defaulting")
	}
}

// Defaulting and validation are switched for each kind: here on for every
// kind but widgets, and off for every kind but widgets.
func TestAdmissionByKind(t *testing.T) {
	ctx := context.Background()
	gvk := examplewidgetv1.SchemeGroupVersion.WithKind("Widget")
	ssh := widget(t, func(m *examplewidgetv1.WidgetDieMut) error {
		return m.Spec().Ports().At("ssh").Port().Set(22)
	})
	if _, err := widgets(t, fake.WithoutValidation(gvk)).Create(ctx, ssh); err != nil {
		t.Errorf("widgets aren't validated: %v", err)
	}
	if _, err := widgets(t, fake.WithoutValidation(), fake.WithValidation(gvk)).Create(ctx, ssh); !apierrors.IsInvalid(err) {
		t.Errorf("only widgets are validated: %v", err)
	}
	created, err := widgets(t, fake.WithDefaulting(), fake.WithoutDefaulting(gvk)).Create(ctx, widget(t, func(m *examplewidgetv1.WidgetDieMut) error {
		return m.Spec().Ports().At("http").Name().Set("http")
	}))
	dietesting.NoError(t, err)
	if got := created.Spec().Ports().At("http").Port().Get(); got != 0 {
		t.Errorf("port %d, widgets defaulted", got)
	}
}

// A kind with a Go type merges by its dies' structure: here two managers'
// ports, of a list map, by their names, where a schema deduced from the
// object would have had the list conflict as a whole.
func TestSchemaMerges(t *testing.T) {
	ctx := context.Background()
	ws := widgets(t)
	_, err := ws.Apply(ctx, ac(widget(t, func(m *examplewidgetv1.WidgetDieMut) error {
		return m.Spec().Ports().At("http").Port().Set(8080)
	})), client.FieldOwner("a"))
	dietesting.NoError(t, err)
	got, err := ws.Apply(ctx, ac(widget(t, func(m *examplewidgetv1.WidgetDieMut) error {
		return m.Spec().Ports().At("grpc").Port().Set(9090)
	})), client.FieldOwner("b"))
	dietesting.NoError(t, err)
	if keys := got.Spec().Ports().Keys(); !slices.Equal(keys, []string{"http", "grpc"}) {
		t.Errorf("ports %v", keys)
	}
	// each owns its own port: b's setting a's conflicts, as a deduced schema
	// would have had any of b's ports conflict
	if _, err := ws.Apply(ctx, ac(widget(t, func(m *examplewidgetv1.WidgetDieMut) error {
		return errors.Join(
			m.Spec().Ports().At("grpc").Port().Set(9090),
			m.Spec().Ports().At("http").Port().Set(8081),
		)
	})), client.FieldOwner("b")); !apierrors.IsConflict(err) {
		t.Errorf("setting another manager's port: %v", err)
	}
}

// A write of the status subresource owns, and changes, only the status.
func TestStatusOwnsOnlyStatus(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(schemes.Default(), fake.WithObjects(pod(t, "web"))))
	got, err := pods.SubResource("status").Apply(ctx, ac(pod(t, "web", func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Labels().Set("ignored", "true"),
			m.Status().Phase().Set(corev1.PodRunning),
		)
	})), client.FieldOwner("kubelet"))
	dietesting.NoError(t, err)
	if got.Status().Phase().Get() != corev1.PodRunning || got.GetLabels()["ignored"] != "" {
		t.Errorf("phase %q, labels %v", got.Status().Phase().Get(), got.GetLabels())
	}
	for _, f := range got.GetManagedFields() {
		if f.Manager == "kubelet" && f.FieldsV1 != nil && strings.Contains(string(f.FieldsV1.GetRawBytes()), "f:metadata") {
			t.Errorf("the status writer owns metadata: %s", f.FieldsV1.GetRawBytes())
		}
	}
}
