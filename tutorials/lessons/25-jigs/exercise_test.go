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

package workloads_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diebatchv1 "reconciler.io/dies/apis/v2/batch/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"

	"reconciler.io/dies/tutorials/course/workload"
	"reconciler.io/dies/tutorials/internal/check"
	workloads "reconciler.io/dies/tutorials/lessons/25-jigs"
)

func TestJigs(t *testing.T) {
	deployment := func(t *testing.T) *dieappsv1.DeploymentDie {
		stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return errors.Join(
				m.Metadata().Name().Set("web"),
				m.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
			)
		})
		dietesting.NoError(t, err)
		return stamped

	}
	cronJob := func(t *testing.T) *diebatchv1.CronJobDie {
		stamped2, err := diebatchv1.CronJobBlank.DieStamp(func(m *diebatchv1.CronJobDieMut) error {
			return errors.Join(
				m.Metadata().Name().Set("nightly"),
				m.Spec().JobTemplate().Spec().Template().Spec().Containers().At("backup").Image().Set("backup:1"),
			)
		})
		dietesting.NoError(t, err)
		return stamped2

	}

	t.Run("task 1: a jig of a Deployment", func(t *testing.T) {
		w, ok := check.Call2(t, func() (*workload.WorkloadDie, bool) { return workloads.Jig.MustHold(deployment(t)) })
		check.True(t, "The jig should hold a Deployment.", ok)
		check.Equal(t, "Held in the jig, the Deployment's name should read web.", w.Metadata().Name().Get(), "web",
			"jigs.Bind(workload.WorkloadBlank.Metadata(), dieappsv1.DeploymentBlank.Metadata()) binds the metadata.")
		check.Equal(t, "Held in the jig, the Deployment's app container should run app:1.",
			w.Template().Spec().Containers().At("app").Image().Get(), "app:1",
			"bind the Workload's template to the Deployment's .spec.template.")
	})

	t.Run("task 2: a jig of a CronJob", func(t *testing.T) {
		w, ok := check.Call2(t, func() (*workload.WorkloadDie, bool) { return workloads.Jig.MustHold(cronJob(t)) })
		check.True(t, "The jig should hold a CronJob.", ok)
		check.Equal(t, "Held in the jig, the CronJob's name should read nightly.", w.Metadata().Name().Get(), "nightly")
		check.Equal(t, "Held in the jig, the CronJob's backup container should run backup:1.",
			w.Template().Spec().Containers().At("backup").Image().Get(), "backup:1",
			"a CronJob's template is deeper: diebatchv1.CronJobBlank.Spec().JobTemplate().Spec().Template().")
	})

	t.Run("task 3: code of the jig's type", func(t *testing.T) {
		m := workload.WorkloadBlank.DieMutable()
		err := check.Do(t, func() error { return workloads.InjectSidecar(m) })
		check.NoError(t, "InjectSidecar should succeed.", err)
		check.Todo(t, 3, m.Template().Spec().Containers().Has("sidecar"))
		check.Equal(t, "The sidecar should run proxy:1.", m.Template().Spec().Containers().At("sidecar").Image().Get(), "proxy:1")
		check.Equal(t, "The pods should be annotated as injected.",
			m.Template().Metadata().Annotations().At("sidecar.example.dev/injected"), "true")

		err = check.Do(t, func() error { return workloads.InjectSidecar(check.FailingMut(t, workload.WorkloadBlank.DieMutable())) })
		check.Propagated(t, "When its writes fail, InjectSidecar should return the error.", err,
			"return errors.Join of both writes' errors.")
	})

	t.Run("task 4: writing through a jig", func(t *testing.T) {
		d := die.Tare(deployment(t)).DieMutable()
		ok, err := check.Call2(t, func() (bool, error) { return workloads.Inject(d) })
		check.NoError(t, "Inject of a Deployment should succeed.", err)
		check.Todo(t, 4, ok)
		check.Equal(t, "The Deployment should have a sidecar.", d.Spec().Template().Spec().Containers().At("sidecar").Image().Get(), "proxy:1",
			"Jig.HoldMut(d) holds a mutable die: its writes go to the Deployment.")
		// the writes are in either order, as InjectSidecar makes them
		intent := strings.Split(die.Intent(d), "\n")
		slices.Sort(intent)
		check.DeepEqual(t, "The Deployment's intent should be the injection, at its own locations.", intent, []string{
			`set .spec.template.metadata.annotations["sidecar.example.dev/injected"] = "true"`,
			`set .spec.template.spec.containers[name=sidecar].image = "proxy:1"`,
		})
		c := die.Tare(cronJob(t)).DieMutable()
		ok, err = check.Call2(t, func() (bool, error) { return workloads.Inject(c) })
		check.NoError(t, "Inject of a CronJob should succeed.", err)
		check.True(t, "Inject should report it injected the CronJob.", ok)
		check.True(t, "The CronJob should have a sidecar.", c.Spec().JobTemplate().Spec().Template().Spec().Containers().Has("sidecar"),
			"one function, InjectSidecar, works for every kind the jig holds.")
		ok, err = check.Call2(t, func() (bool, error) { return workloads.Inject(diecorev1.ConfigMapBlank.DieMutable()) })
		check.NoError(t, "Inject of a ConfigMap should succeed.", err)
		check.Equal(t, "Inject of a ConfigMap, which the jig doesn't hold, should report it didn't inject it.", ok, false,
			"HoldMut's second result reports whether the jig holds the die's kind.")

		_, err = check.Call2(t, func() (bool, error) {
			return workloads.Inject(check.FailingMut(t, die.Tare(deployment(t)).DieMutable()))
		})
		check.Propagated(t, "When injecting fails, Inject should return the error.", err,
			"return the error InjectSidecar returns, of the workload HoldMut holds.")
	})

	t.Run("task 5: kinds the jig doesn't know", func(t *testing.T) {
		m := dieunstructured.BlankFor("example.dev/v1", "Widget").DieMutable()
		dietesting.NoError(t, die.FeedJSON(m, []byte(`{
			"apiVersion": "example.dev/v1", "kind": "Widget", "metadata": {"name": "web"},
			"spec": {"template": {"spec": {"containers": [{"name": "app", "image": "app:1"}]}}}
		}`)))
		ok, err := check.Call2(t, func() (bool, error) { return workloads.Inject(m) })
		check.NoError(t, "Inject of a Widget should succeed.", err)
		check.True(t, "Inject of a Widget should report it injected it.", ok)
		containers := m.Node().Field("spec").Field("template").Field("spec").Field("containers")
		check.Equal(t, "The Widget should have 2 containers.", containers.Len(), 2,
			"jigs.BindPath(workload.WorkloadBlank.Template(), \".spec.template\") binds by path, for an unstructured die of any kind.")
		check.Equal(t, "Its sidecar should run proxy:1.", containers.Item("name", "sidecar").Field("image").Get(), any("proxy:1"))
	})

	t.Run("task 6: injecting a namespace", func(t *testing.T) {
		web := die.Tare(deployment(t)).DieMutable()
		stamped3, err := cronJob(t).DieStamp(func(m *diebatchv1.CronJobDieMut) error {
			return m.Spec().JobTemplate().Spec().Template().Metadata().Annotations().Set("sidecar.example.dev/injected", "true")
		})
		dietesting.NoError(t, err)
		nightly := die.Tare(stamped3).DieMutable()
		widget := dieunstructured.BlankFor("example.dev/v1", "Widget").DieMutable()
		dietesting.NoError(t, die.FeedJSON(widget, []byte(`{
			"apiVersion": "example.dev/v1", "kind": "Widget", "metadata": {"name": "gadget"},
			"spec": {"template": {"spec": {"containers": [{"name": "app", "image": "app:1"}]}}}
		}`)))
		settings := diecorev1.ConfigMapBlank.DieMutable()
		names, err := check.Call2(t, func() ([]string, error) {
			return workloads.InjectAll([]die.MutableDie{web, nightly, settings, widget})
		})
		check.NoError(t, "InjectAll should succeed.", err)
		check.Todo(t, 6, names != nil)
		check.DeepEqual(t, "InjectAll should inject web and gadget.", names, []string{"web", "gadget"},
			"hold each die with Jig.HoldMut: skip those it doesn't hold, such as a ConfigMap, and those whose pods are annotated sidecar.example.dev/injected: \"true\" already.",
			"a Workload's Metadata() is the held object's: its Name() is the name to report.")
		check.True(t, "web should have a sidecar.", web.Spec().Template().Spec().Containers().Has("sidecar"),
			"InjectSidecar, of task 3, injects the workload HoldMut returns, and its writes go to the die it holds.")
		check.Equal(t, "nightly, injected already, should be left as it is.", die.Intent(nightly), "",
			"read the annotation through the workload, w.Template().Metadata().Annotations(), before injecting.")

		failing := check.FailingMut(t, die.Tare(deployment(t)).DieMutable())
		_, err = check.Call2(t, func() ([]string, error) { return workloads.InjectAll([]die.MutableDie{failing}) })
		check.Propagated(t, "When injecting a die fails, InjectAll should return the error.", err,
			"return the error InjectSidecar returns, before going on.")
	})
}
