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
	"errors"
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	diemetav1 "reconciler.io/dies/apis/v2/meta/v1"
	widgetv1 "reconciler.io/dies/examples/widget/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Dies for a custom resource, declared locally, and as unstructured dies,
// against its CRD, which declares the list maps the dies' markers do.

func widget(t testing.TB, ns string) *widgetv1.WidgetDie {
	stamped, err := widgetv1.WidgetBlank.DieStamp(func(d *widgetv1.WidgetDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set(ns),
			d.Metadata().Name().Set("web"),
		)
	})
	dietesting.

		// applyObject sends an apply patch, to the status subresource for status,
		// and decodes the result into obj.
		NoError(t, err)
	return stamped

}

func applyObject(t *testing.T, obj client.Object, body []byte, manager string, status bool) {
	t.Helper()
	var err error
	if status {
		err = dies.Status().Patch(context.Background(), obj, client.RawPatch(types.ApplyPatchType, body), client.FieldOwner(manager), client.ForceOwnership)
	} else {
		err = dies.Patch(context.Background(), obj, client.RawPatch(types.ApplyPatchType, body), client.FieldOwner(manager), client.ForceOwnership)
	}
	if err != nil {
		t.Fatalf("apply %s: %v", body, err)
	}
}

func TestWidgetListMapsMergeByKey(t *testing.T) {
	ns := namespace(t)
	for _, port := range []struct {
		name    string
		port    int32
		manager string
	}{{"http", 80, "web"}, {"metrics", 9090, "monitor"}} {
		d, err := widget(t, ns).DieStamp(func(d *widgetv1.WidgetDieMut) error {
			return d.Spec().Ports().At(port.name).Port().Set(port.port)
		})
		dietesting.NoError(t, err)
		body, err := die.ReleaseApplyPatch(d)
		if err != nil {
			t.Fatal(err)
		}
		applyObject(t, d.DieMutable(), body, port.manager, false)
	}

	got := widgetv1.WidgetBlank.DieMutable()
	if err := dies.Get(context.Background(), keyOf(ns, "web"), got); err != nil {
		t.Fatal(err)
	}
	if keys := got.Spec().Ports().Keys(); !slices.Equal(keys, []string{"http", "metrics"}) {
		t.Errorf("ports %v", keys)
	}
	assertOwned(t, got, "monitor", "", `.spec.ports[name="metrics"].name`, `.spec.ports[name="metrics"].port`)
}

func TestWidgetStatusConditions(t *testing.T) {
	ns := namespace(t)
	d := widget(t, ns)
	body, _ := die.ReleaseApplyPatch(d)
	applyObject(t, d.DieMutable(), body, "web", false)

	for _, c := range []struct{ condition, manager string }{{"Ready", "controller"}, {"Healthy", "prober"}} {
		status, err := widget(t, ns).DieStamp(func(d *widgetv1.WidgetDieMut) error {
			_, err := d.Status().Conditions().At(c.condition).DieStamp(func(cd *diemetav1.ConditionDieMut) error {
				return errors.Join(
					cd.Status().Set(diemetav1.ConditionTrue),
					cd.Reason().Set("Checked"),
				)
			})
			dietesting.NoError(t, err)
			return nil
		})
		dietesting.NoError(t, err)
		body, err := die.ReleaseApplyPatch(status, die.Subresource("status"))
		if err != nil {
			t.Fatal(err)
		}
		applyObject(t, status.DieMutable(), body, c.manager, true)
	}

	got := widgetv1.WidgetBlank.DieMutable()
	if err := dies.Get(context.Background(), keyOf(ns, "web"), got); err != nil {
		t.Fatal(err)
	}
	conditions := got.Status().Conditions()
	if conditions.Len() != 2 || conditions.At("Ready").Reason().Get() != "Checked" || conditions.At("Healthy").Status().Get() != diemetav1.ConditionTrue {
		t.Errorf("conditions %+v", got.Status().DieRelease().Conditions)
	}
}

// An unstructured die needs no Go type, or registration: it's applied,
// read and listed as the CRD's kind.
func TestUnstructuredWidget(t *testing.T) {
	ns := namespace(t)
	ctx := context.Background()
	d, err := dieunstructured.BlankFor("example.dev/v1", "Widget").DieStamp(func(d *dieunstructured.ObjectMut) error {
		d.SetNamespace(ns)
		d.SetName("web")
		return d.Node().Field("spec").Field("ports").Item("name", "http").Field("port").Set(int64(80))
	})
	dietesting.NoError(t, err)
	body, err := die.ReleaseApplyPatch(d)
	if err != nil {
		t.Fatal(err)
	}
	applyObject(t, d.DieMutable(), body, "web", false)

	// another manager's port, by key, from what the server has
	read := dieunstructured.BlankFor("example.dev/v1", "Widget").DieMutable()
	if err := dies.Get(ctx, keyOf(ns, "web"), read); err != nil {
		t.Fatal(err)
	}
	more, err := read.DieImmutable().DieStamp(func(d *dieunstructured.ObjectMut) error {
		return d.Node().Field("spec").Field("ports").Item("name", "metrics").Field("port").Set(int64(9090))
	})
	dietesting.NoError(t, err)
	body, err = die.ReleaseApplyPatch(more)
	if err != nil {
		t.Fatal(err)
	}
	applyObject(t, more.DieMutable(), body, "monitor", false)

	list := dieunstructured.NewList("example.dev/v1", "WidgetList")
	if err := dies.List(ctx, list, client.InNamespace(ns)); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("items %d", len(list.Items))
	}
	ports := list.Items[0].Node().Field("spec").Field("ports")
	if ports.Item("name", "http").Field("port").Get() != int64(80) || ports.Item("name", "metrics").Field("port").Get() != int64(9090) {
		t.Errorf("ports %v", ports.Get())
	}
	assertOwned(t, list.Items[0], "monitor", "", `.spec.ports[name="metrics"].name`, `.spec.ports[name="metrics"].port`)
}
