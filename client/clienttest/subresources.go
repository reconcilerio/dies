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
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	dieautoscalingv1 "reconciler.io/dies/apis/v2/autoscaling/v1"
	"reconciler.io/dies/client/v2"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var _ = register("StatusSubresource", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	deployments := client.For[*appsv1.Deployment](s.Client)
	created, err := deployments.Create(ctx, s.deployment("web", 1))
	s.noError(err)
	// the status subresource writes only the status
	withStatus := created.DeepCopy()
	withStatus.Status.ObservedGeneration = 7
	withStatus.Spec.Replicas = new(int32)
	st, err := deployments.SubResource("status").Update(ctx, withStatus)
	s.noError(err)
	if st.Status.ObservedGeneration != 7 || *st.Spec.Replicas != 1 {
		t.Errorf("status update: observed %d, replicas %d", st.Status.ObservedGeneration, *st.Spec.Replicas)
	}
	// the main resource keeps the status
	main := st.DeepCopy()
	main.Status.ObservedGeneration = 1
	*main.Spec.Replicas = 3
	mu, err := deployments.Update(ctx, main)
	s.noError(err)
	if mu.Status.ObservedGeneration != 7 || *mu.Spec.Replicas != 3 || mu.Generation != created.Generation+1 {
		t.Errorf("main update: observed %d, replicas %d, generation %d", mu.Status.ObservedGeneration, *mu.Spec.Replicas, mu.Generation)
	}
	if _, err := deployments.SubResource("status").Get(ctx, s.key("missing")); !apierrors.IsNotFound(err) {
		t.Errorf("the status of a missing deployment: %v", err)
	}
})

var _ = register("ScaleSubresource", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	deployments := client.For[*appsv1.Deployment](s.Client)
	_, err := deployments.Create(ctx, s.deployment("web", 2))
	s.noError(err)
	scale := client.SubResourceFor[*dieautoscalingv1.ScaleDie](deployments.SubResource("scale"))
	sc, err := scale.Get(ctx, s.key("web"))
	s.noError(err)
	if sc.Spec().Replicas().Get() != 2 || sc.Status().Selector().Get() != "app=web" {
		t.Errorf("scale %s", sc.DieRelease())
	}
	stamped, err := sc.DieStamp(func(m *dieautoscalingv1.ScaleDieMut) error { _ = m.Spec().Replicas().Set(5); return nil })
	dietesting.NoError(t, err)
	sc, err = scale.Update(ctx, s.key("web"), stamped)
	s.noError(err)
	got, err := deployments.Get(ctx, s.key("web"))
	s.noError(err)
	if sc.Spec().Replicas().Get() != 5 || *got.Spec.Replicas != 5 {
		t.Errorf("scaled to %d, deployment %d", sc.Spec().Replicas().Get(), *got.Spec.Replicas)
	}
})
