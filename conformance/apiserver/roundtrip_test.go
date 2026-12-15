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

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	utiljson "k8s.io/apimachinery/pkg/util/json"
	"sigs.k8s.io/controller-runtime/pkg/client"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diebatchv1 "reconciler.io/dies/apis/v2/batch/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	dierbacv1 "reconciler.io/dies/apis/v2/rbac/v1"
	widgetv1 "reconciler.io/dies/examples/widget/v1"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Objects created from dies, as the server has them after defaulting, read
// into dies and encoded again, are what the server has: nothing lost,
// nothing added.

type roundTrip struct {
	name string
	// object is created, then read into blank
	object, blank client.Object
}

func roundTrips(t testing.TB, ns string) []roundTrip {

	stamped, err := diecorev1.PodBlank.DieStamp(func(d *diecorev1.PodDieMut) error {
		if err := errors.Join(
			d.Metadata().Namespace().Set(ns),
			d.Metadata().Name().Set("web")); err != nil {
			return err
		}
		d.Spec().Containers().At("app").DieStamp(func(c *diecorev1.ContainerDieMut) error {
			if err := errors.Join(
				c.Image().Set("app:1"),
				c.Ports().At(diecorev1.ContainerPortKey{ContainerPort: 8080}).Name().Set("http")); err != nil {
				return err
			}
			c.Env().At("COLOR").ValueFrom().ConfigMapKeyRef().DieStamp(func(r *diecorev1.ConfigMapKeySelectorDieMut) error {
				return errors.Join(
					r.Name().Set("settings"),
					r.Key().Set("color"),
				)
			})
			return nil
		})
		return nil
	})
	dietesting.NoError(t, err)
	stamped2, err := diecorev1.ServiceBlank.DieStamp(func(d *diecorev1.ServiceDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set(ns),
			d.Metadata().Name().Set("web"),
			d.Spec().Selector().Set(map[string]string{"app": "web"}),
			d.Spec().Ports().At(diecorev1.ServicePortKey{Port: 80}).TargetPort().Set(intstr.FromInt32(8080)),
		)
	})
	dietesting.NoError(t, err)
	stamped3, err := diecorev1.ConfigMapBlank.DieStamp(func(d *diecorev1.ConfigMapDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set(ns),
			d.Metadata().Name().Set("web"),
			d.Data().Set("color", ""),
			d.BinaryData().Set("blob", []byte{0, 1, 2}),
		)
	})
	dietesting.NoError(t, err)
	stamped4, err := diebatchv1.CronJobBlank.DieStamp(func(d *diebatchv1.CronJobDieMut) error {
		if err := errors.Join(
			d.Metadata().Namespace().Set(ns),
			d.Metadata().Name().Set("web"),
			d.Spec().Schedule().Set("@hourly")); err != nil {
			return err
		}
		d.Spec().JobTemplate().Spec().Template().Spec().DieStamp(func(p *diecorev1.PodSpecDieMut) error {
			return errors.Join(
				p.RestartPolicy().Set(diecorev1.RestartPolicyNever),
				p.Containers().At("job").Image().Set("job:1"),
			)
		})
		return nil
	})
	dietesting.NoError(t, err)
	stamped5, err := dierbacv1.RoleBlank.DieStamp(func(d *dierbacv1.RoleDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set(ns),
			d.Metadata().Name().Set("web"),
			d.Rules().SetValue(dierbacv1.PolicyRule{APIGroups: []string{""}, Resources: []string{"configmaps"}, Verbs: []string{"get"}}),
		)
	})
	dietesting.NoError(t, err)
	stamped6, err := widgetv1.WidgetBlank.DieStamp(func(d *widgetv1.WidgetDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set(ns),
			d.Metadata().Name().Set("web"),
			d.Spec().Ports().At("http").Port().Set(80),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
			d.Spec().Match().Exact().Set(false),
		)
	})
	dietesting.NoError(t, err)
	return []roundTrip{
		{"Deployment", deployment(t, ns).DieMutable(), dieappsv1.DeploymentBlank.DieMutable()},
		{"Pod", stamped.DieMutable(), diecorev1.PodBlank.DieMutable()},
		{"Service", stamped2.DieMutable(), diecorev1.ServiceBlank.DieMutable()},
		{"ConfigMap", stamped3.DieMutable(), diecorev1.ConfigMapBlank.DieMutable()},
		{"CronJob", stamped4.DieMutable(), diebatchv1.CronJobBlank.DieMutable()},
		{"Role", stamped5.DieMutable(), dierbacv1.RoleBlank.DieMutable()},
		{"Widget", stamped6.DieMutable(), widgetv1.WidgetBlank.DieMutable()},
	}
}

