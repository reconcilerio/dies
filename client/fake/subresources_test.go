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

	certificatesv1 "k8s.io/api/certificates/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clocktesting "k8s.io/utils/clock/testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dieauthenticationv1 "reconciler.io/dies/apis/v2/authentication/v1"
	dieautoscalingv1 "reconciler.io/dies/apis/v2/autoscaling/v1"
	diecertificatesv1 "reconciler.io/dies/apis/v2/certificates/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diepolicyv1 "reconciler.io/dies/apis/v2/policy/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func deployment(t *testing.T) *dieappsv1.DeploymentDie {
	t.Helper()
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("web"),
			m.Spec().Replicas().Set(2),
			m.Spec().Selector().MatchLabels().Set("app", "web"),
			m.Spec().Template().Metadata().Labels().Set("app", "web"),
			m.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.

		// A deployment's scale is a Scale of its replicas and selector, which an
		// update or patch of it sets.
		NoError(t, err)
	return stamped

}

func TestScale(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(deployment(t)))
	deployments := client.For[*dieappsv1.DeploymentDie](c)
	scale := client.SubResourceFor[*dieautoscalingv1.ScaleDie](deployments.SubResource("scale"))

	s, err := scale.Get(ctx, client.KeyOf(deployment(t)))
	dietesting.NoError(t, err)
	if s.Spec().Replicas().Get() != 2 || s.Status().Selector().Get() != "app=web" || s.GetName() != "web" {
		t.Errorf("scale %s", s.DieRelease())
	}

	stamped, err := s.DieStamp(func(m *dieautoscalingv1.ScaleDieMut) error {
		return m.Spec().Replicas().Set(5)
	})
	dietesting.NoError(t, err)
	s, err = scale.Update(ctx, client.KeyOf(deployment(t)), stamped, client.FieldOwner("hpa"))
	dietesting.NoError(t, err)
	got, err := deployments.Get(ctx, client.KeyOf(deployment(t)))
	dietesting.NoError(t, err)
	if s.Spec().Replicas().Get() != 5 || got.Spec().Replicas().Get() != 5 || got.GetGeneration() != 2 {
		t.Errorf("after an update: scale %d, deployment %d, generation %d", s.Spec().Replicas().Get(), got.Spec().Replicas().Get(), got.GetGeneration())
	}
	for _, f := range got.GetManagedFields() {
		if f.Manager == "hpa" && (f.Subresource != "scale" || !strings.Contains(f.FieldsV1.GetRawString(), "f:replicas") || strings.Contains(f.FieldsV1.GetRawString(), "f:template")) {
			t.Errorf("the scaler owns %s of %q", f.FieldsV1.GetRawString(), f.Subresource)
		}
	}

	// a patch, of the Scale's intent
	s, err = s.DieStamp(func(m *dieautoscalingv1.ScaleDieMut) error {
		return m.Spec().Replicas().Set(7)
	})
	dietesting.NoError(t, err)
	s, err = scale.Patch(ctx, client.KeyOf(deployment(t)), client.Intent(s))
	dietesting.NoError(t, err)
	if s.Spec().Replicas().Get() != 7 {
		t.Errorf("after a patch: %d", s.Spec().Replicas().Get())
	}

	// a stale scale conflicts
	stale, err := s.DieStamp(func(m *dieautoscalingv1.ScaleDieMut) error {
		return errors.Join(
			m.Metadata().ResourceVersion().Set("1"),
			m.Spec().Replicas().Set(1),
		)
	})
	dietesting.NoError(t, err)
	if _, err := scale.Update(ctx, client.KeyOf(deployment(t)), stale); !apierrors.IsConflict(err) {
		t.Errorf("a stale scale: %v", err)
	}
	// a kind without a scale has none
	if _, err := scale.Get(ctx, client.KeyOf(pod(t, "web")), client.OfKind(schema.GroupVersionKind{Version: "v1", Kind: "Pod"})); !apierrors.IsNotFound(err) {
		t.Errorf("a pod's scale: %v", err)
	}
}

// A custom resource's scale is at the paths its kind says.
func TestScaleOfCustomPaths(t *testing.T) {
	ctx := context.Background()
	gvk := schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Fleet"}
	fleet := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "acme.dev/v1", "kind": "Fleet",
		"metadata": map[string]any{"namespace": "default", "name": "web"},
		"spec":     map[string]any{"size": int64(3)},
		"status":   map[string]any{"size": int64(2), "selector": "fleet=web"},
	}}
	c := fake.New(scheme(t), fake.WithKind(gvk, schemes.Resource{
		Namespaced: true, Subresources: []string{"scale", "status"},
		Scale: &schemes.Scale{SpecReplicasPath: ".spec.size", StatusReplicasPath: ".status.size", LabelSelectorPath: ".status.selector"},
	}), fake.WithObjects(fleet))
	fleets := client.ForKind[*unstructured.Unstructured](c, gvk)
	scale := client.SubResourceFor[*dieautoscalingv1.ScaleDie](fleets.SubResource("scale"))
	s, err := scale.Get(ctx, client.KeyOf(fleet))
	dietesting.NoError(t, err)
	if s.Spec().Replicas().Get() != 3 || s.Status().Replicas().Get() != 2 || s.Status().Selector().Get() != "fleet=web" {
		t.Errorf("scale %s", s.DieRelease())
	}
	stamped, err := s.DieStamp(func(m *dieautoscalingv1.ScaleDieMut) error {
		return m.Spec().Replicas().Set(4)
	})
	dietesting.NoError(t, err)
	_, err = scale.Update(ctx, client.KeyOf(fleet), stamped)
	dietesting.NoError(t, err)
	got, err := fleets.Get(ctx, client.KeyOf(fleet))
	dietesting.NoError(t, err)
	if size, _, _ := unstructured.NestedInt64(got.Object, "spec", "size"); size != 4 {
		t.Errorf("size %d", size)
	}
}

