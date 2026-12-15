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

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var _ = register("Finalizers", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	read, err := cms.Create(ctx, s.configMap("web", nil, nil))
	s.noError(err)
	add := func(obj *corev1.ConfigMap, f string) (*corev1.ConfigMap, error) {
		p, ok := client.AddFinalizer(obj, f)
		if !ok {
			t.Fatalf("no patch adding %s", f)
		}
		return cms.Patch(ctx, s.key("web"), p)
	}
	a, err := add(read, "suite.dies.dev/a")
	s.noError(err)
	// of none, a patch is of the resource version read: stale now
	if _, err := add(read, "suite.dies.dev/b"); !apierrors.IsInvalid(err) {
		t.Errorf("a stale add to none: %v", err)
	}
	// of some, it is of the finalizers read, whatever else changed since
	a.Data = map[string]string{"x": "1"}
	_, err = cms.Update(ctx, a)
	s.noError(err)
	b, err := add(a, "suite.dies.dev/b")
	s.noError(err)
	if len(b.Finalizers) != 2 || b.Data["x"] != "1" {
		t.Errorf("finalizers %v, data %v", b.Finalizers, b.Data)
	}
	if _, err := add(a, "suite.dies.dev/c"); !apierrors.IsInvalid(err) {
		t.Errorf("an add to finalizers changed since: %v", err)
	}
	// deleted, the object is held until its finalizers are removed
	s.noError(cms.Delete(ctx, s.key("web")))
	held, err := cms.Get(ctx, s.key("web"))
	s.noError(err)
	if held.DeletionTimestamp == nil {
		t.Fatal("no deletion timestamp")
	}
	for _, f := range []string{"suite.dies.dev/a", "suite.dies.dev/b"} {
		p, ok := client.RemoveFinalizer(held, f)
		if !ok {
			t.Fatalf("no patch removing %s", f)
		}
		if held, err = cms.Patch(ctx, s.key("web"), p); err != nil && !apierrors.IsNotFound(err) {
			t.Fatal(err)
		}
	}
	s.eventually("the object is gone", func() bool {
		_, err := cms.Get(ctx, s.key("web"))
		return apierrors.IsNotFound(err)
	})
})

var _ = register("OwnerReferences", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	owner, err := client.For[*corev1.ConfigMap](s.Client).Create(ctx, s.configMap("owner", nil, nil))
	s.noError(err)
	secrets := client.For[*diecorev1.SecretDie](s.Client)
	owned, err := diecorev1.SecretBlank.DieStamp(func(m *diecorev1.SecretDieMut) error {
		_ = m.Metadata().Namespace().Set(s.namespace())
		_ = m.Metadata().Name().Set("owned")
		return nil
	})
	dietesting.NoError(t, err)
	ref, err := client.ControllerReferenceOf(s.Client, owner, owned)
	s.noError(err)
	applied, err := secrets.Apply(ctx, client.WithOwnerReference(owned, ref).DieMustReleaseApplyConfiguration(), client.FieldOwner("suite"))
	s.noError(err)
	if !client.IsControlledBy(applied, owner) {
		t.Errorf("owner references %v", applied.GetOwnerReferences())
	}
	keys, err := client.OwnersOf(s.Client, applied, schema.GroupKind{Kind: "ConfigMap"})
	s.noError(err)
	if len(keys) != 1 || keys[0] != s.key("owner") {
		t.Errorf("owners %v", keys)
	}
	if !s.GarbageCollects {
		return
	}
	s.noError(client.For[*corev1.ConfigMap](s.Client).Delete(ctx, s.key("owner")))
	s.eventually("the owned secret is collected", func() bool {
		_, err := secrets.Get(ctx, s.key("owned"))
		return apierrors.IsNotFound(err)
	})
})
