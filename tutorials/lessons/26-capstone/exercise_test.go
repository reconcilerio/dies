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

package capstone_test

import (
	"context"
	"errors"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"

	gizmov2 "reconciler.io/dies/tutorials/course/gizmo/v2"
	"reconciler.io/dies/tutorials/internal/check"
	capstone "reconciler.io/dies/tutorials/lessons/26-capstone"
)

var (
	key     = client.ObjectKey{Namespace: "default", Name: "round"}
	earlier = metav1.Date(2026, time.January, 1, 9, 0, 0, 0, time.UTC)
	later   = metav1.Date(2026, time.January, 2, 9, 0, 0, 0, time.UTC)
)

var configMapKind = diecorev1.SchemeGroupVersion.WithKind("ConfigMap")

func clock(t metav1.Time) func() metav1.Time { return func() metav1.Time { return t } }

func gizmo(t *testing.T, fns ...func(m *gizmov2.GizmoDieMut) error) *gizmov2.GizmoDie {
	stamped, err := gizmov2.GizmoBlank.DieStamp(func(m *gizmov2.GizmoDieMut) error {
		if err := errors.Join(
			m.Metadata().Namespace().Set(key.Namespace),
			m.Metadata().Name().Set(key.Name),
			m.Metadata().UID().Set(types.UID("gizmo-uid")),
			m.Metadata().Generation().Set(3),
			m.Spec().Diameter().Set(12),
			m.Spec().Tags().SetValue("shiny", "round"),
		); err != nil {
			return err
		}
		for _, fn := range fns {
			if err := fn(m); err != nil {
				return err
			}
		}
		return nil
	})
	dietesting.NoError(t, err)
	return stamped

}