// An eviction deletes the pod, as a delete would.
func TestEviction(t *testing.T) {
	ctx := context.Background()
	held := pod(t, "held", func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Finalizers().SetValue("example.dev/x")
	})
	c := fake.New(scheme(t), fake.WithObjects(pod(t, "web"), held))
	evictions := client.SubResourceFor[*diepolicyv1.EvictionDie](client.For[*diecorev1.PodDie](c).SubResource("eviction"))
	got, err := evictions.Create(ctx, client.KeyOf(pod(t, "web")), diepolicyv1.EvictionBlank)
	dietesting.NoError(t, err)
	if got != nil {
		t.Errorf("the response of a Status is %v", got)
	}
	pods := client.For[*diecorev1.PodDie](c)
	if _, err := pods.Get(ctx, client.KeyOf(pod(t, "web"))); !apierrors.IsNotFound(err) {
		t.Errorf("the evicted pod: %v", err)
	}
	_, err = evictions.Create(ctx, client.KeyOf(held), diepolicyv1.EvictionBlank)
	dietesting.NoError(t, err)
	if p, err := pods.Get(ctx, client.KeyOf(held)); err != nil || p.GetDeletionTimestamp() == nil {
		t.Errorf("the evicted pod with a finalizer: %v, %v", err, p)
	}
	if _, err := evictions.Create(ctx, client.KeyOf(pod(t, "missing")), diepolicyv1.EvictionBlank); !apierrors.IsNotFound(err) {
		t.Errorf("a missing pod: %v", err)
	}
}

// A binding binds a pod to a node, once.
func TestBinding(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(pod(t, "web")))
	bindings := client.SubResourceFor[*diecorev1.BindingDie](client.For[*diecorev1.PodDie](c).SubResource("binding"))
	to := func(node string) *diecorev1.BindingDie {
		stamped, err := diecorev1.BindingBlank.DieStamp(func(m *diecorev1.BindingDieMut) error {
			return errors.Join(
				m.Target().Kind().Set("Node"),
				m.Target().Name().Set(node),
			)
		})
		dietesting.NoError(t, err)
		return stamped

	}
	_, err := bindings.Create(ctx, client.KeyOf(pod(t, "web")), to("node-1"))
	dietesting.NoError(t, err)
	got, err := client.For[*diecorev1.PodDie](c).Get(ctx, client.KeyOf(pod(t, "web")))
	dietesting.NoError(t, err)
	if got.Spec().NodeName().Get() != "node-1" {
		t.Errorf("nodeName %q", got.Spec().NodeName().Get())
	}
	if _, err := bindings.Create(ctx, client.KeyOf(pod(t, "web")), to("node-2")); !apierrors.IsConflict(err) {
		t.Errorf("binding a bound pod: %v", err)
	}
}

// A service account's token is of a counter, expiring as asked.
func TestToken(t *testing.T) {
	ctx := context.Background()
	sa, err := diecorev1.ServiceAccountBlank.DieStamp(func(m *diecorev1.ServiceAccountDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("robot"),
		)
	})
	dietesting.NoError(t, err)
	c := fake.New(scheme(t), fake.WithObjects(sa), fake.WithClock(clocktesting.NewFakePassiveClock(epoch)))
	tokens := client.SubResourceFor[*dieauthenticationv1.TokenRequestDie](client.For[*diecorev1.ServiceAccountDie](c).SubResource("token"))
	stamped, err := dieauthenticationv1.TokenRequestBlank.DieStamp(func(m *dieauthenticationv1.TokenRequestDieMut) error {
		return m.Spec().ExpirationSeconds().Set(600)
	})
	dietesting.NoError(t, err)
	got, err := tokens.Create(ctx, client.KeyOf(sa), stamped)
	dietesting.NoError(t, err)
	if got.Status().Token().Get() != "fake-token-default-robot-001" || !got.Status().ExpirationTimestamp().Get().Time.Equal(epoch.Add(10*time.Minute)) {
		t.Errorf("token %q, expires %v", got.Status().Token().Get(), got.Status().ExpirationTimestamp().Get())
	}
	again, err := tokens.Create(ctx, client.KeyOf(sa), dieauthenticationv1.TokenRequestBlank)
	dietesting.NoError(t, err)
	if again.Status().Token().Get() != "fake-token-default-robot-002" || !again.Status().ExpirationTimestamp().Get().Time.Equal(epoch.Add(time.Hour)) {
		t.Errorf("token %q, expires %v", again.Status().Token().Get(), again.Status().ExpirationTimestamp().Get())
	}
}

