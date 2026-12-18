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

package capstone

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"

	gizmov2 "reconciler.io/dies/tutorials/course/gizmo/v2"
)

// Manager is the field manager the reconciler applies as.
const Manager = "gizmo-controller"

// Desired returns the ConfigMap a gizmo should have: of its namespace and
// name, with its diameter and its tags, comma separated, as data, and the
// gizmo as its controller.
func Desired(c client.Retypeable, gizmo *gizmov2.GizmoDie) (*diecorev1.ConfigMapDie, error) {
	// TODO(1): stamp a ConfigMap blank, then set the gizmo as its controller.
	return nil, nil
}

// Apply applies a desired ConfigMap, as the reconciler's field manager,
// taking its fields from any other, and returns it as the server has it.
func Apply(ctx context.Context, c client.Retypeable, desired *diecorev1.ConfigMapDie) (*diecorev1.ConfigMapDie, error) {
	// TODO(2): apply it with a typed client of ConfigMaps.
	return nil, nil
}

// Status returns a gizmo whose status reports a reconcile: of its
// generation, and Ready, True with the reason ConfigMapApplied, or, for an
// error, False with the reason ReconcileFailed and the error as its
// message. A condition's lastTransitionTime is now when it's added or its
// status changes, and kept otherwise.
func Status(gizmo *gizmov2.GizmoDie, reconcileErr error, now func() metav1.Time) *gizmov2.GizmoDie {
	// TODO(3): stamp the gizmo, observing its conditions before writing them.
	return gizmo
}

// Reconcile reconciles the gizmo of a key: it applies the gizmo's desired
// ConfigMap, unless the gizmo is paused, and then its status. A gizmo that
// doesn't exist is reconciled already. A ConfigMap of another controller is
// left as it is, and reported, as is any error applying it.
func Reconcile(ctx context.Context, c client.Retypeable, key client.ObjectKey, now func() metav1.Time) error {
	// TODO(4): get the gizmo, apply its ConfigMap, then apply its status.
	return nil
}
