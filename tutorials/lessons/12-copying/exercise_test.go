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

package copying_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	diefields "reconciler.io/dies/v2/die/fields"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	copying "reconciler.io/dies/tutorials/lessons/12-copying"
)

func TestCopying(t *testing.T) {
	// current is as the server has it, and desired as a controller would have
	// it: built from a blank
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			m.Metadata().Name().Set("web"),
			m.Metadata().ResourceVersion().Set("10"),
			m.Metadata().Labels().Set("app", "web"),
			m.Metadata().Labels().Set("tier", "frontend"),
			m.Spec().Replicas().Set(1),
			m.Spec().MinReadySeconds().Set(5),
		)
	})
	dietesting.NoError(t, err)
	current := die.Tare(stamped)
	desired, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			m.Metadata().Name().Set("web"),
			m.Metadata().Labels().Set("app", "web"),
			m.Metadata().Labels().Set("env", "prod"),
			m.Spec().Replicas().Set(3),
		)
	})
	dietesting.NoError(t, err)

	t.Run("task 1: replacing a map", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return copying.SyncLabels(current, desired) })
		check.NoError(t, "SyncLabels should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.DeepEqual(t, "The Deployment SyncLabels returns should have the desired labels.", d.Metadata().Labels().Get(),
			map[string]string{"app": "web", "env": "prod"},
			"a mutable handle's Replace(src) copies src's value: m.Metadata().Labels().Replace(desired.Metadata().Labels()).")
		check.Equal(t, "Its intent should be only the labels that differ.", die.Intent(d),
			"set .metadata.labels[\"env\"] = \"prod\"\nclear .metadata.labels[\"tier\"]",
			"Replace records the difference, entry by entry, as if you'd made each change by hand: stamp the current Deployment.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return copying.SyncLabels(check.Failing(current), desired) })
		check.Propagated(t, "When its write fails, SyncLabels should return the error.", err,
			"Replace is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 2: replacing a die", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return copying.SyncSpec(current, desired) })
		check.NoError(t, "SyncSpec should succeed.", err)
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The Deployment SyncSpec returns should have 3 replicas.", d.Spec().Replicas().Get(), int32(3),
			"die.Replace(m.Spec(), desired.Spec()) copies the desired spec into the current one.")
		check.Equal(t, "It should have minReadySeconds 0, as the desired spec has none.", d.Spec().MinReadySeconds().Get(), int32(0),
			"Replace clears the fields the source doesn't have, or, for a field Go holds by value, such as minReadySeconds, sets its zero value.")
		check.Equal(t, "It should keep the current resource version.", d.Metadata().ResourceVersion().Get(), "10",
			"replace only the spec: the rest stays as the current Deployment has it.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return copying.SyncSpec(check.Failing(current), desired) })
		check.Propagated(t, "When its write fails, SyncSpec should return the error.", err,
			"die.Replace is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 3: a patch of the difference", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return copying.Reconcile(current, desired) })
		check.NoError(t, "Reconcile should succeed.", err)
		check.Todo(t, 3, b != nil)
		var got, want any
		check.NoError(t, "Reconcile should return JSON.", json.Unmarshal(b, &got))
		_ = json.Unmarshal([]byte(`{"metadata":{"labels":{"env":"prod","tier":null}},"spec":{"minReadySeconds":0,"replicas":3}}`), &want)
		check.DeepEqual(t, "The patch should send only what differs.", got, want,
			"replace the labels and the spec in one stamp of the current Deployment, then release a merge patch of it, as in lesson 11.")

		_, err = check.Call2(t, func() ([]byte, error) { return copying.Reconcile(check.Failing(current), desired) })
		check.Propagated(t, "When its writes fail, Reconcile should return the error.", err,
			"return the stamp's error, rather than releasing a patch.")
		replacing := check.FailingAt(t, current, func(m *dieappsv1.DeploymentDieMut) *dieappsv1.DeploymentSpecDieMut { return m.Spec() })
		_, err = check.Call2(t, func() ([]byte, error) { return copying.Reconcile(replacing, desired) })
		check.Propagated(t, "When replacing the spec fails, Reconcile should return the error.", err,
			"return the errors of both writes from your stamp's function: errors.Join(…) of them.")
	})

	t.Run("task 4: Go code over a die", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return copying.WithFinalizer(current, "example.com/cleanup") })
		check.NoError(t, "WithFinalizer should succeed.", err)
		check.Todo(t, 4, d != nil)
		check.DeepEqual(t, "The Deployment WithFinalizer returns should have the finalizer.", d.Metadata().Finalizers().Get(),
			[]string{"example.com/cleanup"},
			"die.StampValue(m, func(d *appsv1.Deployment) error { … }) passes a copy of the die's value to Go code: call AddFinalizer there.")
		check.Equal(t, "Its intent should be only the finalizers.", die.Intent(d), `set .metadata.finalizers = ["example.com/cleanup"]`,
			"StampValue records what the function changed as intent, so stamp the current Deployment, not a blank.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return copying.WithFinalizer(check.Failing(current), "example.com/cleanup")
		})
		check.Propagated(t, "When its write fails, WithFinalizer should return the error.", err,
			"die.StampValue is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 5: a controller's update", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return copying.Update(current, desired, "example.com/cleanup") })
		check.NoError(t, "Update should succeed.", err)
		check.Todo(t, 5, b != nil)
		var got, want any
		check.NoError(t, "Update should return JSON.", json.Unmarshal(b, &got))
		_ = json.Unmarshal([]byte(`{"metadata":{"finalizers":["example.com/cleanup"],"labels":{"env":"prod","tier":null}},"spec":{"minReadySeconds":0,"replicas":3}}`), &want)
		check.DeepEqual(t, "The patch should send what differs, and the finalizer.", got, want,
			"SyncLabels, of task 1, then SyncSpec, of task 2, of what it returns, then WithFinalizer, of task 4: each carries on from the one before.")

		stamped2, err := desired.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return m.Metadata().Finalizers().SetValue("example.com/cleanup")
		})
		dietesting.NoError(t, err)
		settled := die.Tare(stamped2)
		b, err = check.Call2(t, func() ([]byte, error) { return copying.Update(settled, desired, "example.com/cleanup") })
		check.NoError(t, "Update of a Deployment as it should be should succeed.", err)
		check.True(t, "Update of a Deployment as it should be should return nil.", b == nil,
			fmt.Sprintf("its merge patch is {}: return nil instead. It returned %s.", b))

		_, err = check.Call2(t, func() ([]byte, error) { return copying.Update(check.Failing(current), desired, "example.com/cleanup") })
		check.Propagated(t, "When syncing the labels fails, Update should return the error.", err,
			"return the error SyncLabels returns, before going on.")
		syncing := check.FailingAt(t, current, func(m *dieappsv1.DeploymentDieMut) *dieappsv1.DeploymentSpecDieMut { return m.Spec() })
		_, err = check.Call2(t, func() ([]byte, error) { return copying.Update(syncing, desired, "example.com/cleanup") })
		check.Propagated(t, "When syncing the spec fails, Update should return the error.", err,
			"return the error SyncSpec returns, before going on.")
		finalizing := check.FailingAt(t, current, func(m *dieappsv1.DeploymentDieMut) *diefields.ListMut[string, diefields.Value[string], diefields.ValueMut[string]] {
			return m.Metadata().Finalizers()
		})
		_, err = check.Call2(t, func() ([]byte, error) { return copying.Update(finalizing, desired, "example.com/cleanup") })
		check.Propagated(t, "When adding the finalizer fails, Update should return the error.", err,
			"return the error WithFinalizer returns, before releasing a patch.")
	})
}