func TestServerObjectsRoundTripThroughDies(t *testing.T) {
	ns := namespace(t)
	ctx := context.Background()
	for _, rt := range roundTrips(t, ns) {
		t.Run(rt.name, func(t *testing.T) {
			if err := dies.Create(ctx, rt.object); err != nil {
				t.Fatal(err)
			}
			if err := dies.Get(ctx, client.ObjectKeyFromObject(rt.object), rt.blank); err != nil {
				t.Fatal(err)
			}
			gvk, err := dies.GroupVersionKindFor(rt.blank)
			if err != nil {
				t.Fatal(err)
			}
			server := &unstructured.Unstructured{}
			server.SetGroupVersionKind(gvk)
			if err := upstream.Get(ctx, client.ObjectKeyFromObject(rt.object), server); err != nil {
				t.Fatal(err)
			}

			data, err := json.Marshal(rt.blank)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := utiljson.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			want := server.Object
			// the client strips the type metadata of a typed object as it
			// decodes it, which the die has no say in
			delete(want, "apiVersion")
			delete(want, "kind")
			delete(got, "apiVersion")
			delete(got, "kind")
			if !reflect.DeepEqual(got, want) {
				g, _ := json.MarshalIndent(got, "", "  ")
				w, _ := json.MarshalIndent(want, "", "  ")
				t.Errorf("the die encodes:\n%s\nthe server has:\n%s", g, w)
			}
		})
	}
}

// Updating from a die sends the object as it was read, with the change: the
// server's defaults and allocations, such as a Service's cluster IP, are
// kept.
func TestUpdateFromADieKeepsWhatTheServerSet(t *testing.T) {
	ns := namespace(t)
	ctx := context.Background()
	stamped, err := diecorev1.ServiceBlank.DieStamp(func(d *diecorev1.ServiceDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set(ns),
			d.Metadata().Name().Set("web"),
			d.Spec().Selector().Set(map[string]string{"app": "web"}),
			d.Spec().Ports().At(diecorev1.ServicePortKey{Port: 80}).TargetPort().Set(intstr.FromInt32(8080)),
		)
	})
	dietesting.NoError(t, err)
	svc := stamped.DieMutable()
	if err := dies.Create(ctx, svc); err != nil {
		t.Fatal(err)
	}
	before := *svc.Spec().DieRelease()
	if before.ClusterIP == "" {
		t.Fatal("the server allocated no cluster IP")
	}

	read := diecorev1.ServiceBlank.DieMutable()
	if err := dies.Get(ctx, keyOf(ns, "web"), read); err != nil {
		t.Fatal(err)
	}
	dietesting.NoError(t, read.Metadata().Labels().Set("tier", "web"))
	if err := dies.Update(ctx, read); err != nil {
		t.Fatal(err)
	}
	if after := *read.Spec().DieRelease(); !reflect.DeepEqual(after, before) {
		t.Errorf("spec changed:\n%+v\nwas:\n%+v", after, before)
	}
	if read.GetLabels()["tier"] != "web" {
		t.Errorf("labels %v", read.GetLabels())
	}
}

// A list of mutable dies is the list type a client registered with the
// mutable dies lists into.
func TestListIntoListDies(t *testing.T) {
	ns := namespace(t)
	ctx := context.Background()
	for _, name := range []string{"a", "b"} {
		stamped, err := diecorev1.ConfigMapBlank.DieStamp(func(d *diecorev1.ConfigMapDieMut) error {
			return errors.Join(
				d.Metadata().Namespace().Set(ns),
				d.Metadata().Name().Set(name),
				d.Data().Set("name", name),
			)
		})
		dietesting.NoError(t, err)
		cm := stamped.DieMutable()
		if err := dies.Create(ctx, cm); err != nil {
			t.Fatal(err)
		}
	}
	list := diecorev1.NewConfigMapListMut()
	if err := dies.List(ctx, list, client.InNamespace(ns)); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, item := range list.Items {
		// there's no controller manager to publish the namespace's root CA,
		// so these are the only config maps
		names = append(names, item.Data().At("name"))
	}
	if !reflect.DeepEqual(names, []string{"a", "b"}) {
		t.Errorf("items %v", names)
	}
	if list.GetResourceVersion() == "" {
		t.Errorf("the list has no resource version")
	}
}
