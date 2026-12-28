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
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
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
	stamped := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
		d.Metadata().Namespace().Set("default")
		d.Metadata().Name().Set("web")
		d.Metadata().Labels().Set("tier", "web")
		d.Spec().Replicas().Set(0)
		d.Spec().Paused().Set(false)
		d.Spec().MinReadySeconds().Clear()
		d.Spec().Selector().MatchLabels().Set("app", "web")
		d.Spec().Template().Spec().Tolerations().Empty()
		d.Spec().Template().Spec().Containers().At("app").DieStamp(func(c *diecorev1.ContainerDieElemMut) {
			c.Image().Set("app:1")
			c.Args().SetValue([]string{"--verbose"}...)
			c.Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: 8080}).Name().Set("http")
			c.Env().At("COLOR").ValueFrom().ConfigMapKeyRef().Key().Set("color")
		})
	})
	return stamped

}

func TestDieFeedApplyPatchRoundTrips(t *testing.T) {
	want, err := die.ReleaseApplyPatch(applied(t))
	if err != nil {
		t.Fatal(err)
	}
	fed := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) { dietesting.NoError(t, die.FeedApplyPatch(d, want)) })
	got, err := die.ReleaseApplyPatch(fed)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, want)
	if !reflect.DeepEqual(*die.Release(fed), *die.Release(applied(t))) {
		t.Errorf("fed value %+v", *die.Release(fed))
	}
}

// An apply patch is intent over the value, which is kept, and replaces the
// die's intent.
func TestDieFeedApplyPatchOverAValue(t *testing.T) {
	stamped := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
		dietesting.NoError(t, die.FeedUnstructured(d, unstructuredDeployment()))
	})
	server := stamped.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
		d.Spec().Paused().Set(true)
	})
	fed := server.DieMutable()
	dietesting.NoError(t, die.FeedApplyPatch(fed, []byte(`{
		"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": {"name": "web", "namespace": "default"},
		"spec": {"replicas": 5, "minReadySeconds": null, "futureField": "ignored"}
	}`)))
	if fed.Spec().Replicas().Get() != 5 || fed.Spec().Template().Spec().Containers().At("app").Image().Get() != "app:1" {
		t.Errorf("fed %+v", die.Release(fed).Spec)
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
	stamped := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
		dietesting.NoError(t, die.FeedUnstructured(d, unstructuredDeployment()))
	})
	stamped2 := stamped.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
		d.Metadata().Labels().Set("canary", "true")
		d.Spec().MinReadySeconds().Set(5)
	})
	current := die.Tare(stamped2)

	update := current.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
		d.Spec().Replicas().Set(0)
		d.Spec().MinReadySeconds().Clear()
		d.Metadata().Labels().Remove("canary")
		d.Metadata().Labels().Set("tier", "web")
		d.Spec().Template().Spec().Containers().At("app").Image().Set("app:2")
		d.Spec().Template().Spec().Containers().At("sidecar").Image().Set("sidecar:1")
	})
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
	if !reflect.DeepEqual(*die.Release(fed), *die.Release(update)) {
		t.Errorf("fed:\n%+v\nupdate:\n%+v", *die.Release(fed), *die.Release(update))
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
	_ = die.FeedMergePatch(dieappsv1.DeploymentDieBlank.DieMutable().Spec(), []byte(`{}`))
}

// aPod is a die of a pod's JSON, as a server sent it.
func aPod(t *testing.T, data string) *diecorev1.PodDieMut {
	t.Helper()
	d := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(data)))
	return d
}

// A merge patch replaces a list whole, so it has what the die knows of the
// list's elements only from the wire: fields their type doesn't have, and
// which zero values are present.
func TestMergePatchOfAListKeepsWhatItsTypeHasNot(t *testing.T) {
	d := aPod(t, `{"spec":{"containers":[
		{"name":"app","image":"app:1","future":1,"env":[{"name":"E","value":"","future":2}]},
		{"name":"sidecar","stdin":false,"resources":{},"future":{"a":3}}
	]}}`)
	d.Spec().Containers().At("app").Image().Set("app:2")
	sameJSON(t, die.MustReleaseMergePatch(d), []byte(`{"spec":{"containers":[
		{"name":"app","image":"app:2","future":1,"env":[{"name":"E","value":"","future":2}]},
		{"name":"sidecar","stdin":false,"resources":{},"future":{"a":3}}
	]}}`))
}

// A value the base doesn't have is a change, however empty, and one that the
// base has isn't.
func TestMergePatchSendsEmptyValues(t *testing.T) {
	write := func(d *diecorev1.PodDieMut) {
		d.Spec().HostNetwork().Set(false)
		d.Spec().Priority().Set(0)
		d.Spec().Tolerations().Empty()
		die.Feed(d.Spec().SecurityContext(), &corev1.PodSecurityContext{})
	}
	const empty = `{"spec":{"hostNetwork":false,"priority":0,"tolerations":[],"securityContext":{}}}`
	absent, present := aPod(t, `{"spec":{}}`), aPod(t, empty)
	write(absent)
	write(present)
	sameJSON(t, die.MustReleaseMergePatch(absent), []byte(empty))
	sameJSON(t, die.MustReleaseMergePatch(present), []byte(`{}`))

	u := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(u, []byte(`{"spec":{}}`)))
	u.Node().Field("spec").Field("object").EmptyObject()
	u.Node().Field("spec").Field("list").EmptyList()
	u.Node().Field("spec").Field("off").Set(false)
	sameJSON(t, die.MustReleaseMergePatch(u), []byte(`{"spec":{"object":{},"list":[],"off":false}}`))
}

