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

package maps_test

import (
	"errors"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diefields "reconciler.io/dies/v2/die/fields"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	maps "reconciler.io/dies/tutorials/lessons/08-maps"
)

func TestMaps(t *testing.T) {
	web, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		labels := m.Metadata().Labels()
		return errors.Join(
			labels.Set("app", "web"),
			labels.Set("tier", "frontend"),
			m.Metadata().Annotations().Set("owner", "team-a"),
			m.Spec().Template().Metadata().Labels().Set("app", "web"),
		)
	})
	dietesting.NoError(t, err)

	t.Run("task 1: setting an entry", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Labeled(web, "env", "prod") })
		check.NoError(t, "Labeled should succeed.", err)
		check.Todo(t, 1, d != nil)
		labels := d.Metadata().Labels()
		check.Equal(t, "The Deployment Labeled returns should have env: prod.", labels.At("env"), "prod",
			"a mutable map's Set(key, value) sets one entry.")
		check.Equal(t, "The Deployment Labeled returns should keep its other labels.", labels.Len(), 3,
			"stamp the Deployment you're given: Set changes one entry, and leaves the others.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Labeled(check.Failing(web), "env", "prod") })
		check.Propagated(t, "When its write fails, Labeled should return the error.", err,
			"return what DieStamp returns: the stamped die, or the error your function returned.")
	})

	t.Run("task 2: removing an entry", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Unlabeled(web, "tier") })
		check.NoError(t, "Unlabeled should succeed.", err)
		check.Todo(t, 2, d != nil)
		labels := d.Metadata().Labels()
		check.Equal(t, "The Deployment Unlabeled returns should have no tier label.", labels.Has("tier"), false,
			"Remove(key) removes the entry; Set(key, \"\") would leave it there, empty.")
		check.Equal(t, "The Deployment Unlabeled returns should keep its app label.", labels.At("app"), "web")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Unlabeled(check.Failing(web), "tier") })
		check.Propagated(t, "When its write fails, Unlabeled should return the error.", err,
			"Remove is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 3: reading an entry", func(t *testing.T) {
		tier, ok := check.Call2(t, func() (string, bool) { return maps.Tier(web) })
		check.Todo(t, 3, ok || tier != "")
		check.Equal(t, "Tier of a frontend Deployment should return \"frontend\".", tier, "frontend",
			"At(key) reads an entry's value.")
		check.Equal(t, "Tier of a frontend Deployment should report that it has one.", ok, true,
			"Has(key) reports whether the entry is there.")
		empty, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return m.Metadata().Labels().Set("tier", "")
		})
		dietesting.NoError(t, err)
		_, ok = check.Call2(t, func() (string, bool) { return maps.Tier(empty) })
		check.Equal(t, "Tier of a Deployment labeled tier: \"\" should report that it has one.", ok, true,
			"an entry can be there with an empty value: ask Has(key), rather than comparing the value with \"\".")
		_, ok = check.Call2(t, func() (string, bool) { return maps.Tier(dieappsv1.DeploymentBlank) })
		check.Equal(t, "Tier of a Deployment without labels should report that it has none.", ok, false)
	})

	t.Run("task 4: the keys", func(t *testing.T) {
		got := check.Call(t, func() []string { return maps.LabelKeys(web) })
		check.Todo(t, 4, got != nil)
		check.DeepEqual(t, "LabelKeys should return the labels' keys, sorted.", got, []string{"app", "tier"},
			"a map's Keys() returns them sorted, as a Go map has no order of its own.")
	})

	t.Run("task 5: setting several entries", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return maps.Annotated(web, map[string]string{"team": "web", "pager": "web-oncall"})
		})
		check.NoError(t, "Annotated should succeed.", err)
		check.Todo(t, 5, d != nil)
		check.DeepEqual(t, "The Deployment Annotated returns should have the new annotations, and its owner.",
			d.Metadata().Annotations().Get(), map[string]string{"owner": "team-a", "team": "web", "pager": "web-oncall"},
			"Set each annotation in turn, so the owner annotation stays: setting the whole map would replace it.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return maps.Annotated(check.Failing(web), map[string]string{"team": "web", "pager": "web-oncall"})
		})
		check.Propagated(t, "When its writes fail, Annotated should return the error.", err,
			"collect each Set's error, and return errors.Join of them from the function you give DieStamp.")
	})

	t.Run("task 6: present and empty", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.NoPodLabels(web) })
		check.NoError(t, "NoPodLabels should succeed.", err)
		check.Todo(t, 6, d != nil)
		labels := d.Spec().Template().Metadata().Labels()
		check.Equal(t, "The pods should have no labels in them.", labels.Len(), 0)
		check.True(t, "The pods' labels should be present, as labels: {}.", labels.Get() != nil,
			"Clear() removes a map, so it isn't there at all; Empty() leaves it there, with nothing in it.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.NoPodLabels(check.Failing(web)) })
		check.Propagated(t, "When its write fails, NoPodLabels should return the error.", err,
			"Empty is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 7: promoting", func(t *testing.T) {
		canary, err := web.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return m.Metadata().Labels().Set("canary", "true")
		})
		dietesting.NoError(t, err)
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Promote(canary, "backend") })
		check.NoError(t, "Promote should succeed.", err)
		check.Todo(t, 7, d != nil)
		labels, annotations := d.Metadata().Labels(), d.Metadata().Annotations()
		check.Equal(t, "The Deployment Promote returns should be labeled tier: backend.", labels.At("tier"), "backend",
			"Labeled, of task 1, sets the label.")
		check.Equal(t, "The Deployment Promote returns should have no canary label.", labels.Has("canary"), false,
			"Unlabeled, of task 2, removes it.")
		check.Equal(t, "The Deployment Promote returns should keep its app label.", labels.At("app"), "web")
		check.Equal(t, "The Deployment Promote returns should be annotated with the tier it had.", annotations.At("previous-tier"), "frontend",
			"read the tier with Tier, of task 3, before you label it, and annotate it with Annotated, of task 5.")
		check.Equal(t, "The Deployment Promote returns should keep its owner annotation.", annotations.At("owner"), "team-a")

		empty, err := web.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return m.Metadata().Labels().Set("tier", "")
		})
		dietesting.NoError(t, err)
		d, _ = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Promote(empty, "backend") })
		check.Equal(t, "Promote of a Deployment with an empty tier should annotate it with the empty tier.", d.Metadata().Annotations().Has("previous-tier"), true,
			"an empty tier is a tier: Tier reports whether the label is there, not whether it's empty.")

		untiered, err := web.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return m.Metadata().Labels().Remove("tier")
		})
		dietesting.NoError(t, err)
		d, _ = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Promote(untiered, "backend") })
		check.Equal(t, "Promote of a Deployment without a tier shouldn't annotate it.", d.Metadata().Annotations().Has("previous-tier"), false,
			"annotate only when Tier says there was a tier.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Promote(check.Failing(canary), "backend") })
		check.Propagated(t, "When annotating fails, Promote should return the error.", err,
			"return the error Annotated returns, before going on.")
		labeling := check.FailingAt(t, canary, func(m *dieappsv1.DeploymentDieMut) *diefields.MapMut[string, string] {
			return m.Metadata().Labels()
		})
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return maps.Promote(labeling, "backend") })
		check.Propagated(t, "When labeling fails, Promote should return the error.", err,
			"return the error Labeled returns, before going on, and Unlabeled's too.")
	})
}
