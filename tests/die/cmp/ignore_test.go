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

package cmp_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diebatchv1 "reconciler.io/dies/apis/v2/batch/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diecmp "reconciler.io/dies/v2/die/cmp"
	"reconciler.io/dies/v2/die/unstructured"
)

// diffs reports the diff of x and y both ways: by content, and released.
func diffs(x, y any, opts ...cmp.Option) map[string]string {
	return map[string]string{
		"Diff":        diecmp.Diff(x, y, opts...),
		"DiffRelease": diecmp.DiffRelease(x, y, opts...),
	}
}

func assertNoDiffs(t *testing.T, what string, x, y any, opts ...cmp.Option) {
	t.Helper()
	for flavor, diff := range diffs(x, y, opts...) {
		if diff != "" {
			t.Errorf("%s: %s:\n%s", what, flavor, diff)
		}
	}
}

func assertDiffs(t *testing.T, what string, x, y any, contains string, opts ...cmp.Option) {
	t.Helper()
	for flavor, diff := range diffs(x, y, opts...) {
		if !strings.Contains(diff, contains) {
			t.Errorf("%s: %s should show %s:\n%s", what, flavor, contains, diff)
		}
	}
}

func TestIgnoreFields(t *testing.T) {
	blank := dieappsv1.DeploymentDieBlank
	with := func(fn func(d *deploy)) *dieappsv1.DeploymentDie {
		d := named(t, "web").DieStamp(fn)
		return d
	}

	x := with(func(d *deploy) {
		d.Metadata().ResourceVersion().Set("1")
		d.Spec().Replicas().Set(1)
	})
	y := with(func(d *deploy) {
		d.Metadata().ResourceVersion().Set("2")
		d.Spec().Replicas().Set(1)
	})
	assertDiffs(t, "resource versions", x, y, "2")
	assertNoDiffs(t, "resource versions, ignored", x, y, diecmp.IgnoreFields(blank.Metadata().ResourceVersion()))
	assertNoDiffs(t, "resource versions, metadata ignored", x, y, diecmp.IgnoreFields(blank.Metadata()))

	// only what's ignored
	z := with(func(d *deploy) {
		d.Metadata().ResourceVersion().Set("2")
		d.Spec().Replicas().Set(2)
	})
	assertDiffs(t, "replicas", x, z, "2", diecmp.IgnoreFields(blank.Metadata().ResourceVersion()))

	// an inline field
	api := with(func(d *deploy) {
		d.APIVersion().Set("apps/v2")
	})
	assertDiffs(t, "apiVersion", named(t, "web"), api, "apps/v2")
	assertNoDiffs(t, "apiVersion, ignored", named(t, "web"), api, diecmp.IgnoreFields(blank.APIVersion()))

	// a subresource
	ready := with(func(d *deploy) {
		d.Status().ReadyReplicas().Set(1)
	})
	assertNoDiffs(t, "status, ignored", named(t, "web"), ready, diecmp.IgnoreFields(blank.Status()))

	// a list-map element by its key, present on either side or both
	app := func(image string) func(d *deploy) {
		return func(d *deploy) {
			d.Spec().Template().Spec().Containers().At("app").Image().Set(image)
		}
	}
	sidecar := func(image string) func(d *deploy) {
		return func(d *deploy) {
			d.Spec().Template().Spec().Containers().At("sidecar").Image().Set(image)
		}
	}
	both := func(fns ...func(d *deploy)) *dieappsv1.DeploymentDie {
		return with(func(d *deploy) {
			for _, fn := range fns {
				fn(d)
			}
		})
	}
	ignoreSidecar := diecmp.IgnoreFields(blank.Spec().Template().Spec().Containers().At("sidecar"))
	assertNoDiffs(t, "a sidecar on one side", both(app("app:1"), sidecar("proxy:1")), both(app("app:1")), ignoreSidecar)
	assertNoDiffs(t, "different sidecars", both(app("app:1"), sidecar("proxy:1")), both(app("app:1"), sidecar("proxy:2")), ignoreSidecar)
	assertDiffs(t, "different apps", both(app("app:1"), sidecar("proxy:1")), both(app("app:2"), sidecar("proxy:1")), "app:2", ignoreSidecar)

	// a field the type doesn't have is compared by content only, and
	// ignored by an enclosing location
	future := fedJSON(t, `{"spec": {"futureField": 1}}`)
	future2 := fedJSON(t, `{"spec": {"futureField": 2}}`)
	if diff := diecmp.Diff(future, future2, diecmp.IgnoreFields(blank.Spec())); diff != "" {
		t.Errorf("unexpected diff:\n%s", diff)
	}
}

// A location within a blank applies to dies of the blank's type only.
func TestIgnoreFieldsByType(t *testing.T) {
	cron := func(name string) *diebatchv1.CronJobDie {
		stamped := diebatchv1.CronJobDieBlank.DieStamp(func(d *diebatchv1.CronJobDieMut) { d.Metadata().Name().Set(name) })
		return stamped
	}
	type pair struct {
		Deployment *dieappsv1.DeploymentDie
		CronJob    *diebatchv1.CronJobDie
	}
	x, y := pair{named(t, "web"), cron("web")}, pair{named(t, "api"), cron("api")}
	ignore := diecmp.IgnoreFields(dieappsv1.DeploymentDieBlank.Metadata().Name())
	assertNoDiffs(t, "deployments", x.Deployment, y.Deployment, ignore)
	assertDiffs(t, "cron jobs", x.CronJob, y.CronJob, `"api"`, ignore)
	assertDiffs(t, "pairs", x, y, `"api"`, ignore)
	// and within dies wherever they are, such as a list die's items
	list := func(names ...string) *dieappsv1.DeploymentListDieMut {
		var items []*deploy
		for _, n := range names {
			stamped2 := named(t, "web").DieStamp(func(d *deploy) { d.Metadata().ResourceVersion().Set(n) })
			items = append(items, stamped2.DieMutable())
		}
		return dieappsv1.NewDeploymentListDieMut(items...)
	}
	assertNoDiffs(t, "list items", list("1", "2"), list("3", "4"), diecmp.IgnoreFields(dieappsv1.DeploymentDieBlank.Metadata().ResourceVersion()))
}