// An empty object of a patch, or of an apply configuration, is there: it is one
// where the value has none, and is sent back, and it keeps what the value has.
func TestFeedPatchesOfEmptyObjects(t *testing.T) {
	const (
		patch = `{"spec":{"securityContext":{},"volumes":[{"name":"tmp","emptyDir":{}}]}}`
		full  = `{"spec":{"securityContext":{"runAsUser":1},"volumes":[{"name":"tmp","emptyDir":{"medium":"Memory"}}]}}`
		id    = `{"apiVersion":"v1","kind":"Pod",`
	)
	for _, c := range []struct {
		name    string
		feed    func(d die.MutableDie) error
		release func(d die.Die) []byte
		// what is released over nothing and over a value, and the value then
		overNone, overFull, value string
	}{
		{"apply", func(d die.MutableDie) error { return die.FeedApplyPatch(d, []byte(patch)) }, func(d die.Die) []byte { return die.MustReleaseApplyPatch(d) }, id + patch[1:], id + patch[1:], full},
		{"apply configuration", func(d die.MutableDie) error { return die.FeedApplyConfiguration(d, json.RawMessage(patch)) }, func(d die.Die) []byte { return die.MustReleaseApplyPatch(d) }, id + patch[1:], id + patch[1:], full},
		// a merge patch replaces a list, so its volume is of the patch
		{"merge", func(d die.MutableDie) error { return die.FeedMergePatch(d, []byte(patch)) }, func(d die.Die) []byte { return die.MustReleaseMergePatch(d) },
			patch, `{"spec":{"volumes":[{"name":"tmp","emptyDir":{}}]}}`, `{"spec":{"securityContext":{"runAsUser":1},"volumes":[{"name":"tmp","emptyDir":{}}]}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			none, over := aPod(t, `{}`), aPod(t, full)
			dietesting.NoError(t, c.feed(none), c.feed(over))
			sameJSON(t, die.MustReleaseJSON(none), []byte(patch))
			sameJSON(t, c.release(none), []byte(c.overNone))
			sameJSON(t, die.MustReleaseJSON(over), []byte(c.value))
			sameJSON(t, c.release(over), []byte(c.overFull))
			if none.Spec().SecurityContext().RunAsUser().Has() || !die.Has(none.Spec().SecurityContext()) || !strings.Contains(die.Intent(none), "present .spec.securityContext") {
				t.Errorf("the security context isn't there, and empty: %s", die.Intent(none))
			}
			// it is as any value then
			tared := die.Tare(die.Immutable(none))
			sameJSON(t, die.MustReleaseJSON(tared), []byte(patch))
			none.Spec().SecurityContext().RunAsUser().Set(2)
			die.Clear(over.Spec().SecurityContext())
			if none.Spec().SecurityContext().RunAsUser().Get() != 2 || die.Has(over.Spec().SecurityContext()) {
				t.Errorf("written %s, cleared %s", die.MustReleaseJSON(none), die.MustReleaseJSON(over))
			}
		})
	}
}

// A merge patch merges into a map that the server's apply, and the die's
// writes, set whole.
func TestFeedMergePatchOfAnAtomicMap(t *testing.T) {
	for patch, want := range map[string]string{
		`{"spec":{"nodeSelector":{}}}`:                   `{"spec":{"nodeSelector":{"a":"1","b":"2"}}}`,
		`{"spec":{"nodeSelector":{"b":null,"c":"3"}}}`:   `{"spec":{"nodeSelector":{"a":"1","c":"3"}}}`,
		`{"spec":{"nodeSelector":null,"priority":null}}`: `{"spec":{}}`,
	} {
		d := aPod(t, `{"spec":{"nodeSelector":{"a":"1","b":"2"}}}`)
		dietesting.NoError(t, die.FeedMergePatch(d, []byte(patch)))
		sameJSON(t, die.MustReleaseJSON(d), []byte(want))
	}
}

// A merge patch of a list keeps the fields that its elements' type doesn't
// have, as the list replaces another.
func TestFeedMergePatchKeepsUnknownFieldsOfAList(t *testing.T) {
	const patch = `{"spec":{"containers":[{"name":"app","stdin":false,"future":1}]}}`
	d := aPod(t, `{"spec":{"containers":[{"name":"app","future":1}]}}`)
	dietesting.NoError(t, die.FeedMergePatch(d, []byte(patch)))
	sameJSON(t, die.MustReleaseMergePatch(d), []byte(patch))
}

// Patches fed to an unstructured die are of the kinds they have, whatever the
// die has there.
func TestFeedPatchesOfAnotherKind(t *testing.T) {
	feeds := map[string]func(d die.MutableDie, patch []byte) error{"apply": die.FeedApplyPatch, "merge": die.FeedMergePatch}
	for name, feed := range feeds {
		for _, c := range []struct{ base, patch, want string }{
			{`{"spec":{"args":["a"]}}`, `{"spec":{"args":[]}}`, `{"spec":{"args":[]}}`},
			{`{"spec":{"a":1}}`, `{"spec":{}}`, `{"spec":{"a":1}}`},
			{`{"spec":"on"}`, `{"spec":{"a":1}}`, `{"spec":{"a":1}}`},
			{`{"spec":"on"}`, `{"spec":{}}`, `{"spec":{}}`},
			{`{"spec":{"a":1}}`, `{"spec":"on"}`, `{"spec":"on"}`},
		} {
			d := dieunstructured.Blank.DieMutable()
			dietesting.NoError(t, die.FeedJSON(d, []byte(c.base)), feed(d, []byte(c.patch)))
			t.Run(name+" "+c.patch+" over "+c.base, func(t *testing.T) { sameJSON(t, die.MustReleaseJSON(d), []byte(c.want)) })
			if name == "apply" {
				sameJSON(t, die.MustReleaseApplyPatch(d), []byte(c.patch))
			}
		}
	}
}
