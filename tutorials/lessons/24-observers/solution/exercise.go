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

package observers

import (
	"errors"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diemetav1 "reconciler.io/dies/apis/v2/meta/v1"
	"reconciler.io/dies/v2/die"

	gizmov2 "reconciler.io/dies/tutorials/course/gizmo/v2"
)

// PauseAtZero keeps a Deployment paused while its replicas are present and
// 0, and unpaused otherwise.
func PauseAtZero(m *dieappsv1.DeploymentDieMut) error {
	/*tutor:stub
	// TODO(1): observe the spec, setting paused from its replicas.
	return nil
	*/
	return m.Spec().DieObserve(func(spec *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie]) error {
		replicas := c.After.Replicas()
		return spec.Paused().Set(replicas.Has() && replicas.Get() == 0)
	})
	/*tutor:end*/
}

// ReadyWhen keeps a gizmo's Ready condition the aggregate of its Configured
// and Deployed conditions: True when both are True, False when either is
// False, and Unknown otherwise, as a missing one is.
func ReadyWhen(m *gizmov2.GizmoDieMut) error {
	/*tutor:stub
	// TODO(2): observe the conditions, with die.ObserveAt.
	return nil
	*/
	return die.ObserveAt(m, func(m *gizmov2.GizmoDieMut) *diemetav1.ConditionListMapMut {
		return m.Status().Conditions()
	}, func(conditions *diemetav1.ConditionListMapMut, c die.Change[*diemetav1.ConditionListMap]) error {
		status := metav1.ConditionTrue
		for _, t := range []string{"Configured", "Deployed"} {
			switch {
			case conditions.Has(t) && conditions.At(t).Status().Get() == metav1.ConditionFalse:
				status = metav1.ConditionFalse
			case !conditions.Has(t) || conditions.At(t).Status().Get() != metav1.ConditionTrue:
				if status == metav1.ConditionTrue {
					status = metav1.ConditionUnknown
				}
			}
		}
		if conditions.Has("Ready") && conditions.At("Ready").Status().Get() == status {
			return nil
		}
		return conditions.At("Ready").Status().Set(status)
	})
	/*tutor:end*/
}

// TrackTransitions sets each of a gizmo's conditions' lastTransitionTime to
// now when it's added, or its status changes.
func TrackTransitions(m *gizmov2.GizmoDieMut, now func() metav1.Time) error {
	/*tutor:stub
	// TODO(3): observe each condition, with DieObserveEach.
	return nil
	*/
	return m.Status().Conditions().DieObserveEach(func(condition *diemetav1.ConditionDieMut, c die.Change[*diemetav1.ConditionDie]) error {
		if !die.Has(c.After) {
			// removed
			return nil
		}
		if die.Has(c.Before) && c.Before.Status().Get() == c.After.Status().Get() {
			return nil
		}
		return condition.LastTransitionTime().Set(now())
	})
	/*tutor:end*/
}

// Try runs a function's writes to a gizmo, and its observers' writes, as one
// change: if the function fails, none of them are kept.
func Try(m *gizmov2.GizmoDieMut, fn func(m *gizmov2.GizmoDieMut) error) error {
	/*tutor:stub
	// TODO(4): stamp atomically.
	return nil
	*/
	_, err := m.DieStampAtomic(fn)
	return err
	/*tutor:end*/
}

// Reconcile returns a copy of a gizmo after a step, its Ready condition and
// its conditions' lastTransitionTimes kept as the step writes, or the
// step's error when it fails.
func Reconcile(g *gizmov2.GizmoDie, now func() metav1.Time, step func(m *gizmov2.GizmoDieMut) error) (*gizmov2.GizmoDie, error) {
	/*tutor:stub
	// TODO(5): register your observers on a mutable copy of the gizmo, and
	// run the step, all or nothing, with your functions above.
	return nil, nil
	*/
	m := g.DieMutable()
	if err := errors.Join(ReadyWhen(m), TrackTransitions(m, now)); err != nil {
		return nil, err
	}
	if err := Try(m, step); err != nil {
		return nil, err
	}
	return m.DieImmutable(), nil
	/*tutor:end*/
}
