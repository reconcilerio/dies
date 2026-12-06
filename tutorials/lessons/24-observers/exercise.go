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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"

	gizmov2 "reconciler.io/dies/tutorials/course/gizmo/v2"
)

// PauseAtZero keeps a Deployment paused while its replicas are present and
// 0, and unpaused otherwise.
func PauseAtZero(m *dieappsv1.DeploymentDieMut) error {
	// TODO(1): observe the spec, setting paused from its replicas.
	return nil
}

// ReadyWhen keeps a gizmo's Ready condition the aggregate of its Configured
// and Deployed conditions: True when both are True, False when either is
// False, and Unknown otherwise, as a missing one is.
func ReadyWhen(m *gizmov2.GizmoDieMut) error {
	// TODO(2): observe the conditions, with die.ObserveAt.
	return nil
}

// TrackTransitions sets each of a gizmo's conditions' lastTransitionTime to
// now when it's added, or its status changes.
func TrackTransitions(m *gizmov2.GizmoDieMut, now func() metav1.Time) error {
	// TODO(3): observe each condition, with DieObserveEach.
	return nil
}

// Try runs a function's writes to a gizmo, and its observers' writes, as one
// change: if the function fails, none of them are kept.
func Try(m *gizmov2.GizmoDieMut, fn func(m *gizmov2.GizmoDieMut) error) error {
	// TODO(4): stamp atomically.
	return nil
}

// Reconcile returns a copy of a gizmo after a step, its Ready condition and
// its conditions' lastTransitionTimes kept as the step writes, or the
// step's error when it fails.
func Reconcile(g *gizmov2.GizmoDie, now func() metav1.Time, step func(m *gizmov2.GizmoDieMut) error) (*gizmov2.GizmoDie, error) {
	// TODO(5): register your observers on a mutable copy of the gizmo, and
	// run the step, all or nothing, with your functions above.
	return nil, nil
}
