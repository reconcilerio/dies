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
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/conversion"

	dieclient "reconciler.io/dies/client/v2"
	diefake "reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/examples/clients/crclient"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Two versions of a kind, as controller-runtime converts them: v2 the hub,
// v1 a spoke whose size is v2's teeth.

var (
	gv1 = schema.GroupVersion{Group: "acme.dev", Version: "v1"}
	gv2 = schema.GroupVersion{Group: "acme.dev", Version: "v2"}
)

type CogV1 struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              struct {
		Size int64 `json:"size,omitempty"`
	} `json:"spec,omitempty"`
}

func (c *CogV1) DeepCopyObject() runtime.Object {
	out := *c
	c.DeepCopyInto(&out.ObjectMeta)
	return &out
}

func (c *CogV1) ConvertTo(dst conversion.Hub) error {
	h := dst.(*CogV2)
	h.ObjectMeta = c.ObjectMeta
	h.Spec.Teeth = c.Spec.Size
	return nil
}

func (c *CogV1) ConvertFrom(src conversion.Hub) error {
	h := src.(*CogV2)
	c.ObjectMeta = h.ObjectMeta
	c.Spec.Size = h.Spec.Teeth
	return nil
}

type CogV2 struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              struct {
		Teeth int64 `json:"teeth,omitempty"`
	} `json:"spec,omitempty"`
}

func (c *CogV2) DeepCopyObject() runtime.Object {
	out := *c
	c.DeepCopyInto(&out.ObjectMeta)
	return &out
}

func (*CogV2) Hub() {}

// A fake converts a kind's versions as controller-runtime's conversion
// webhook does, of a scheme of its Go types.
func TestControllerRuntimeConversion(t *testing.T) {
	ctx := context.Background()
	goTypes := runtime.NewScheme()
	goTypes.AddKnownTypeWithName(gv1.WithKind("Cog"), &CogV1{})
	goTypes.AddKnownTypeWithName(gv2.WithKind("Cog"), &CogV2{})
	metav1.AddToGroupVersion(goTypes, gv1)
	metav1.AddToGroupVersion(goTypes, gv2)

	f := diefake.New(schemes.Default(),
		diefake.WithKind(gv1.WithKind("Cog"), schemes.Resource{Namespaced: true}),
		diefake.WithKind(gv2.WithKind("Cog"), schemes.Resource{Namespaced: true}),
		diefake.WithConversion(gv2.WithKind("Cog"), crclient.Conversion(goTypes)),
	)
	v1 := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"size": int64(12)}}}
	v1.SetGroupVersionKind(gv1.WithKind("Cog"))
	v1.SetNamespace("default")
	v1.SetName("cog")
	_, err := dieclient.ForKind[*unstructured.Unstructured](f, gv1.WithKind("Cog")).Create(ctx, v1)
	dietesting.NoError(t, err)

	got, err := dieclient.ForKind[*unstructured.Unstructured](f, gv2.WithKind("Cog")).Get(ctx, dieclient.ObjectKey{Namespace: "default", Name: "cog"})
	dietesting.NoError(t, err)
	if teeth, _, _ := unstructured.NestedInt64(got.Object, "spec", "teeth"); teeth != 12 {
		t.Errorf("as v2 %v", got.Object)
	}
}