// Unstructured dies are ignored by the locations of unstructured blanks.
func TestIgnoreFieldsOfUnstructured(t *testing.T) {
	obj := func(size int64) *unstructured.Object {
		stamped := unstructured.BlankFor("example.dev/v1", "Widget").DieStamp(func(d *unstructured.ObjectMut) {
			d.Node().Field("spec").Field("size").Set(size)
			d.Node().Field("spec").Field("color").Set("blue")
		})
		return stamped

	}
	assertDiffs(t, "sizes", obj(1), obj(2), "2")
	assertNoDiffs(t, "sizes, ignored", obj(1), obj(2), diecmp.IgnoreFields(unstructured.Blank.Node().Field("spec").Field("size")))
}

// A location of every element ignores it in each, and nothing else.
func TestIgnoreFieldsOfEveryElement(t *testing.T) {
	blank := dieappsv1.DeploymentDieBlank
	each := blank.Spec().Template().Spec().Containers().AtEach()
	of := func(images map[string]string, fns ...func(d *deploy)) *dieappsv1.DeploymentDie {
		return named(t, "web").DieStamp(func(d *deploy) {
			for _, name := range []string{"app", "a]b[*]"} {
				d.Spec().Template().Spec().Containers().At(name).Image().Set(images[name])
			}
			for _, fn := range fns {
				fn(d)
			}
		})
	}
	x := of(map[string]string{"app": "app:1", "a]b[*]": "b:1"})
	y := of(map[string]string{"app": "app:2", "a]b[*]": "b:2"})
	assertDiffs(t, "images", x, y, "app:2")
	assertNoDiffs(t, "images, ignored", x, y, diecmp.IgnoreFields(each.Image()))
	assertNoDiffs(t, "images, by a bare path", x, y, diecmp.IgnoreFields(each.Image().DiePath()))
	assertNoDiffs(t, "images, containers ignored", x, y, diecmp.IgnoreFields(each))
	assertDiffs(t, "images, args ignored", x, y, "app:2", diecmp.IgnoreFields(each.Args()))
	z := of(map[string]string{"app": "app:2", "a]b[*]": "b:2"}, func(d *deploy) {
		d.Spec().Template().Spec().Containers().At("app").ImagePullPolicy().Set("Always")
	})
	assertDiffs(t, "a field whose name the ignored one's starts", x, z, "Always", diecmp.IgnoreFields(each.Image()))

	// nested, on one side
	port := func(d *deploy) {
		d.Spec().Template().Spec().Containers().At("app").Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: 80, Protocol: "TCP"}).Name().Set("http")
	}
	p := of(map[string]string{"app": "app:1", "a]b[*]": "b:1"}, port)
	assertDiffs(t, "ports", x, p, "http")
	assertNoDiffs(t, "ports, ignored", x, p, diecmp.IgnoreFields(each.Ports()))

	// every entry of a map
	label := func(v string) func(d *deploy) {
		return func(d *deploy) { d.Metadata().Labels().Set("x.y/z]", v); d.Metadata().Labels().Set("b", v) }
	}
	l1, l2 := of(nil, label("1")), of(nil, label("2"))
	assertDiffs(t, "labels", l1, l2, "x.y/z]")
	assertNoDiffs(t, "labels, ignored", l1, l2, diecmp.IgnoreFields(blank.Metadata().Labels().AtEach()))
	assertDiffs(t, "labels, annotations ignored", l1, l2, "x.y/z]", diecmp.IgnoreFields(blank.Metadata().Annotations().AtEach()))
}

// When each condition last changed is ignored, however conditions are written,
// but for the intent of one set whole.
func TestIgnoreFieldsOfEveryCondition(t *testing.T) {
	ignore := diecmp.IgnoreFields(dieappsv1.DeploymentDieBlank.Status().Conditions().AtEach().LastTransitionTime())
	at := func(s int64, whole bool) *dieappsv1.DeploymentDie {
		return named(t, "web").DieStamp(func(d *deploy) {
			for _, ct := range []appsv1.DeploymentConditionType{"Available", "Progressing"} {
				if whole {
					d.Status().Conditions().SetValue(appsv1.DeploymentCondition{Type: ct, Status: "True", LastTransitionTime: metav1.Unix(s, 0)})
					continue
				}
				c := d.Status().Conditions().At(ct)
				c.Status().Set("True")
				c.LastTransitionTime().Set(metav1.Unix(s, 0))
			}
		})
	}
	assertDiffs(t, "times", at(1, false), at(2, false), "Available")
	assertNoDiffs(t, "times, ignored", at(1, false), at(2, false), ignore)
	if diff := diecmp.DiffRelease(at(1, true), at(2, true), ignore); diff != "" {
		t.Errorf("times of conditions set whole, released:\n%s", diff)
	}
	if diff := diecmp.Diff(at(1, true), at(2, true), ignore); !strings.Contains(diff, "set .status.conditions") {
		t.Errorf("the intent of conditions set whole should differ:\n%s", diff)
	}
}
