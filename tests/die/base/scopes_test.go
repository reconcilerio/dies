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
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Except leaves a location out of what is sent of a value written whole, whether
// or not it was written after, rather than sending what it was before.
func TestExceptWithinAValueWrittenWhole(t *testing.T) {
	const pod = `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {
		"containers": [{"name": "side", "image": "side:1"}], "securityContext": {"runAsUser": 1}
	}}`
	id := func(n int64) *int64 { return &n }
	app := corev1.Container{Name: "app", Image: "app:1", TTY: true}
	feed := func(d *diecorev1.PodDieMut) {
		die.Feed(d.Spec().SecurityContext(), &corev1.PodSecurityContext{RunAsUser: id(5), RunAsGroup: id(6)})
	}
	user := func(d *diecorev1.PodDieMut) die.Located { return d.Spec().SecurityContext().RunAsUser() }
	image := func(d *diecorev1.PodDieMut) die.Located { return d.Spec().Containers().At("app").Image() }
	const sent = `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}`
	for name, tc := range map[string]struct {
		write  func(d *diecorev1.PodDieMut)
		except func(d *diecorev1.PodDieMut) die.Located
		// what an apply sends of the spec, and a merge patch, which sends a list
		// whole, as it is
		apply, merge string
	}{
		"a struct": {feed, user, `{"securityContext": {"runAsGroup": 6}}`, `{"securityContext": {"runAsGroup": 6}}`},
		"a struct, written after": {func(d *diecorev1.PodDieMut) {
			feed(d)
			d.Spec().SecurityContext().RunAsUser().Set(9)
		}, user, `{"securityContext": {"runAsGroup": 6}}`, `{"securityContext": {"runAsGroup": 6}}`},
		"a struct without it": {func(d *diecorev1.PodDieMut) {
			die.Feed(d.Spec().SecurityContext(), &corev1.PodSecurityContext{RunAsGroup: id(6)})
		}, user, `{"securityContext": {"runAsGroup": 6}}`, `{"securityContext": {"runAsGroup": 6}}`},
		"a struct cleared, then written": {func(d *diecorev1.PodDieMut) {
			die.Clear(d.Spec().SecurityContext())
			d.Spec().SecurityContext().RunAsUser().Set(9)
			d.Spec().SecurityContext().RunAsGroup().Set(6)
		}, user, `{"securityContext": {"runAsGroup": 6}}`, `{"securityContext": {"runAsGroup": 6}}`},
		"an element": {func(d *diecorev1.PodDieMut) { d.Spec().Containers().SetValue(app) }, image,
			`{"containers": [{"name": "app", "tty": true}]}`,
			`{"containers": [{"name": "side", "image": "side:1"}, {"name": "app", "image": "app:1", "tty": true}]}`},
		"an element, written after": {func(d *diecorev1.PodDieMut) {
			d.Spec().Containers().SetValue(app)
			d.Spec().Containers().At("app").Image().Set("app:2")
		}, image,
			`{"containers": [{"name": "app", "tty": true}]}`,
			`{"containers": [{"name": "side", "image": "side:1"}, {"name": "app", "image": "app:2", "tty": true}]}`},
		"every element": {func(d *diecorev1.PodDieMut) {
			d.Spec().Containers().SetValue(app)
			d.Spec().Containers().At("app").Image().Set("app:2")
			d.Spec().Containers().At("side").Image().Set("side:2")
			d.Spec().Containers().At("side").TTY().Set(true)
		}, func(d *diecorev1.PodDieMut) die.Located { return d.Spec().Containers().AtEach().Image() },
			`{"containers": [{"name": "app", "tty": true}, {"name": "side", "tty": true}]}`,
			`{"containers": [{"name": "side", "image": "side:2", "tty": true}, {"name": "app", "image": "app:2", "tty": true}]}`},
		// its key identifies it
		"an element's name": {func(d *diecorev1.PodDieMut) { d.Spec().Containers().SetValue(app) },
			func(d *diecorev1.PodDieMut) die.Located { return d.Spec().Containers().At("app").Name() },
			`{"containers": [{"name": "app", "image": "app:1", "tty": true}]}`,
			`{"containers": [{"name": "side", "image": "side:1"}, {"name": "app", "image": "app:1", "tty": true}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			d := diecorev1.PodDieBlank.DieMutable()
			dietesting.NoError(t, die.FeedJSON(d, []byte(pod)))
			tc.write(d)
			before := die.Intent(d)
			got, err := die.ReleaseApplyPatch(d, die.Except(tc.except(d)))
			assertJSON(t, got, err, sent+`, "spec": `+tc.apply+`}`)
			got, err = die.ReleaseMergePatch(d, die.Except(tc.except(d)))
			assertJSON(t, got, err, `{"spec": `+tc.merge+`}`)
			if die.Intent(d) != before {
				t.Error("a scope changed the die's intent")
			}
		})
	}
}

// Scopes passed together each narrow what the one before kept.
func TestExceptThenOnly(t *testing.T) {
	d := diecorev1.PodDieBlank.DieMutable()
	d.Metadata().Name().Set("web")
	die.Feed(d.Spec().SecurityContext(), &corev1.PodSecurityContext{RunAsUser: new(int64)})
	user := d.Spec().SecurityContext().RunAsUser()
	got, err := die.ReleaseApplyPatch(d, die.Except(user), die.Only(user))
	assertJSON(t, got, err, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}}`)
}