// A subresource of the object's own type writes only its fields, which a
// write of the main resource keeps.
func TestSameTypeSubresources(t *testing.T) {
	ctx := context.Background()

	t.Run("finalize", func(t *testing.T) {
		ns, err := diecorev1.NamespaceBlank.DieStamp(func(m *diecorev1.NamespaceDieMut) error {
			return errors.Join(
				m.Metadata().Name().Set("team"),
				m.Spec().Finalizers().SetValue(corev1.FinalizerKubernetes),
			)
		})
		dietesting.NoError(t, err)
		namespaces := client.For[*diecorev1.NamespaceDie](fake.New(scheme(t), fake.WithObjects(ns)))
		got, err := namespaces.Get(ctx, client.KeyOf(ns))
		dietesting.NoError(t, err)
		stamped, err := got.DieStamp(func(m *diecorev1.NamespaceDieMut) error {
			return errors.Join(
				m.Spec().Finalizers().Clear(),
				m.Metadata().Labels().Set("team", "a"),
			)
		})
		dietesting.NoError(t, err)
		kept, err := namespaces.Update(ctx, stamped)
		dietesting.NoError(t, err)
		if kept.Spec().Finalizers().Len() != 1 || kept.GetLabels()["team"] != "a" {
			t.Errorf("a main write: finalizers %v, labels %v", kept.DieRelease().Spec.Finalizers, kept.GetLabels())
		}
		stamped2, err := kept.DieStamp(func(m *diecorev1.NamespaceDieMut) error {
			return errors.Join(
				m.Spec().Finalizers().Clear(),
				m.Metadata().Labels().Set("team", "b"),
			)
		})
		dietesting.NoError(t, err)
		finalized, err := namespaces.SubResource("finalize").Update(ctx, stamped2)
		dietesting.NoError(t, err)
		if finalized.Spec().Finalizers().Len() != 0 || finalized.GetLabels()["team"] != "a" {
			t.Errorf("a finalize write: finalizers %v, labels %v", finalized.DieRelease().Spec.Finalizers, finalized.GetLabels())
		}
	})

	t.Run("approval", func(t *testing.T) {
		csr, err := diecertificatesv1.CertificateSigningRequestBlank.DieStamp(func(m *diecertificatesv1.CertificateSigningRequestDieMut) error {
			return errors.Join(
				m.Metadata().Name().Set("web"),
				m.Spec().SignerName().Set("example.dev/signer"),
			)
		})
		dietesting.NoError(t, err)
		csrs := client.For[*diecertificatesv1.CertificateSigningRequestDie](fake.New(scheme(t), fake.WithObjects(csr), fake.WithoutValidation()))
		got, err := csrs.Get(ctx, client.KeyOf(csr))
		dietesting.NoError(t, err)
		stamped3, err := got.DieStamp(func(m *diecertificatesv1.CertificateSigningRequestDieMut) error {
			return errors.Join(
				m.Status().Conditions().At(certificatesv1.CertificateApproved).Status().Set(corev1.ConditionTrue),
				m.Spec().SignerName().Set("example.dev/other"),
			)
		})
		dietesting.NoError(t, err)
		approved, err := csrs.SubResource("approval").Update(ctx, stamped3)
		dietesting.NoError(t, err)
		if !approved.Status().Conditions().Has(certificatesv1.CertificateApproved) || approved.Spec().SignerName().Get() != "example.dev/signer" {
			t.Errorf("an approval: %s", approved.DieRelease().Status.Conditions)
		}
	})

	t.Run("ephemeralcontainers", func(t *testing.T) {
		pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(pod(t, "web"))))
		got, err := pods.Get(ctx, client.KeyOf(pod(t, "web")))
		dietesting.NoError(t, err)
		debug := func(d *diecorev1.PodDie, name string) *diecorev1.PodDie {
			d, err := d.DieStamp(func(m *diecorev1.PodDieMut) error {
				return m.Spec().EphemeralContainers().At(name).Image().Set("busybox")
			})
			dietesting.NoError(t, err)
			return d
		}
		main, err := pods.Update(ctx, debug(got, "ignored"))
		dietesting.NoError(t, err)
		if main.Spec().EphemeralContainers().Len() != 0 {
			t.Errorf("a main write added %v", main.Spec().EphemeralContainers().Keys())
		}
		added, err := pods.SubResource("ephemeralcontainers").Update(ctx, debug(main, "debugger"))
		dietesting.NoError(t, err)
		if keys := added.Spec().EphemeralContainers().Keys(); !slices.Equal(keys, []string{"debugger"}) {
			t.Errorf("ephemeral containers %v", keys)
		}
	})
}
