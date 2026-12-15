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
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var _ = register("ServerSideApply", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*diecorev1.ConfigMapDie](s.Client)
	cm := func(fn func(*diecorev1.ConfigMapDieMut)) *diecorev1.ConfigMapDie {
		stamped, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
			_ = m.Metadata().Namespace().Set(s.namespace())
			_ = m.Metadata().Name().Set("web")
			fn(m)
			return nil
		})
		dietesting.NoError(t, err)
		return stamped

	}
	a, err := cms.Apply(ctx, cm(func(m *diecorev1.ConfigMapDieMut) { _ = m.Data().Set("a", "1") }).DieMustReleaseApplyConfiguration(), client.FieldOwner("a"))
	s.noError(err)
	if a.Data().At("a") != "1" {
		t.Errorf("applied %v", a.DieRelease().Data)
	}
	b, err := cms.Apply(ctx, cm(func(m *diecorev1.ConfigMapDieMut) { _ = m.Data().Set("b", "1") }).DieMustReleaseApplyConfiguration(), client.FieldOwner("b"))
	s.noError(err)
	if b.Data().At("a") != "1" || b.Data().At("b") != "1" {
		t.Errorf("both applied %v", b.DieRelease().Data)
	}
	takeOver := cm(func(m *diecorev1.ConfigMapDieMut) { _ = m.Data().Set("a", "2") }).DieMustReleaseApplyConfiguration()
	if _, err := cms.Apply(ctx, takeOver, client.FieldOwner("b")); !apierrors.IsConflict(err) {
		t.Errorf("b setting a's field: %v", err)
	}
	forced, err := cms.Apply(ctx, takeOver, client.FieldOwner("b"), client.ForceOwnership)
	s.noError(err)
	// b's apply is all of b's intent: its field b is no longer applied
	if forced.Data().At("a") != "2" || forced.Data().Has("b") {
		t.Errorf("forced %v", forced.DieRelease().Data)
	}
	if _, err := cms.Apply(ctx, cm(func(*diecorev1.ConfigMapDieMut) {}).DieMustReleaseApplyConfiguration()); err == nil {
		t.Error("applied without a field owner")
	}
})

var _ = register("ListMapOrderAndOwnership", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	deployments := client.For[*dieappsv1.DeploymentDie](s.Client)
	stamped2, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		_ = m.Metadata().Namespace().Set(s.namespace())
		_ = m.Metadata().Name().Set("web")
		_ = m.Spec().Selector().MatchLabels().Set("app", "web")
		_ = m.Spec().Template().Metadata().Labels().Set("app", "web")
		_ = m.Spec().Template().Spec().Containers().At("app").Image().Set("app:1")
		_ = m.Spec().Template().Spec().Containers().At("sidecar").Image().Set("sidecar:1")
		return nil
	})
	dietesting.NoError(t, err)
	applied, err := deployments.Apply(ctx, stamped2.DieMustReleaseApplyConfiguration(), client.FieldOwner("a"))
	s.noError(err)
	// another manager reorders the containers, changing nothing else
	reordered := applied.DieRelease()
	cs := reordered.Spec.Template.Spec.Containers
	cs[0], cs[1] = cs[1], cs[0]
	updated, err := client.For[*appsv1.Deployment](s.Client).Update(ctx, reordered, client.FieldOwner("b"))
	s.noError(err)
	if got := updated.Spec.Template.Spec.Containers; got[0].Name != "sidecar" || got[1].Name != "app" {
		t.Errorf("containers %v, %v", got[0].Name, got[1].Name)
	}
	// ownership is by key, not position: a still owns both, and b neither
	owned := func(manager string) string {
		for _, f := range updated.ManagedFields {
			if f.Manager == manager && f.FieldsV1 != nil {
				return f.FieldsV1.GetRawString()
			}
		}
		return ""
	}
	for _, key := range []string{`k:{\"name\":\"app\"}`, `k:{\"name\":\"sidecar\"}`} {
		if !strings.Contains(owned("a"), key) {
			t.Errorf("a doesn't own %s: %s", key, owned("a"))
		}
		if strings.Contains(owned("b"), key) {
			t.Errorf("b owns %s: %s", key, owned("b"))
		}
	}
})