// So of a map's entries, which are written whole with their object's metadata.
func TestExceptAnEntryOfAMapWrittenWhole(t *testing.T) {
	d := diecorev1.PodDieBlank.DieMutable()
	die.Feed(d.Metadata(), &metav1.ObjectMeta{Name: "web", Labels: map[string]string{"a": "1", "b": "1"}})
	d.Metadata().Labels().Set("a", "2")
	got, err := die.ReleaseApplyPatch(d, die.Except(d.Metadata().Labels().Entry("a")))
	assertJSON(t, got, err, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web", "labels": {"b": "1"}}}`)
	got, err = die.ReleaseApplyPatch(d, die.Except(d.Metadata().Labels()))
	assertJSON(t, got, err, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}}`)
}

// The fields of a struct that another inlines are each left out, or kept.
func TestScopeOfAnInlinedStruct(t *testing.T) {
	d := diecorev1.PodSpecDieBlank.DieMutable()
	d.Volumes().At("tmp").EmptyDir().Medium().Set("Memory")
	source := d.Volumes().At("tmp").VolumeSource()
	got, err := die.ReleaseApplyPatch(d, die.Except(source))
	assertJSON(t, got, err, `{"volumes": [{"name": "tmp"}]}`)
	got, err = die.ReleaseApplyPatch(d, die.Only(source))
	assertJSON(t, got, err, `{"volumes": [{"name": "tmp", "emptyDir": {"medium": "Memory"}}]}`)
}

func TestExceptWithinAnUnstructuredValue(t *testing.T) {
	d := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(`{"apiVersion": "example.com/v1", "kind": "App", "metadata": {"name": "web"}}`)))
	spec := d.Node().Field("spec")
	spec.Set(map[string]any{"replicas": int64(1), "size": "s", "gears": []any{map[string]any{"name": "a", "teeth": int64(1), "f": "x"}}})
	spec.Field("replicas").Set(int64(2))
	spec.Field("gears").Item("name", "a").Field("teeth").Set(int64(2))
	got, err := die.ReleaseApplyPatch(d, die.Except(spec.Field("replicas"), spec.Field("gears").Item("name", "a").Field("teeth")))
	// a list is sent whole, as nothing says it isn't atomic, with what's in it
	assertJSON(t, got, err, `{"apiVersion": "example.com/v1", "kind": "App", "metadata": {"name": "web"}, "spec": {"size": "s", "gears": [{"name": "a", "teeth": 2, "f": "x"}]}}`)
	got, err = die.ReleaseMergePatch(d, die.Except(spec.Field("replicas")))
	assertJSON(t, got, err, `{"spec": {"size": "s", "gears": [{"name": "a", "teeth": 2, "f": "x"}]}}`)
}
