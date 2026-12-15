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

package unstructured_test

import (
	"errors"
	"testing"

	appsv1 "k8s.io/api/apps/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	"reconciler.io/dies/v2/die/unstructured"
)

func TestJigAs(t *testing.T) {
	d, err := unstructured.Blank.DieStamp(func(d *unstructured.ObjectMut) error { return die.FeedUnstructured(d, server()) })
	dietesting.NoError(t, err)

	app := unstructured.JigAs[*diecorev1.ContainerDie](d.Node().Field("spec").Field("containers").Item("name", "app"))
	if got := app.Image().Get(); got != "app:1" {
		t.Errorf("image %q", got)
	}
	// the jig of an immutable die is immutable, and of a mutable die,
	// JigAsMut, mutable: JigAs takes only immutable dies and nodes, and
	// JigAsMut only mutable ones

	d, err = d.DieStamp(func(d *unstructured.ObjectMut) error {
		containers := d.Node().Field("spec").Field("containers")
		app := unstructured.JigAsMut[*diecorev1.ContainerDieMut](containers.Item("name", "app"))
		if err := errors.Join(
			app.Image().Set("app:2"),
			app.Ports().At(diecorev1.ContainerPortKey{ContainerPort: 8080}).Name().Set("http"),
			app.Env().At("MODE").Value().Set("full"),
			// reads see writes to the node, through either
			containers.Item("name", "app").Field("workingDir").Set("/srv")); err != nil {
			return err
		}
		if got := app.WorkingDir().Get(); got != "/srv" {
			t.Errorf("workingDir %q", got)
		}
		// a jig of a list element by its index
		proxy := unstructured.JigAsMut[*diecorev1.ContainerDieMut](containers.Index(1))
		return proxy.Args().SetValue([]string{"--verbose"}...)
	})
	dietesting.

		// only what was written is intent, and unknown fields are kept
		NoError(t, err)

	got, err := die.ReleaseMergePatch(d)
	assertJSON(t, got, err, `{"spec": {"containers": [
		{"name": "app", "image": "app:2", "futureField": {"from": "a newer API"}, "workingDir": "/srv",
		 "ports": [{"containerPort": 8080, "protocol": "TCP", "name": "http"}],
		 "env": [{"name": "MODE", "value": "full"}]},
		{"name": "proxy", "image": "proxy:1", "args": ["--verbose"]}
	]}}`)

	// a jig's copy is detached, and keeps only the fields its type knows
	copied := unstructured.JigAs[*diecorev1.ContainerDie](d.Node().Field("spec").Field("containers").Item("name", "app")).DeepCopy()
	if got := copied.Image().Get(); got != "app:2" {
		t.Errorf("image %q", got)
	}
}

// The whole of an unstructured die can be read and held as a typed die.
func TestJigAsOfAnUnstructuredObject(t *testing.T) {
	stamped, err := unstructured.BlankFor("apps/v1", "Deployment").DieStamp(func(d *unstructured.ObjectMut) error {
		return errors.Join(
			d.Node().Field("metadata").Field("name").Set("web"),
			d.Node().Field("spec").Field("futureField").Set(true),
		)
	})
	dietesting.NoError(t, err)
	d := die.Tare(stamped)

	if got := unstructured.MustGetAs[appsv1.Deployment](d).Name; got != "web" {
		t.Errorf("name %q", got)
	}
	stamped2, err := d.DieStamp(func(d *unstructured.ObjectMut) error {
		deploy := unstructured.JigAsMut[*dieappsv1.DeploymentDieMut](d)
		if got := deploy.Metadata().Name().Get(); got != "web" {
			t.Errorf("name %q", got)
		}
		return deploy.Spec().Template().Spec().Containers().At("app").Image().Set("app:1")
	})
	dietesting.NoError(t, err)
	d = stamped2

	got, err := die.ReleaseMergePatch(d)
	assertJSON(t, got, err, `{"spec": {"template": {"spec": {"containers": [{"name": "app", "image": "app:1"}]}}}}`)
	if d.Node().Field("spec").Field("futureField").Get() != true {
		t.Error("unknown field lost")
	}
}
