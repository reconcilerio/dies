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
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-api/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/utils/ptr"

	dieautoscalingv1 "reconciler.io/dies/apis/v2/autoscaling/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var gadgetGVK = schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Gadget"}

func gadgetCRD() *apiextensionsv1.CustomResourceDefinition {
	return &apiextensionsv1.CustomResourceDefinition{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apiextensions.k8s.io/v1", Kind: "CustomResourceDefinition"},
		ObjectMeta: metav1.ObjectMeta{Name: "gadgetry.acme.dev"},
		Spec: apiextensionsv1.CustomResourceDefinitionSpec{
			Group: "acme.dev",
			Names: apiextensionsv1.CustomResourceDefinitionNames{Plural: "gadgetry", Singular: "gadget", Kind: "Gadget", ListKind: "GadgetList"},
			Scope: apiextensionsv1.NamespaceScoped,
			Versions: []apiextensionsv1.CustomResourceDefinitionVersion{{
				Name: "v1", Served: true, Storage: true,
				Schema: &apiextensionsv1.CustomResourceValidation{OpenAPIV3Schema: &apiextensionsv1.JSONSchemaProps{Type: "object", XPreserveUnknownFields: ptr.To(true)}},
				Subresources: &apiextensionsv1.CustomResourceSubresources{
					Status: &apiextensionsv1.CustomResourceSubresourceStatus{},
					Scale:  &apiextensionsv1.CustomResourceSubresourceScale{SpecReplicasPath: ".spec.size", StatusReplicasPath: ".status.size"},
				},
			}},
		},
	}
}

func gadget(name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"size": int64(2)}}}
	u.SetGroupVersionKind(gadgetGVK)
	u.SetNamespace("default")
	u.SetName(name)
	return u
}

// A custom resource definition written defines its kinds, as the API
// server's does, until it is deleted.
func TestDefinedKinds(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t))
	crds := client.For[*apiextensionsv1.CustomResourceDefinition](c)
	gadgets := client.ForKind[*unstructured.Unstructured](c, gadgetGVK)

	if _, err := gadgets.Create(ctx, gadget("before")); !meta.IsNoMatchError(err) {
		t.Fatalf("a gadget before its definition: %v", err)
	}
	_, err := crds.Create(ctx, gadgetCRD())
	dietesting.NoError(t, err)
	crd, err := crds.Get(ctx, client.ObjectKey{Name: "gadgetry.acme.dev"})
	dietesting.NoError(t, err)
	if !established(crd) || crd.Status.AcceptedNames.Kind != "Gadget" {
		t.Errorf("status %+v", crd.Status)
	}

	created, err := gadgets.Create(ctx, gadget("web"))
	dietesting.NoError(t, err)
	if created.GetUID() == "" {
		t.Error("no uid")
	}
	if got := c.Dynamic.Actions()[len(c.Dynamic.Actions())-1].GetResource().Resource; got != "gadgetry" {
		t.Errorf("resource %q", got)
	}
	list, err := gadgets.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	if len(list.Items) != 1 {
		t.Errorf("%d gadgets", len(list.Items))
	}
	// of the subresources it defines
	withStatus := created.DeepCopy()
	dietesting.NoError(t, unstructured.SetNestedField(withStatus.Object, int64(1), "status", "size"))
	st, err := gadgets.SubResource("status").Update(ctx, withStatus)
	dietesting.NoError(t, err)
	if size, _, _ := unstructured.NestedInt64(st.Object, "status", "size"); size != 1 {
		t.Errorf("status size %d", size)
	}
	s, err := client.SubResourceFor[*dieautoscalingv1.ScaleDie](gadgets.SubResource("scale")).Get(ctx, client.KeyOf(created))
	dietesting.NoError(t, err)
	if s.Spec().Replicas().Get() != 2 || s.Status().Replicas().Get() != 1 {
		t.Errorf("scale %s", die.Release(s))
	}

	// and it is informed of
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cached := cache.New(c)
	i, err := cached.Inform(cctx, gadgetGVK)
	dietesting.NoError(t, err)
	dietesting.NoError(t, i.WaitForSync(cctx))
	if l, err := client.ForKind[*unstructured.Unstructured](cached, gadgetGVK).List(cctx); err != nil || len(l.Items) != 1 {
		t.Errorf("informed of %v, %v", l, err)
	}
	cancel()

	// deleting the definition deletes its kinds' objects, and they are no
	// longer served
	dietesting.NoError(t, crds.Delete(ctx, client.ObjectKey{Name: "gadgetry.acme.dev"}))
	if _, err := gadgets.Get(ctx, client.KeyOf(created)); !meta.IsNoMatchError(err) {
		t.Errorf("a gadget after its definition: %v", err)
	}
	if _, err := crds.Create(ctx, gadgetCRD()); err != nil {
		t.Fatal(err)
	}
	if _, err := gadgets.Get(ctx, client.KeyOf(created)); !apierrors.IsNotFound(err) {
		t.Errorf("a gadget of a deleted definition, defined again: %v", err)
	}
}

