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

package base_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Patches fed as intent are released again as the same patch.

func sameJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("%s: %v", got, err)
	}
	_ = json.Unmarshal(want, &w)
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// an apply with each kind of intent
func applied(t testing.TB) *dieappsv1.DeploymentDie {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		if err := errors.Join(
			d.Metadata().Namespace().Set("default"),
			d.Metadata().Name().Set("web"),
			d.Metadata().Labels().Set("tier", "web"),
			d.Spec().Replicas().Set(0),
			d.Spec().Paused().Set(false),
			d.Spec().MinReadySeconds().Clear(),
			d.Spec().Selector().MatchLabels().Set("app", "web"),
			d.Spec().Template().Spec().Tolerations().Empty()); err != nil {
			return err
		}
		d.Spec().Template().Spec().Containers().At("app").DieStamp(func(c *diecorev1.ContainerDieMut) error {
			return errors.Join(
				c.Image().Set("app:1"),
				c.Args().SetValue([]string{"--verbose"}...),
				c.Ports().At(diecorev1.ContainerPortKey{ContainerPort: 8080}).Name().Set("http"),
				c.Env().At("COLOR").ValueFrom().ConfigMapKeyRef().Key().Set("color"),
			)
		})
		return nil
	})
	dietesting.NoError(t, err)
	return stamped

}

func TestDieFeedApplyPatchRoundTrips(t *testing.T) {
	want, err := die.ReleaseApplyPatch(applied(t))
	if err != nil {
		t.Fatal(err)
	}
	fed, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error { return die.FeedApplyPatch(d, want) })
	dietesting.NoError(t, err)
	got, err := die.ReleaseApplyPatch(fed)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, want)
	if !reflect.DeepEqual(*fed.DieRelease(), *applied(t).DieRelease()) {
		t.Errorf("fed value %+v", *fed.DieRelease())
	}
}

// An apply patch is intent over the value, which is kept, and replaces the
// die's intent.
func TestDieFeedApplyPatchOverAValue(t *testing.T) {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return die.FeedUnstructured(d, unstructuredDeployment())
	})
	dietesting.NoError(t, err)
	server, err := stamped.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Spec().Paused().Set(true)
	})
	dietesting.NoError(t, err)
	fed := server.DieMutable()
	dietesting.NoError(t, die.FeedApplyPatch(fed, []byte(`{
		"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": {"name": "web", "namespace": "default"},
		"spec": {"replicas": 5, "minReadySeconds": null, "futureField": "ignored"}
	}`)))
	if fed.Spec().Replicas().Get() != 5 || fed.Spec().Template().Spec().Containers().At("app").Image().Get() != "app:1" {
		t.Errorf("fed %+v", fed.DieRelease().Spec)
	}
	intent := die.Intent(fed)
	if strings.Contains(intent, "paused") || !strings.Contains(intent, "set .spec.replicas = 5") || !strings.Contains(intent, "clear .spec.minReadySeconds") {
		t.Errorf("intent:\n%s", intent)
	}
	// a field the type doesn't have isn't fed
	if strings.Contains(intent, "futureField") {
		t.Errorf("intent:\n%s", intent)
	}
}

// A merge patch fed to the state it was made against makes the same change,
// and releases as the same patch.
func TestDieFeedMergePatchRoundTrips(t *testing.T) {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return die.FeedUnstructured(d, unstructuredDeployment())
	})
	dietesting.NoError(t, err)
	stamped2, err := stamped.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Metadata().Labels().Set("canary", "true"),
			d.Spec().MinReadySeconds().Set(5),
		)
	})
	dietesting.NoError(t, err)
	current := die.Tare(stamped2)

	update, err := current.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Spec().Replicas().Set(0),
			d.Spec().MinReadySeconds().Clear(),
			d.Metadata().Labels().Remove("canary"),
			d.Metadata().Labels().Set("tier", "web"),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:2"),
			d.Spec().Template().Spec().Containers().At("sidecar").Image().Set("sidecar:1"),
		)
	})
	dietesting.NoError(t, err)
	want, err := die.ReleaseMergePatch(update)
	if err != nil {
		t.Fatal(err)
	}
	fed := current.DieMutable()
	dietesting.NoError(t, die.FeedMergePatch(fed, want))
	got, err := die.ReleaseMergePatch(fed)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, want)
	if !reflect.DeepEqual(*fed.DieRelease(), *update.DieRelease()) {
		t.Errorf("fed:\n%+v\nupdate:\n%+v", *fed.DieRelease(), *update.DieRelease())
	}
}

// A patch is of a root die: feeding one to a die within another is a mistake
// in the code, which panics.
func TestDieFeedPatchOnAChildPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(error).Error(), "only supported on a root die") {
			t.Errorf("recovered %v", r)
		}
	}()
	_ = die.FeedMergePatch(dieappsv1.DeploymentBlank.DieMutable().Spec(), []byte(`{}`))
}
