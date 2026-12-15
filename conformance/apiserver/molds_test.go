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

package apiserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	widgetv1 "reconciler.io/dies/examples/widget/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Unstructured dies with the server's molds apply as typed dies do.

var (
	deploymentGVK = schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}
	widgetGVK     = schema.GroupVersionKind{Group: "example.dev", Version: "v1", Kind: "Widget"}
)

// For the same changes, an unstructured Deployment with the server's schema
// sends the same apply as the typed die. The changes are made through a typed
// jig of the unstructured die, so they're the same intent.
func TestUnstructuredAppliesAsTyped(t *testing.T) {
	blank := moldedBlank(t, serverMolds(t), deploymentGVK)
	stamped, err := deployment(t, "default").DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		if err := errors.Join(
			d.Metadata().Labels().Set("tier", "web"),
			d.Spec().MinReadySeconds().Set(5)); err != nil {
			return err
		}
		ref := d.Spec().Template().Spec().Containers().At("app").Env().At("COLOR").ValueFrom().ConfigMapKeyRef()
		return errors.Join(
			ref.Name().Set("settings"),
			ref.Key().Set("color"),
		)
	})
	dietesting.NoError(t, err)
	server := die.MustReleaseJSON(stamped)

	for _, c := range []struct {
		name   string
		server bool
		change func(d *dieappsv1.DeploymentDieMut) error
	}{
		{"from a blank", false, func(d *dieappsv1.DeploymentDieMut) error {
			c := d.Spec().Template().Spec().Containers().At("app")
			return errors.Join(
				d.Metadata().Namespace().Set("default"),
				d.Metadata().Name().Set("web"),
				d.Spec().Replicas().Set(0),
				d.Spec().Selector().MatchLabels().Set("app", "web"),
				c.Image().Set("app:1"),
				c.Args().SetValue("--verbose"),
				c.Ports().At(diecorev1.ContainerPortKey{ContainerPort: 8080, Protocol: diecorev1.ProtocolTCP}).Name().Set("http"),
				d.Spec().Template().Spec().Tolerations().Empty(),
			)
		}},
		{"clearing a field", true, func(d *dieappsv1.DeploymentDieMut) error {
			return d.Spec().MinReadySeconds().Clear()
		}},
		{"removing a map entry", true, func(d *dieappsv1.DeploymentDieMut) error {
			return d.Metadata().Labels().Remove("tier")
		}},
		{"within an atomic struct", true, func(d *dieappsv1.DeploymentDieMut) error {
			return d.Spec().Template().Spec().Containers().At("app").Env().At("COLOR").ValueFrom().ConfigMapKeyRef().Key().Set("colour")
		}},
		{"removing a list-map element", true, func(d *dieappsv1.DeploymentDieMut) error {
			return errors.Join(
				d.Spec().Template().Spec().Containers().Remove("app"),
				d.Spec().Template().Spec().Containers().At("sidecar").Image().Set("sidecar:1"),
			)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			typed, u := dieappsv1.DeploymentBlank, blank
			var err error
			if c.server {
				typed, err = typed.DieStamp(func(d *dieappsv1.DeploymentDieMut) error { return die.FeedJSON(d, server) })
				dietesting.NoError(t, err)
				u, err = u.DieStamp(func(d *dieunstructured.ObjectMut) error { return die.FeedJSON(d, server) })
				dietesting.NoError(t, err)
			}
			typed, err = typed.DieStamp(c.change)
			dietesting.NoError(t, err)
			mu := u.DieMutable()
			dietesting.NoError(t, c.change(dieunstructured.JigAsMut[*dieappsv1.DeploymentDieMut](mu.Node())))

			want, err := die.ReleaseApplyPatch(typed)
			if err != nil {
				t.Fatal(err)
			}
			got, err := die.ReleaseApplyPatch(mu)
			if err != nil {
				t.Fatal(err)
			}
			var g, w any
			_ = json.Unmarshal(got, &g)
			_ = json.Unmarshal(want, &w)
			if !reflect.DeepEqual(g, w) {
				t.Errorf("unstructured applies:\n%s\ntyped applies:\n%s", got, want)
			}
		})
	}
}

// A custom resource's validation rejects null for a field that isn't
// nullable, so clearing one is left out of an apply, and the field stays
// another manager's; a nullable field is sent as null, and removed. A typed
// die knows from its markers, and an unstructured one from the CRD's schema.
func TestClearingCustomResourceFields(t *testing.T) {
	ns := namespace(t)
	ctx := context.Background()
	unstructuredBlank := moldedBlank(t, serverMolds(t), widgetGVK)

	applyU := func(t *testing.T, d *dieunstructured.Object, manager string) *dieunstructured.Object {
		t.Helper()
		body, err := die.ReleaseApplyPatch(d)
		if err != nil {
			t.Fatal(err)
		}
		got, err := d.DieStamp(func(d *dieunstructured.ObjectMut) error {
			return dies.Patch(ctx, d, client.RawPatch(types.ApplyPatchType, body), client.FieldOwner(manager), client.ForceOwnership)
		})
		if err != nil {
			t.Fatalf("apply %s: %v", body, err)
		}
		return got
	}
	for _, c := range []struct {
		name  string
		clear func(manager string)
	}{
		{"typed", func(manager string) {
			d, err := widget(t, ns).DieStamp(func(d *widgetv1.WidgetDieMut) error {
				return errors.Join(
					d.Spec().Match().Exact().Clear(),
					d.Spec().Match().Note().Clear(),
				)
			})
			dietesting.NoError(t, err)
			body, err := die.ReleaseApplyPatch(d)
			if err != nil {
				t.Fatal(err)
			}
			applyObject(t, d.DieMutable(), body, manager, false)
		}},
		{"unstructured", func(manager string) {
			stamped, err := unstructuredBlank.DieStamp(func(d *dieunstructured.ObjectMut) error {
				d.SetNamespace(ns)
				d.SetName("web")
				match := d.Node().Field("spec").Field("match")
				return errors.Join(
					match.Field("equal").Clear(),
					match.Field("note").Clear(),
				)
			})
			dietesting.NoError(t, err)
			applyU(t, stamped, manager)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			stamped2, err := unstructuredBlank.DieStamp(func(d *dieunstructured.ObjectMut) error {
				d.SetNamespace(ns)
				d.SetName("web")
				match := d.Node().Field("spec").Field("match")
				return errors.Join(
					match.Field("equal").Set(true),
					match.Field("note").Set("set by matcher"),
				)
			})
			dietesting.NoError(t, err)
			applyU(t, stamped2, "matcher")

			c.clear("clearer-" + c.name)
			// what the server has, rather than a die with its intent on top
			got, err := dieunstructured.BlankFor("example.dev/v1", "Widget").DieStamp(func(d *dieunstructured.ObjectMut) error {
				return dies.Get(ctx, keyOf(ns, "web"), d)
			})
			if err != nil {
				t.Fatal(err)
			}
			match := got.Node().Field("spec").Field("match")
			if match.Field("note").Has() {
				t.Errorf("match %v, want note removed", match.Get())
			}
			if !match.Field("equal").Has() {
				t.Errorf("match %v, want equal left to matcher", match.Get())
			}
			assertOwns(t, got, "clearer-"+c.name, "", ".spec.match.note")
		})
	}
}
