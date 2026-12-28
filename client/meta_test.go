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

package client_test

import (
	"errors"
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	_ "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func TestFinalizerPatches(t *testing.T) {
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{ResourceVersion: "7"}}
	p, ok := client.AddFinalizer(cm, "a")
	if !ok {
		t.Fatal("no patch")
	}
	data, err := p.Data()
	dietesting.NoError(t, err)
	if string(data) != `[{"op":"test","path":"/metadata/resourceVersion","value":"7"},{"op":"add","path":"/metadata/finalizers","value":["a"]}]` {
		t.Errorf("add to none: %s", data)
	}
	cm.Finalizers = []string{"x", "a/b"}
	p, _ = client.AddFinalizer(cm, "a")
	data, _ = p.Data()
	if string(data) != `[{"op":"test","path":"/metadata/finalizers","value":["x","a/b"]},{"op":"add","path":"/metadata/finalizers/-","value":"a"}]` {
		t.Errorf("add: %s", data)
	}
	if _, ok := client.AddFinalizer(cm, "x"); ok {
		t.Error("a patch adding a finalizer there")
	}
	p, _ = client.RemoveFinalizer(cm, "a/b")
	data, _ = p.Data()
	if string(data) != `[{"op":"test","path":"/metadata/finalizers/1","value":"a/b"},{"op":"remove","path":"/metadata/finalizers/1"}]` {
		t.Errorf("remove: %s", data)
	}
	if _, ok := client.RemoveFinalizer(cm, "none"); ok || !client.HasFinalizer(cm, "x") || client.HasFinalizer(cm, "none") {
		t.Error("has")
	}
}

func TestOwnerReferences(t *testing.T) {
	c := fake.New(schemes.Default())
	owner := &corev1.ConfigMap{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"}, ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "owner", UID: "1"}}
	owned := diecorev1.SecretDieBlank.DieStamp(func(m *diecorev1.SecretDieMut) {
		m.Metadata().Namespace().Set("a")
		m.Metadata().Name().Set("owned")
	})
	ref, err := client.ControllerReferenceOf(c, owner, owned)
	dietesting.NoError(t, err)
	if ref.APIVersion != "v1" || ref.Kind != "ConfigMap" || ref.Name != "owner" || ref.UID != "1" || !*ref.Controller || !*ref.BlockOwnerDeletion {
		t.Errorf("ref %+v", ref)
	}
	controlled := client.WithOwnerReference(owned, ref)
	if len(owned.GetOwnerReferences()) != 0 {
		t.Error("the object given was changed")
	}
	if !client.IsControlledBy(controlled, owner) || client.ControllerOf(controlled).Name != "owner" {
		t.Errorf("controller %v", client.ControllerOf(controlled))
	}
	// the same reference again replaces it
	if refs := client.WithOwnerReference(controlled, ref).GetOwnerReferences(); len(refs) != 1 {
		t.Errorf("refs %v", refs)
	}
	keys, err := client.OwnersOf(c, controlled, schema.GroupKind{Kind: "ConfigMap"})
	dietesting.NoError(t, err)
	if len(keys) != 1 || keys[0] != (client.ObjectKey{Namespace: "a", Name: "owner"}) {
		t.Errorf("owners %v", keys)
	}

	other := owner.DeepCopy()
	other.Name, other.UID = "other", "2"
	var owned2 *client.AlreadyOwnedError
	if _, err := client.ControllerReferenceOf(c, other, controlled); !errors.As(err, &owned2) || owned2.Owner.Name != "owner" {
		t.Errorf("another controller: %v", err)
	}
	if _, err := client.OwnerReferenceOf(c, other, controlled); err != nil {
		t.Errorf("another owner: %v", err)
	}
	elsewhere := owner.DeepCopy()
	elsewhere.Namespace = "b"
	if _, err := client.OwnerReferenceOf(c, elsewhere, owned); err == nil {
		t.Error("an owner of another namespace")
	}
	ns := &corev1.Namespace{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"}, ObjectMeta: metav1.ObjectMeta{Name: "a"}}
	if _, err := client.OwnerReferenceOf(c, owner, ns); err == nil {
		t.Error("a namespaced owner of a cluster-scoped object")
	}
	ns.UID = "3"
	if _, err := client.OwnerReferenceOf(c, ns, owned); err != nil {
		t.Errorf("a cluster-scoped owner: %v", err)
	}
	if _, err := client.OwnerReferenceOf(c, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "new"}}, owned); err == nil {
		t.Error("an owner without a uid")
	}
}

// A reference to an owner of a version that is no longer served is still to an
// owner of the kind.
func TestOwnersOfAVersionNoLongerServed(t *testing.T) {
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "owned", OwnerReferences: []metav1.OwnerReference{
		{APIVersion: "apps/v1beta1", Kind: "Deployment", Name: "old"},
		{APIVersion: "apps/v1", Kind: "Deployment", Name: "new"},
	}}}
	keys, err := client.OwnersOf(fake.New(schemes.Default()), obj, schema.GroupKind{Group: "apps", Kind: "Deployment"})
	dietesting.NoError(t, err)
	if want := []client.ObjectKey{{Namespace: "a", Name: "old"}, {Namespace: "a", Name: "new"}}; !slices.Equal(keys, want) {
		t.Errorf("owners %v, want %v", keys, want)
	}
}
