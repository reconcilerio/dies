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
	"errors"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diemetav1 "reconciler.io/dies/apis/v2/meta/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die"

	gizmov2 "reconciler.io/dies/tutorials/course/gizmo/v2"
)

// Manager is the field manager the reconciler applies as.
const Manager = "gizmo-controller"

// Desired returns the ConfigMap a gizmo should have: of its namespace and
// name, with its diameter and its tags, comma separated, as data, and the
// gizmo as its controller.
func Desired(c client.Retypeable, gizmo *gizmov2.GizmoDie) (*diecorev1.ConfigMapDie, error) {
	/*tutor:stub
	// TODO(1): stamp a ConfigMap blank, then set the gizmo as its controller.
	return nil, nil
	*/
	spec := gizmo.Spec()
	cm, err := diecorev1.ConfigMapBlank.DieStampE(func(m *diecorev1.ConfigMapDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set(gizmo.Metadata().Namespace().Get()),
			m.Metadata().Name().Set(gizmo.Metadata().Name().Get()),
			m.Data().Set("diameter", strconv.Itoa(int(spec.Diameter().Get()))),
			m.Data().Set("tags", strings.Join(spec.Tags().Get(), ",")),
		)
	})
	if err != nil {
		return nil, err
	}
	ref, err := client.ControllerReferenceOf(c, gizmo, cm)
	if err != nil {
		return nil, err
	}
	return cm.DieStampE(func(m *diecorev1.ConfigMapDieMut) error {
		return m.Metadata().OwnerReferences().Set(ref)
	})
	/*tutor:end*/
}

// Apply applies a desired ConfigMap, as the reconciler's field manager,
// taking its fields from any other, and returns it as the server has it.
func Apply(ctx context.Context, c client.Retypeable, desired *diecorev1.ConfigMapDie) (*diecorev1.ConfigMapDie, error) {
	/*tutor:stub
	// TODO(2): apply it with a typed client of ConfigMaps.
	return nil, nil
	*/
	ac, err := die.ReleaseApplyConfiguration(desired)
	if err != nil {
		return nil, err
	}
	return client.For[*diecorev1.ConfigMapDie](c).Apply(ctx, ac, client.FieldOwner(Manager), client.ForceOwnership)
	/*tutor:end*/
}

// Status returns a gizmo whose status reports a reconcile: of its
// generation, and Ready, True with the reason ConfigMapApplied, or, for an
// error, False with the reason ReconcileFailed and the error as its
// message. A condition's lastTransitionTime is now when it's added or its
// status changes, and kept otherwise.
func Status(gizmo *gizmov2.GizmoDie, reconcileErr error, now func() metav1.Time) (*gizmov2.GizmoDie, error) {
	/*tutor:stub
	// TODO(3): stamp the gizmo, observing its conditions before writing them.
	return gizmo, nil
	*/
	return gizmo.DieStampE(func(m *gizmov2.GizmoDieMut) error {
		conditions := m.Status().Conditions()
		if err := conditions.DieObserveEach(func(condition *diemetav1.ConditionDieMut, c die.Change[*diemetav1.ConditionDie]) error {
			if !die.Has(c.After) || die.Has(c.Before) && c.Before.Status().Get() == c.After.Status().Get() {
				return nil
			}
			return condition.LastTransitionTime().Set(now())
		}); err != nil {
			return err
		}
		status, reason, message := metav1.ConditionTrue, "ConfigMapApplied", ""
		if reconcileErr != nil {
			status, reason, message = metav1.ConditionFalse, "ReconcileFailed", reconcileErr.Error()
		}
		ready := conditions.At("Ready")
		return errors.Join(
			m.Status().ObservedGeneration().Set(m.Metadata().Generation().Get()),
			ready.Status().Set(status),
			ready.Reason().Set(reason),
			ready.Message().Set(message),
		)
	})
	/*tutor:end*/
}

// Reconcile reconciles the gizmo of a key: it applies the gizmo's desired
// ConfigMap, unless the gizmo is paused, and then its status. A gizmo that
// doesn't exist is reconciled already. A ConfigMap of another controller is
// left as it is, and reported, as is any error applying it.
func Reconcile(ctx context.Context, c client.Retypeable, key client.ObjectKey, now func() metav1.Time) error {
	/*tutor:stub
	// TODO(4): get the gizmo, apply its ConfigMap, then apply its status.
	return nil
	*/
	gizmos := client.For[*gizmov2.GizmoDie](c)
	gizmo, err := gizmos.Get(ctx, key)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if gizmo.Spec().Paused().Get() {
		return nil
	}

	reconcileErr := reconcileConfigMap(ctx, c, gizmo)
	gizmo, err = Status(gizmo, reconcileErr, now)
	if err != nil {
		return err
	}
	ac, err := die.ReleaseApplyConfiguration(gizmo, die.Subresource("status"))
	if err != nil {
		return err
	}
	if _, err := gizmos.SubResource("status").Apply(ctx, ac, client.FieldOwner(Manager), client.ForceOwnership); err != nil {
		return err
	}
	return reconcileErr
	/*tutor:end*/
}

/*tutor:solution*/

func reconcileConfigMap(ctx context.Context, c client.Retypeable, gizmo *gizmov2.GizmoDie) error {
	existing, err := client.For[*diecorev1.ConfigMapDie](c).Get(ctx, client.KeyOf(gizmo))
	switch {
	case apierrors.IsNotFound(err):
	case err != nil:
		return err
	case client.ControllerOf(existing) != nil && !client.IsControlledBy(existing, gizmo):
		return &client.AlreadyOwnedError{Object: client.KeyOf(existing), Owner: *client.ControllerOf(existing)}
	}
	desired, err := Desired(c, gizmo)
	if err != nil {
		return err
	}
	_, err = Apply(ctx, c, desired)
	return err
}

/*tutor:end*/