// A custom resource definition seeded defines its kinds.
func TestSeededDefinition(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(gadgetCRD()))
	if _, err := client.ForKind[*unstructured.Unstructured](c, gadgetGVK).Create(ctx, gadget("web")); err != nil {
		t.Error(err)
	}
}

func established(crd *apiextensionsv1.CustomResourceDefinition) bool {
	for _, c := range crd.Status.Conditions {
		if c.Type == apiextensionsv1.Established {
			return c.Status == apiextensionsv1.ConditionTrue
		}
	}
	return false
}

// A definition whose conversion is a webhook's is converted by the
// converter given the fake for its kind, as a webhook would: here v1's size
// is v2's teeth.
func TestWebhookConversion(t *testing.T) {
	ctx := context.Background()
	crd := gadgetCRD()
	crd.Spec.Versions[0].Storage = false
	v2 := crd.Spec.Versions[0]
	v2.Name, v2.Storage = "v2", true
	v2.Subresources = nil
	crd.Spec.Versions = append(crd.Spec.Versions, v2)
	crd.Spec.Conversion = &apiextensionsv1.CustomResourceConversion{Strategy: apiextensionsv1.WebhookConverter}
	rename := func(spec map[string]any, from, to string) {
		if v, ok := spec[from]; ok {
			spec[to] = v
			delete(spec, from)
		}
	}
	convert := fake.ConvertFunc(func(obj []byte, to schema.GroupVersion) ([]byte, error) {
		u := &unstructured.Unstructured{}
		if err := u.UnmarshalJSON(obj); err != nil {
			return nil, err
		}
		spec, _, _ := unstructured.NestedMap(u.Object, "spec")
		if to.Version == "v2" {
			rename(spec, "size", "teeth")
		} else {
			rename(spec, "teeth", "size")
		}
		_ = unstructured.SetNestedMap(u.Object, spec, "spec")
		u.SetAPIVersion(to.String())
		return u.MarshalJSON()
	})
	c := fake.New(scheme(t), fake.WithObjects(crd), fake.WithConversion(gadgetGVK.GroupVersion().WithKind("Gadget"), convert))
	v1s := client.ForKind[*unstructured.Unstructured](c, gadgetGVK)
	v2s := client.ForKind[*unstructured.Unstructured](c, schema.GroupVersionKind{Group: "acme.dev", Version: "v2", Kind: "Gadget"})

	_, err := v1s.Create(ctx, gadget("web"))
	dietesting.NoError(t, err)
	got, err := v2s.Get(ctx, client.ObjectKey{Namespace: "default", Name: "web"})
	dietesting.NoError(t, err)
	if teeth, _, _ := unstructured.NestedInt64(got.Object, "spec", "teeth"); teeth != 2 {
		t.Errorf("as v2 %v", got.Object)
	}
	if _, ok, _ := unstructured.NestedFieldNoCopy(got.Object, "spec", "size"); ok {
		t.Errorf("v1's size in v2: %v", got.Object)
	}
}
