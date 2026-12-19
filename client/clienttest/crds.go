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

package clienttest

import (
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-api/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/utils/ptr"

	"reconciler.io/dies/client/v2"
)

// gadgets returns a custom resource definition of gadgets, of the test's
// group, served at the versions given, the first stored, each of a spec of
// any fields, with status and scale subresources.
func (s *suite) gadgets(versions ...string) *apiextensionsv1.CustomResourceDefinition {
	if len(versions) == 0 {
		versions = []string{"v1"}
	}
	crd := &apiextensionsv1.CustomResourceDefinition{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apiextensions.k8s.io/v1", Kind: "CustomResourceDefinition"},
		ObjectMeta: metav1.ObjectMeta{Name: "gadgets." + s.group()},
		Spec: apiextensionsv1.CustomResourceDefinitionSpec{
			Group: s.group(),
			Names: apiextensionsv1.CustomResourceDefinitionNames{Plural: "gadgets", Singular: "gadget", Kind: "Gadget", ListKind: "GadgetList"},
			Scope: apiextensionsv1.NamespaceScoped,
		},
	}
	for i, v := range versions {
		crd.Spec.Versions = append(crd.Spec.Versions, apiextensionsv1.CustomResourceDefinitionVersion{
			Name: v, Served: true, Storage: i == 0,
			Schema: &apiextensionsv1.CustomResourceValidation{OpenAPIV3Schema: &apiextensionsv1.JSONSchemaProps{
				Type: "object",
				Properties: map[string]apiextensionsv1.JSONSchemaProps{
					"spec": {Type: "object", XPreserveUnknownFields: ptr.To(true), Properties: map[string]apiextensionsv1.JSONSchemaProps{
						"size":  {Type: "integer"},
						"color": {Type: "string"},
					}},
					"status": {Type: "object", XPreserveUnknownFields: ptr.To(true), Properties: map[string]apiextensionsv1.JSONSchemaProps{
						"size": {Type: "integer"},
					}},
				},
			}},
			Subresources: &apiextensionsv1.CustomResourceSubresources{
				Status: &apiextensionsv1.CustomResourceSubresourceStatus{},
				Scale:  &apiextensionsv1.CustomResourceSubresourceScale{SpecReplicasPath: ".spec.size", StatusReplicasPath: ".status.size"},
			},
		})
	}
	return crd
}

func (s *suite) gadget(version, name string, size int64) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"size": size}}}
	u.SetGroupVersionKind(schema.GroupVersionKind{Group: s.group(), Version: version, Kind: "Gadget"})
	u.SetNamespace(s.namespace())
	u.SetName(name)
	return u
}

var _ = register("CustomResources", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	gvk := schema.GroupVersionKind{Group: s.group(), Version: "v1", Kind: "Gadget"}
	gadgets := client.ForKind[*unstructured.Unstructured](s.Client, gvk)
	s.installCRD(s.gadgets())

	created, err := gadgets.Create(ctx, s.gadget("v1", "web", 2))
	s.noError(err)
	withStatus := created.DeepCopy()
	s.noError(unstructured.SetNestedField(withStatus.Object, int64(1), "status", "size"))
	s.noError(unstructured.SetNestedField(withStatus.Object, int64(9), "spec", "size"))
	st, err := gadgets.SubResource("status").Update(ctx, withStatus)
	s.noError(err)
	if size, _, _ := unstructured.NestedInt64(st.Object, "status", "size"); size != 1 {
		t.Errorf("status size %d", size)
	}
	if size, _, _ := unstructured.NestedInt64(st.Object, "spec", "size"); size != 2 {
		t.Errorf("a status update wrote the spec: size %d", size)
	}
	l, err := gadgets.List(ctx, client.InNamespace(s.namespace()))
	s.noError(err)
	if len(l.Items) != 1 {
		t.Errorf("listed %d", len(l.Items))
	}
})
