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

package observers_test

import (
	"errors"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diefields "reconciler.io/dies/v2/die/fields"
	dietesting "reconciler.io/dies/v2/die/testing"

	gizmov2 "reconciler.io/dies/tutorials/course/gizmo/v2"
	"reconciler.io/dies/tutorials/internal/check"
	observers "reconciler.io/dies/tutorials/lessons/24-observers"
)

func TestObservers(t *testing.T) {
	mark := func(t *testing.T, m *gizmov2.GizmoDieMut, condition string, status metav1.ConditionStatus) {
		t.Helper()
		dietesting.NoError(t, m.Status().Conditions().At(condition).Status().Set(status))
	}
	status := func(m *gizmov2.GizmoDieMut, condition string) metav1.ConditionStatus {
		return m.Status().Conditions().At(condition).Status().Get()
	}

	t.Run("task 1: observing a die", func(t *testing.T) {
		m := dieappsv1.DeploymentBlank.DieMutable()
		err := check.Do(t, func() error { return observers.PauseAtZero(m) })
		check.NoError(t, "PauseAtZero should succeed.", err)
		dietesting.NoError(t, m.Spec().Replicas().Set(0))
		check.Todo(t, 1, m.Spec().Paused().Get())
		check.Equal(t, "Scaled to 0, the Deployment should be paused.", m.Spec().Paused().Get(), true)
		dietesting.NoError(t, m.Spec().Replicas().Set(2))
		check.Equal(t, "Scaled to 2, the Deployment should be unpaused.", m.Spec().Paused().Get(), false,
			"set paused on every change, from c.After.Replicas(): Has() and Get() == 0.")

		m = check.FailingAtMut(t, dieappsv1.DeploymentBlank.DieMutable(), func(m *dieappsv1.DeploymentDieMut) diefields.ValueMut[bool] {
			return m.Spec().Paused()
		})
		dietesting.NoError(t, observers.PauseAtZero(m))
		err = m.Spec().Replicas().Set(0)
		check.Propagated(t, "When pausing fails, PauseAtZero's observer should return the error, failing the write that called it.", err,
			"return the error of the paused write from your observer.")
	})

	t.Run("task 2: observing a location", func(t *testing.T) {
		m := gizmov2.GizmoBlank.DieMutable()
		err := check.Do(t, func() error { return observers.ReadyWhen(m) })
		check.NoError(t, "ReadyWhen should succeed.", err)
		mark(t, m, "Configured", metav1.ConditionTrue)
		check.Todo(t, 2, m.Status().Conditions().Has("Ready"))
		check.Equal(t, "Configured, but not yet Deployed, the gizmo's Ready should be Unknown.", status(m, "Ready"), metav1.ConditionUnknown,
			"a dependent that isn't there yet is Unknown.")
		mark(t, m, "Deployed", metav1.ConditionTrue)
		check.Equal(t, "Configured and Deployed, the gizmo should be Ready.", status(m, "Ready"), metav1.ConditionTrue)
		mark(t, m, "Deployed", metav1.ConditionFalse)
		check.Equal(t, "No longer Deployed, the gizmo's Ready should be False.", status(m, "Ready"), metav1.ConditionFalse,
			"the observer is called on every change to the conditions: compute Ready from both, each time.")

		m = check.FailingAtMut(t, gizmov2.GizmoBlank.DieMutable(), func(m *gizmov2.GizmoDieMut) diefields.ValueMut[metav1.ConditionStatus] {
			return m.Status().Conditions().At("Ready").Status()
		})
		dietesting.NoError(t, observers.ReadyWhen(m))
		err = m.Status().Conditions().At("Configured").Status().Set(metav1.ConditionTrue)
		check.Propagated(t, "When writing Ready fails, ReadyWhen's observer should return the error, failing the write that called it.", err,
			"return the error of Ready's write from your observer.")
	})

	at := metav1.Unix(1000, 0)
	now := func() metav1.Time { return at }

	t.Run("task 3: observing each element", func(t *testing.T) {
		m := gizmov2.GizmoBlank.DieMutable()
		err := check.Do(t, func() error { return observers.TrackTransitions(m, now) })
		check.NoError(t, "TrackTransitions should succeed.", err)
		mark(t, m, "Configured", metav1.ConditionTrue)
		configured := m.Status().Conditions().At("Configured")
		check.Todo(t, 3, configured.LastTransitionTime().Has())
		check.Equal(t, "An added condition's lastTransitionTime should be now.", configured.LastTransitionTime().Get().Time, at.Time)
		at = metav1.Unix(2000, 0)
		dietesting.NoError(t, configured.Reason().Set("Applied"))
		check.Equal(t, "A condition whose reason changed, not its status, should keep its lastTransitionTime.",
			configured.LastTransitionTime().Get().Time, metav1.Unix(1000, 0).Time,
			"compare the status before and after: die.Has(c.Before) is false for an added condition.")
		dietesting.NoError(t, configured.Status().Set(metav1.ConditionFalse))
		check.Equal(t, "A condition whose status changed should transition now.", configured.LastTransitionTime().Get().Time, at.Time)

		m = check.FailingAtMut(t, gizmov2.GizmoBlank.DieMutable(), func(m *gizmov2.GizmoDieMut) diefields.ValueMut[metav1.Time] {
			return m.Status().Conditions().At("Configured").LastTransitionTime()
		})
		dietesting.NoError(t, observers.TrackTransitions(m, now))
		err = m.Status().Conditions().At("Configured").Status().Set(metav1.ConditionTrue)
		check.Propagated(t, "When writing the lastTransitionTime fails, TrackTransitions's observer should return the error, failing the write that called it.", err,
			"return the error of the lastTransitionTime's write from your observer.")
	})

	t.Run("task 4: an atomic stamp", func(t *testing.T) {
		m := gizmov2.GizmoBlank.DieMutable()
		dietesting.NoError(t, observers.ReadyWhen(m))
		mark(t, m, "Configured", metav1.ConditionTrue)
		failed := errors.New("the deploy failed")
		err := check.Do(t, func() error {
			return observers.Try(m, func(m *gizmov2.GizmoDieMut) error {
				mark(t, m, "Deployed", metav1.ConditionTrue)
				return failed
			})
		})
		check.Todo(t, 4, err != nil)
		check.True(t, "Try should return the function's error.", errors.Is(err, failed))
		check.Equal(t, "After a failed Try, the gizmo should have no Deployed condition.", m.Status().Conditions().Has("Deployed"), false,
			"m.DieStampAtomic(fn) rolls back every write of a function that fails.")
		check.Equal(t, "After a failed Try, the gizmo's Ready should be Unknown, as it was.", status(m, "Ready"), metav1.ConditionUnknown,
			"an atomic stamp rolls back what the observers wrote, too.")
		err = observers.Try(m, func(m *gizmov2.GizmoDieMut) error {
			mark(t, m, "Deployed", metav1.ConditionTrue)
			return nil
		})
		check.NoError(t, "A Try that succeeds should succeed.", err)
		check.Equal(t, "After a successful Try, the gizmo should be Ready.", status(m, "Ready"), metav1.ConditionTrue)
	})

	t.Run("task 5: a reconcile's step", func(t *testing.T) {
		at := metav1.Unix(1000, 0)
		now := func() metav1.Time { return at }
		g, err := gizmov2.GizmoBlank.DieStamp(func(m *gizmov2.GizmoDieMut) error {
			return m.Status().Conditions().At("Configured").Status().Set(metav1.ConditionTrue)
		})
		dietesting.NoError(t, err)
		d, err := check.Call2(t, func() (*gizmov2.GizmoDie, error) {
			return observers.Reconcile(g, now, func(m *gizmov2.GizmoDieMut) error {
				mark(t, m, "Deployed", metav1.ConditionTrue)
				return nil
			})
		})
		check.NoError(t, "A reconcile whose step succeeds should succeed.", err)
		check.Todo(t, 5, d != nil)
		conditions := d.Status().Conditions()
		check.Equal(t, "After deploying, the gizmo should be Ready.", conditions.At("Ready").Status().Get(), metav1.ConditionTrue,
			"register ReadyWhen, of task 2, on a mutable copy of the gizmo, g.DieMutable(), before the step writes.")
		check.Equal(t, "Deployed's lastTransitionTime should be now.", conditions.At("Deployed").LastTransitionTime().Get().Time, at.Time,
			"register TrackTransitions, of task 3, too.")
		check.Equal(t, "Ready's lastTransitionTime should be now, as ReadyWhen's write cascades.", conditions.At("Ready").LastTransitionTime().Get().Time, at.Time)
		check.Equal(t, "The gizmo given to Reconcile should have no Ready condition.", g.Status().Conditions().Has("Ready"), false,
			"observe a mutable copy of the gizmo, and return an immutable copy of it.")

		failed := errors.New("the deploy failed")
		d, err = check.Call2(t, func() (*gizmov2.GizmoDie, error) {
			return observers.Reconcile(g, now, func(m *gizmov2.GizmoDieMut) error {
				mark(t, m, "Deployed", metav1.ConditionTrue)
				return failed
			})
		})
		check.True(t, "A reconcile whose step fails should return its error.", errors.Is(err, failed),
			"run the step with Try, of task 4, and return its error.")
		check.True(t, "A reconcile whose step fails should return no gizmo.", d == nil)
	})
}