func TestCapstone(t *testing.T) {
	ctx := context.Background()
	configMaps := func(c *fake.Client) client.TypedClient[*diecorev1.ConfigMapDie] {
		return client.For[*diecorev1.ConfigMapDie](c)
	}

	t.Run("task 1: the desired ConfigMap", func(t *testing.T) {
		g := gizmo(t)
		c := fake.New(schemes.Default(), fake.WithObjects(g))
		cm, err := check.Call2(t, func() (*diecorev1.ConfigMapDie, error) { return capstone.Desired(c, g) })
		check.Todo(t, 1, cm != nil || err != nil)
		if !check.NoError(t, "Desired should succeed.", err) {
			return
		}
		check.Equal(t, "The ConfigMap should be in the gizmo's namespace.", cm.Metadata().Namespace().Get(), "default")
		check.Equal(t, "The ConfigMap should have the gizmo's name.", cm.Metadata().Name().Get(), "round")
		check.Equal(t, "Its diameter should be the gizmo's.", cm.Data().At("diameter"), "12",
			"strconv.Itoa(int(gizmo.Spec().Diameter().Get())) is the diameter as a string, which is what a ConfigMap's data holds.")
		check.Equal(t, "Its tags should be the gizmo's, comma separated.", cm.Data().At("tags"), "shiny,round",
			"strings.Join(gizmo.Spec().Tags().Get(), \",\")")
		controller := client.ControllerOf(cm)
		if !check.True(t, "The gizmo should be the ConfigMap's controller.", controller != nil,
			"client.ControllerReferenceOf(c, gizmo, cm) is the reference; m.Metadata().OwnerReferences().Set(ref) sets it.") {
			return
		}
		check.Equal(t, "Its controller should be the gizmo, by its uid.", controller.UID, types.UID("gizmo-uid"))
		check.Equal(t, "Its controller should be a Gizmo.", controller.Kind, "Gizmo")
	})

	t.Run("task 2: applying it", func(t *testing.T) {
		g := gizmo(t)
		c := fake.New(schemes.Default(), fake.WithObjects(g))
		// another manager has the diameter already
		other, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
			return errors.Join(
				m.Metadata().Namespace().Set(key.Namespace),
				m.Metadata().Name().Set(key.Name),
				m.Data().Set("diameter", "1"),
			)
		})
		dietesting.NoError(t, err)
		ac, err := die.ReleaseApplyConfiguration(other)
		dietesting.NoError(t, err)
		_, err = configMaps(c).Apply(ctx, ac, client.FieldOwner("someone-else"))
		dietesting.NoError(t, err)

		desired, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
			return errors.Join(
				m.Metadata().Namespace().Set(key.Namespace),
				m.Metadata().Name().Set(key.Name),
				m.Data().Set("diameter", "12"),
			)
		})
		dietesting.NoError(t, err)
		cm, err := check.Call2(t, func() (*diecorev1.ConfigMapDie, error) { return capstone.Apply(ctx, c, desired) })
		check.Todo(t, 2, cm != nil || err != nil)
		if !check.NoError(t, "Apply should succeed, though another manager has the diameter.", err,
			"a controller's apply takes its fields from any other manager: client.ForceOwnership.") {
			return
		}
		stored, err := configMaps(c).Get(ctx, key)
		dietesting.NoError(t, err)
		check.Equal(t, "The server's ConfigMap should have the desired diameter.", stored.Data().At("diameter"), "12")
		var managed bool
		for _, f := range stored.Metadata().ManagedFields().Get() {
			managed = managed || f.Manager == capstone.Manager
		}
		check.True(t, "The ConfigMap's fields should be managed by capstone.Manager.", managed,
			"client.FieldOwner(Manager) names the field manager of an apply.")

		_, err = check.Call2(t, func() (*diecorev1.ConfigMapDie, error) {
			return capstone.Apply(ctx, check.FailingClient(c, check.Verb("apply")), desired)
		})
		check.Propagated(t, "When the client's Apply fails, Apply should return its error.", err,
			"return what the client's Apply returns: the object, or its error.")
	})

	t.Run("task 3: the status", func(t *testing.T) {
		got, err := check.Call2(t, func() (*gizmov2.GizmoDie, error) { return capstone.Status(gizmo(t), nil, clock(earlier)) })
		check.Todo(t, 3, err != nil || got != nil && got.Status().Conditions().Has("Ready"))
		if !check.NoError(t, "Status should succeed.", err) {
			return
		}
		check.Equal(t, "Its observedGeneration should be the gizmo's generation.", got.Status().ObservedGeneration().Get(), int64(3),
			"m.Metadata().Generation().Get() is the generation the status reports.")
		ready := got.Status().Conditions().At("Ready")
		check.Equal(t, "A reconcile without an error should be Ready.", ready.Status().Get(), metav1.ConditionTrue)
		check.Equal(t, "Its reason should be ConfigMapApplied.", ready.Reason().Get(), "ConfigMapApplied")
		check.True(t, "A new condition's lastTransitionTime should be now.", ready.LastTransitionTime().Get().Time.Equal(earlier.Time),
			"observe each condition with m.Status().Conditions().DieObserveEach, before writing them, as in lesson 24.")

		failed, err := check.Call2(t, func() (*gizmov2.GizmoDie, error) {
			return capstone.Status(got, errors.New("the oven is cold"), clock(later))
		})
		if !check.NoError(t, "Status of an error should succeed.", err) {
			return
		}
		ready = failed.Status().Conditions().At("Ready")
		check.Equal(t, "A reconcile that failed shouldn't be Ready.", ready.Status().Get(), metav1.ConditionFalse)
		check.Equal(t, "Its reason should be ReconcileFailed.", ready.Reason().Get(), "ReconcileFailed")
		check.Equal(t, "Its message should be the error's.", ready.Message().Get(), "the oven is cold")
		check.True(t, "A condition whose status changes should have now as its lastTransitionTime.", ready.LastTransitionTime().Get().Time.Equal(later.Time))

		again, err := check.Call2(t, func() (*gizmov2.GizmoDie, error) {
			return capstone.Status(failed, errors.New("the oven is still cold"), clock(metav1.Date(2026, time.January, 3, 9, 0, 0, 0, time.UTC)))
		})
		if !check.NoError(t, "Status should succeed again.", err) {
			return
		}
		ready = again.Status().Conditions().At("Ready")
		check.Equal(t, "Its message should be the new error's.", ready.Message().Get(), "the oven is still cold")
		check.True(t, "A condition whose status doesn't change should keep its lastTransitionTime.", ready.LastTransitionTime().Get().Time.Equal(later.Time),
			"set it only when the condition is added, or its status differs from c.Before's.")

		_, err = check.Call2(t, func() (*gizmov2.GizmoDie, error) {
			return capstone.Status(check.Failing(gizmo(t)), nil, clock(earlier))
		})
		check.Propagated(t, "When its writes fail, Status should return the error.", err,
			"return errors.Join of the status's writes from the function you give DieStamp.")
	})

	t.Run("task 4: reconciling", func(t *testing.T) {
		c := fake.New(schemes.Default(), fake.WithObjects(gizmo(t)))
		err := check.Do(t, func() error { return capstone.Reconcile(ctx, c, key, clock(earlier)) })
		check.Todo(t, 4, err != nil || len(c.ActionsOf(configMapKind, "patch")) > 0)
		if !check.NoError(t, "Reconcile should succeed.", err) {
			return
		}

		cm, err := configMaps(c).Get(ctx, key)
		if !check.NoError(t, "Reconcile should apply the gizmo's ConfigMap.", err, "capstone.Desired, then capstone.Apply.") {
			return
		}
		check.Equal(t, "The ConfigMap should have the gizmo's diameter.", cm.Data().At("diameter"), "12")
		g, err := client.For[*gizmov2.GizmoDie](c).Get(ctx, key)
		dietesting.NoError(t, err)
		check.Equal(t, "The gizmo's status should report its generation.", g.Status().ObservedGeneration().Get(), int64(3),
			"apply the status of capstone.Status's gizmo through SubResource(\"status\"), with the scope die.Subresource(\"status\").")
		check.Equal(t, "The gizmo should be Ready.", g.Status().Conditions().At("Ready").Status().Get(), metav1.ConditionTrue)
		check.Equal(t, "The gizmo's spec should be as it was.", g.Spec().Diameter().Get(), int32(12))

		err = check.Do(t, func() error {
			return capstone.Reconcile(ctx, c, client.ObjectKey{Namespace: "default", Name: "missing"}, clock(earlier))
		})
		check.NoError(t, "Reconcile of a gizmo that doesn't exist should succeed: there's nothing to do.", err,
			"apierrors.IsNotFound(err) is true of the error of a Get of an object that doesn't exist.")

		paused := fake.New(schemes.Default(), fake.WithObjects(gizmo(t, func(m *gizmov2.GizmoDieMut) error {
			return m.Spec().Paused().Set(true)
		})))
		err = check.Do(t, func() error { return capstone.Reconcile(ctx, paused, key, clock(earlier)) })
		check.NoError(t, "Reconcile of a paused gizmo should succeed.", err)
		check.Equal(t, "Reconcile of a paused gizmo should change nothing.", len(paused.ActionsOf(configMapKind, "patch")), 0,
			"return before applying anything when gizmo.Spec().Paused().Get().")

		taken, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
			yes := true
			return errors.Join(
				m.Metadata().Namespace().Set(key.Namespace),
				m.Metadata().Name().Set(key.Name),
				m.Metadata().OwnerReferences().Set(metav1.OwnerReference{APIVersion: "v1", Kind: "Pod", Name: "other", UID: "other-uid", Controller: &yes}),
				m.Data().Set("diameter", "1"),
			)
		})
		dietesting.NoError(t, err)
		conflicted := fake.New(schemes.Default(), fake.WithObjects(gizmo(t), taken))
		err = check.Do(t, func() error { return capstone.Reconcile(ctx, conflicted, key, clock(earlier)) })
		var owned *client.AlreadyOwnedError
		check.True(t, "Reconcile should return an AlreadyOwnedError when the ConfigMap has another controller.", errors.As(err, &owned),
			"Get the existing ConfigMap first: client.ControllerOf(existing) is its controller, and client.IsControlledBy(existing, gizmo) whether it's the gizmo.")
		cm, err = configMaps(conflicted).Get(ctx, key)
		dietesting.NoError(t, err)
		check.Equal(t, "A ConfigMap of another controller should be left as it is.", cm.Data().At("diameter"), "1")
		g, err = client.For[*gizmov2.GizmoDie](conflicted).Get(ctx, key)
		dietesting.NoError(t, err)
		ready := g.Status().Conditions().At("Ready")
		check.Equal(t, "The gizmo shouldn't be Ready when its ConfigMap has another controller.", ready.Status().Get(), metav1.ConditionFalse,
			"report the error in the status, with capstone.Status, and return it too.")

		for _, f := range []struct {
			what string
			fail func(r client.Request) bool
		}{
			{"getting the gizmo", func(r client.Request) bool { return r.Verb == "get" && r.GVK.Kind == "Gizmo" }},
			{"applying the ConfigMap", func(r client.Request) bool { return r.Verb == "apply" && r.Subresource == "" }},
			{"applying the status", func(r client.Request) bool { return r.Verb == "apply" && r.Subresource == "status" }},
		} {
			c := check.FailingClient(fake.New(schemes.Default(), fake.WithObjects(gizmo(t))), f.fail)
			err = check.Do(t, func() error { return capstone.Reconcile(ctx, c, key, clock(earlier)) })
			check.Propagated(t, "When "+f.what+" fails, Reconcile should return the error.", err,
				"only a gizmo that isn't there, apierrors.IsNotFound(err), is nothing to do: return any other error, and the ConfigMap's after reporting it in the status.")
		}
	})
}
