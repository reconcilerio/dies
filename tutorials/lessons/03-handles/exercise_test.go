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

package handles_test

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diefields "reconciler.io/dies/v2/die/fields"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	handles "reconciler.io/dies/tutorials/lessons/03-handles"
)

func deployment(t *testing.T, d appsv1.Deployment) *dieappsv1.DeploymentDie {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return m.DieFeed(&d)
	})
	dietesting.NoError(t, err)
	return stamped

}

func TestHandles(t *testing.T) {
	three := int32(3)
	web := func(t *testing.T) *dieappsv1.DeploymentDie {
		return deployment(t, appsv1.Deployment{Spec: appsv1.DeploymentSpec{Replicas: &three}})
	}

	t.Run("task 1: pausing", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return handles.Paused(web(t)) })
		check.NoError(t, "Paused should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.Equal(t, "The Deployment Paused returns should be paused.", d.Spec().Paused().Get(), true,
			".spec.paused is a bool: its handle's Set(true) sets it.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return handles.Paused(check.Failing(web(t))) })
		check.Propagated(t, "When its write fails, Paused should return the error.", err,
			"return what DieStamp returns: the stamped die, or the error your function returned.")
	})

	t.Run("task 2: scaling to zero", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return handles.ScaledToZero(web(t)) })
		check.NoError(t, "ScaledToZero should succeed.", err)
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The Deployment ScaledToZero returns should have its replicas set.", d.Spec().Replicas().Has(), true,
			"Set(0) sets the replicas to 0, which is present: it isn't the same as removing them.")
		check.Equal(t, "The Deployment ScaledToZero returns should have 0 replicas.", d.Spec().Replicas().Get(), int32(0))

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return handles.ScaledToZero(check.Failing(web(t))) })
		check.Propagated(t, "When its write fails, ScaledToZero should return the error.", err,
			"return the error Set returns, from the function you give DieStamp.")
	})

	t.Run("task 3: removing the replicas", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return handles.DefaultReplicas(web(t)) })
		check.NoError(t, "DefaultReplicas should succeed.", err)
		check.Todo(t, 3, d != nil)
		check.Equal(t, "The Deployment DefaultReplicas returns should have no replicas.", d.Spec().Replicas().Has(), false,
			"setting a field to 0 leaves it present: a handle's Clear() removes it.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return handles.DefaultReplicas(check.Failing(web(t))) })
		check.Propagated(t, "When its write fails, DefaultReplicas should return the error.", err,
			"Clear() is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 4: replicas, or a default", func(t *testing.T) {
		got := check.Call(t, func() int32 { return handles.ReplicasOr(web(t), 1) })
		check.Equal(t, "ReplicasOr of a Deployment with 3 replicas should return 3.", got, int32(3),
			"when the replicas are present, return what Get() reads.")
		zero := int32(0)
		got = check.Call(t, func() int32 {
			return handles.ReplicasOr(deployment(t, appsv1.Deployment{Spec: appsv1.DeploymentSpec{Replicas: &zero}}), 1)
		})
		check.Equal(t, "ReplicasOr of a Deployment with replicas: 0 should return 0, not the default.", got, int32(0),
			"0 is present: check Has(), not whether Get() is 0.")
		got = check.Call(t, func() int32 { return handles.ReplicasOr(dieappsv1.DeploymentBlank, 1) })
		check.Equal(t, "ReplicasOr of a Deployment without replicas should return the default.", got, int32(1),
			"Has() reports whether the replicas are there at all.")
	})

	t.Run("task 5: whether a struct is present", func(t *testing.T) {
		empty := deployment(t, appsv1.Deployment{Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			SecurityContext: &corev1.PodSecurityContext{},
		}}}})
		got := check.Call(t, func() bool { return handles.HasPodSecurityContext(empty) })
		check.Equal(t, "HasPodSecurityContext of pods with an empty security context should report true.", got, true,
			"a die is present or not, as a field is: the function die.Has(…) of a die reports whether it is.",
			"an empty security context is present, though every field within it is unset.")
		got = check.Call(t, func() bool { return handles.HasPodSecurityContext(web(t)) })
		check.Equal(t, "HasPodSecurityContext of pods without a security context should report false.", got, false)
	})

	t.Run("task 6: suspending a Deployment", func(t *testing.T) {
		d := web(t)
		var ran int32
		suspended, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			s, r, err := handles.Suspend(d)
			ran = r
			return s, err
		})
		check.NoError(t, "Suspend should succeed.", err)
		check.Todo(t, 6, suspended != nil)
		check.Equal(t, "The Deployment Suspend returns should be paused.", suspended.Spec().Paused().Get(), true,
			"Paused, of task 1, pauses a copy: suspend what it returns.")
		check.Equal(t, "The Deployment Suspend returns should have its replicas set.", suspended.Spec().Replicas().Has(), true,
			"ScaledToZero, of task 2, sets the replicas to 0, which is present: removing them would run the default, 1.")
		check.Equal(t, "The Deployment Suspend returns should have 0 replicas.", suspended.Spec().Replicas().Get(), int32(0))
		check.Equal(t, "Suspend of a Deployment with 3 replicas should report it ran 3.", ran, int32(3),
			"read the replicas before you change anything, with ReplicasOr, of task 4.")
		check.Equal(t, "The Deployment given to Suspend should still have 3 replicas.", d.Spec().Replicas().Get(), int32(3),
			"each stamp returns a copy: the Deployment Suspend is given stays as it was.")
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			s, r, err := handles.Suspend(dieappsv1.DeploymentBlank)
			ran = r
			return s, err
		})
		check.NoError(t, "Suspend of a Deployment without replicas should succeed.", err)
		check.Equal(t, "Suspend of a Deployment without replicas should report it ran the default, 1.", ran, int32(1),
			"ReplicasOr(d, 1) reads the default when the replicas aren't there.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			s, _, err := handles.Suspend(check.Failing(web(t)))
			return s, err
		})
		check.Propagated(t, "When pausing fails, Suspend should return the error.", err,
			"return the error Paused returns, before going on.")
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			s, _, err := handles.Suspend(check.FailingAt(t, web(t), func(m *dieappsv1.DeploymentDieMut) diefields.OptionalMut[int32] { return m.Spec().Replicas() }))
			return s, err
		})
		check.Propagated(t, "When scaling to zero fails, Suspend should return the error.", err,
			"return the error ScaledToZero returns.")
	})
}
