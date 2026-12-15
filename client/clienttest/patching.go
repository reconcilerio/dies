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

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/client/v2"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var _ = register("PatchesOfDifferences", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	read, err := cms.Create(ctx, s.configMap("web", map[string]string{"app": "web"}, map[string]string{"a": "1", "b": "2"}))
	s.noError(err)

	// a merge patch of a Go type, locked to the object as it was read
	changed := read.DeepCopy()
	changed.Data["a"] = "10"
	delete(changed.Data, "b")
	merged, err := cms.Patch(ctx, s.key("web"), client.MergeFrom(read, changed), client.OptimisticLockOf(read))
	s.noError(err)
	if merged.Data["a"] != "10" || len(merged.Data) != 1 {
		t.Errorf("merged %v", merged.Data)
	}
	if _, err := cms.Patch(ctx, s.key("web"), client.MergeFrom(read, changed), client.OptimisticLockOf(read)); !apierrors.IsConflict(err) {
		t.Errorf("a stale merge patch: %v", err)
	}

	// a JSON patch of an unstructured object
	us := client.ForKind[*unstructured.Unstructured](s.Client, corev1.SchemeGroupVersion.WithKind("ConfigMap"))
	u, err := us.Get(ctx, s.key("web"))
	s.noError(err)
	uc := u.DeepCopy()
	uc.SetLabels(map[string]string{"tier": "front"})
	s.noError(unstructured.SetNestedField(uc.Object, "3", "data", "c"))
	patched, err := us.Patch(ctx, s.key("web"), client.JSONPatchFrom(u, uc))
	s.noError(err)
	if l := patched.GetLabels(); len(l) != 1 || l["tier"] != "front" {
		t.Errorf("labels %v", l)
	}
	if c, _, _ := unstructured.NestedString(patched.Object, "data", "c"); c != "3" {
		t.Errorf("data %v", patched.Object["data"])
	}

	// a JSON patch built of operations
	built := client.JSONPatch().
		Test(client.JSONPointer("metadata", "labels", "tier"), "front").
		Add(client.JSONPointer("metadata", "labels", "app.kubernetes.io/name"), "web")
	got, err := cms.Patch(ctx, s.key("web"), built)
	s.noError(err)
	if got.Labels["app.kubernetes.io/name"] != "web" {
		t.Errorf("labels %v", got.Labels)
	}
	if _, err := cms.Patch(ctx, s.key("web"), client.JSONPatch().Test("/metadata/labels/tier", "back").Remove("/data")); err == nil {
		t.Error("a JSON patch whose test fails patched")
	}
})

var _ = register("StrategicMergeFrom", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	d := s.deployment("web", 1)
	d.Spec.Template.Spec.Containers = append(d.Spec.Template.Spec.Containers, corev1.Container{Name: "sidecar", Image: "sidecar:1"})
	_, err := client.For[*appsv1.Deployment](s.Client).Create(ctx, d)
	s.noError(err)
	deployments := client.For[*dieappsv1.DeploymentDie](s.Client)
	read, err := deployments.Get(ctx, s.key("web"))
	s.noError(err)
	changed, err := read.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		_ = m.Spec().Template().Spec().Containers().At("app").Image().Set("app:2")
		return nil
	})
	dietesting.NoError(t, err)
	patched, err := deployments.Patch(ctx, s.key("web"), client.StrategicMergeFrom(read, changed))
	s.noError(err)
	if patched.Spec().Template().Spec().Containers().At("app").Image().Get() != "app:2" || patched.Spec().Template().Spec().Containers().At("sidecar").Image().Get() != "sidecar:1" {
		t.Errorf("containers %v", patched.DieRelease().Spec.Template.Spec.Containers)
	}
})

var _ = register("RequireResourceVersion", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	read, err := cms.Create(ctx, s.configMap("web", nil, map[string]string{"a": "1"}))
	s.noError(err)
	blind := s.configMap("web", nil, map[string]string{"a": "2"})
	if _, err := cms.Update(ctx, blind, client.RequireResourceVersion); err == nil {
		t.Error("updated without a resource version")
	}
	read.Data["a"] = "3"
	if _, err := cms.Update(ctx, read, client.RequireResourceVersion); err != nil {
		t.Errorf("an update of the object read: %v", err)
	}
})

var _ = register("StrategicIntent", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	_, err := client.For[*appsv1.Deployment](s.Client).Create(ctx, s.deployment("web", 1))
	s.noError(err)
	deployments := client.For[*dieappsv1.DeploymentDie](s.Client)
	read, err := deployments.Get(ctx, s.key("web"))
	s.noError(err)
	// another writer adds a container after the read
	other, err := read.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		_ = m.Spec().Template().Spec().Containers().At("sidecar").Image().Set("sidecar:1")
		return nil
	})
	dietesting.NoError(t, err)
	_, err = deployments.Patch(ctx, s.key("web"), client.StrategicIntent(other))
	s.noError(err)
	// the strategic intent of the read sends only the container it wrote,
	// by its name, so the other writer's survives, which a merge patch of
	// the whole list wouldn't keep
	changed, err := read.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		_ = m.Spec().Template().Spec().Containers().At("app").Image().Set("app:2")
		return nil
	})
	dietesting.NoError(t, err)
	patched, err := deployments.Patch(ctx, s.key("web"), client.StrategicIntent(changed))
	s.noError(err)
	cs := patched.Spec().Template().Spec().Containers()
	if cs.At("app").Image().Get() != "app:2" || cs.At("sidecar").Image().Get() != "sidecar:1" {
		t.Errorf("containers %v", patched.DieRelease().Spec.Template.Spec.Containers)
	}
})
