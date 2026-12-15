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

package v1_test

import (
	"errors"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diebatchv1 "reconciler.io/dies/apis/v2/batch/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	diecmp "reconciler.io/dies/v2/die/cmp"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func assertIntent(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s intent\n got: %s\nwant: %s", what, got, want)
	}
}

// A jig's intent is its source's, through its bindings: what is written
// through the jig, or to the source, at the locations the jig binds, at the
// jig's own locations.
func TestJigIntentIsTheSources(t *testing.T) {
	deploy := dieappsv1.DeploymentBlank.DieMutable()
	ps, _ := jigsv1.PodSpecableJig.MustHoldMut(deploy)
	dietesting.NoError(t, ps.Template().Spec().Containers().At("app").Image().Set("app:1"))
	// not bound by the jig, so not its intent
	dietesting.NoError(t, deploy.Spec().Replicas().Set(3))

	assertIntent(t, "jig", die.Intent(ps), `set .template.spec.containers[name=app].image = "app:1"`)
	assertIntent(t, "jig's template", die.Intent(ps.Template()), `set .template.spec.containers[name=app].image = "app:1"`)

	// as for a jig of an immutable die, whose intent was written to it
	ro, _ := jigsv1.PodSpecableJig.MustHold(deploy.DieImmutable())
	assertIntent(t, "immutable jig", die.Intent(ro), `set .template.spec.containers[name=app].image = "app:1"`)
}

// Two jig locations bound to the same source location both have its intent.
func TestOverlappingBindingsShareIntent(t *testing.T) {
	pod, err := diecorev1.PodBlank.DieStamp(func(d *diecorev1.PodDieMut) error {
		return d.Metadata().Labels().Set("app", "web")
	})
	dietesting.NoError(t, err)
	ps, _ := jigsv1.PodSpecableJig.MustHold(pod)
	assertIntent(t, "jig", die.Intent(ps), "set .metadata.labels[\"app\"] = \"web\"\nset .template.metadata.labels[\"app\"] = \"web\"")
}

// Where a transform presents the source, its operations can't be mapped:
// any intent below the binding sets the binding's whole value.
func TestTransformedIntentSetsTheBinding(t *testing.T) {
	container, err := diecorev1.ContainerBlank.DieStamp(func(d *diecorev1.ContainerDieMut) error {
		return errors.Join(
			d.Name().Set("app"),
			d.Image().Set("registry.example/app:1"),
		)
	})
	dietesting.NoError(t, err)
	ci, _ := jigsv1.ContainerImageJig.MustHold(container)
	assertIntent(t, "jig", die.Intent(ci), "set .name = \"app\"\nset .image = {\"repository\":\"registry.example/app\",\"tag\":\"1\"}")

	// the binding's value, not the source's: none of it was written
	unwritten, _ := jigsv1.ContainerImageJig.MustHold(diecorev1.ContainerBlank)
	assertIntent(t, "unwritten jig", die.Intent(unwritten), "")
}

// As for an aggregate of several source locations.
func TestAggregatedIntentSetsTheBinding(t *testing.T) {
	deploy, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1")
	})
	dietesting.NoError(t, err)
	w, _ := jigsv1.WorkloadJig.MustHold(deploy)
	assertIntent(t, "jig", die.Intent(w), "set .containers = [{\"name\":\"app\",\"image\":\"app:1\",\"resources\":{}}]")
}

// Jigs of different types compare by what the jig binds, value and intent.
func TestJigsOfDifferentTypesCompare(t *testing.T) {
	deploy := func(image string) *jigsv1.PodSpecableDie {
		stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
			return errors.Join(
				d.Spec().Replicas().Set(3),
				d.Spec().Template().Spec().Containers().At("app").Image().Set(image),
			)
		})
		dietesting.NoError(t, err)
		ps, _ := jigsv1.PodSpecableJig.MustHold(stamped)
		return ps
	}
	cron := func(image string) *jigsv1.PodSpecableDie {
		stamped2, err := diebatchv1.CronJobBlank.DieStamp(func(d *diebatchv1.CronJobDieMut) error {
			return errors.Join(
				d.Spec().Schedule().Set("@daily"),
				d.Spec().JobTemplate().Spec().Template().Spec().Containers().At("app").Image().Set(image),
			)
		})
		dietesting.NoError(t, err)
		ps, _ := jigsv1.PodSpecableJig.MustHold(stamped2)
		return ps
	}
	if x, y := deploy("app:1"), cron("app:1"); !x.Equal(y) || diecmp.Diff(x, y) != "" {
		t.Errorf("equal %v, diff:\n%s", x.Equal(y), diecmp.Diff(x, y))
	}
	if x, y := deploy("app:1"), cron("app:2"); x.Equal(y) || diecmp.Diff(x, y) == "" {
		t.Errorf("expected a difference")
	}

	// the same value, with different intent, differs
	fed, err := diebatchv1.CronJobBlank.DieStamp(func(d *diebatchv1.CronJobDieMut) error {
		return die.FeedJSON(d, []byte(`{"spec": {"jobTemplate": {"spec": {"template": {"spec": {"containers": [{"name": "app", "image": "app:1"}]}}}}}}`))
	})
	dietesting.NoError(t, err)
	y, _ := jigsv1.PodSpecableJig.MustHold(fed)
	x := deploy("app:1")
	if x.DieRelease().Template.Spec.Containers[0].Image != y.DieRelease().Template.Spec.Containers[0].Image {
		t.Fatalf("expected the same image")
	}
	if x.Equal(y) || diecmp.Diff(x, y) == "" {
		t.Errorf("equal %v, diff %q", x.Equal(y), diecmp.Diff(x, y))
	}
	t.Logf("diff:\n%s", diecmp.Diff(x, y))
}

// Jigs of different types compare by what the jig binds, ignoring what the
// comparison doesn't care about by the jig's own locations.
func TestJigsCompareIgnoringFields(t *testing.T) {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Metadata().Name().Set("web"),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.NoError(t, err)
	deploy, _ := jigsv1.PodSpecableJig.MustHold(stamped)
	stamped2, err := diebatchv1.CronJobBlank.DieStamp(func(d *diebatchv1.CronJobDieMut) error {
		return errors.Join(
			d.Metadata().Name().Set("nightly"),
			d.Spec().JobTemplate().Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.NoError(t, err)
	cron, _ := jigsv1.PodSpecableJig.MustHold(stamped2)
	ignore := diecmp.IgnoreFields(jigsv1.PodSpecableBlank.Metadata())
	if diff := diecmp.Diff(deploy, cron); diff == "" {
		t.Errorf("expected the names to differ")
	}
	if diff := diecmp.Diff(deploy, cron, ignore); diff != "" {
		t.Errorf("unexpected diff:\n%s", diff)
	}
	if diff := diecmp.DiffRelease(deploy, cron, ignore); diff != "" {
		t.Errorf("unexpected release diff:\n%s", diff)
	}
}
