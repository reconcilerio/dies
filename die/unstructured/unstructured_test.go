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
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

func assertJSON(t *testing.T, got []byte, err error, want string) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("invalid json %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("invalid expected json %s: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("json mismatch\n got: %s\nwant: %s", got, want)
	}
}

func assertPanicsWith(t *testing.T, want string, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		if r := recover(); r == nil || !strings.Contains(r.(error).Error(), want) {
			t.Errorf("expected a panic containing %q, got %v", want, r)
		}
	}()
	fn()
}

// the state of an object of a kind with no Go types, as read from a server
func server() *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	_ = json.Unmarshal([]byte(`{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web", "namespace": "default", "labels": {"team": "a"}},
		"spec": {
			"replicas": 3,
			"rollout": {"strategy": "canary"},
			"containers": [
				{"name": "app", "image": "app:1", "futureField": {"from": "a newer API"}},
				{"name": "proxy", "image": "proxy:1"}
			]
		}
	}`), &u.Object)
	return u
}

func TestUnstructuredDieTraversal(t *testing.T) {
	d := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieStamp(func(d *dieunstructured.ObjectMut) {
		d.Node().Field("metadata").Field("name").Set("web")
		spec := d.Node().Field("spec")
		// an explicit zero is intent, as on a typed die
		spec.Field("replicas").Set(0)
		spec.Field("containers").Item("name", "app").Field("image").Set("app:1")
		spec.Field("volumes").EmptyList()
	})

	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web"},
		"spec": {"replicas": 0, "containers": [{"name": "app", "image": "app:1"}], "volumes": []}
	}`)
	app := d.Node().Field("spec").Field("containers").Item("name", "app")
	if app.Field("image").Get() != "app:1" || dieunstructured.MustGetAs[int32](d.Node().Field("spec").Field("replicas")) != 0 {
		t.Errorf("image %v, replicas %v", app.Field("image").Get(), d.Node().Field("spec").Field("replicas").Get())
	}
	// reads create nothing
	if d.Node().Field("spec").Field("nothing").Has() || d.Node().Field("spec").Keys()[0] != "containers" {
		t.Errorf("keys %v", d.Node().Field("spec").Keys())
	}

}

func TestUnstructuredDieIsAnObject(t *testing.T) {
	stamped := dieunstructured.Blank.DieStamp(func(d *dieunstructured.ObjectMut) { dietesting.NoError(t, die.FeedUnstructured(d, server())) })
	var obj runtime.Object = stamped
	if gvk := obj.GetObjectKind().GroupVersionKind(); gvk != (schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Workload"}) {
		t.Errorf("gvk %v", gvk)
	}
	d := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedUnstructured(d, server()))
	accessor, err := meta.Accessor(d)
	if err != nil {
		t.Fatal(err)
	}
	if accessor.GetName() != "web" || accessor.GetLabels()["team"] != "a" {
		t.Errorf("name %q, labels %v", accessor.GetName(), accessor.GetLabels())
	}
	accessor.SetAnnotations(map[string]string{"note": "hi"})
	if got := d.Node().Field("metadata").Field("annotations").Field("note").Get(); got != "hi" {
		t.Errorf("annotation %v", got)
	}
}

// Fed from a server, only what is written is intent, and everything else,
// known or not, is kept.
func TestUnstructuredDiePatches(t *testing.T) {
	stamped := dieunstructured.Blank.DieStamp(func(d *dieunstructured.ObjectMut) { dietesting.NoError(t, die.FeedUnstructured(d, server())) })
	d := stamped.DieStamp(func(d *dieunstructured.ObjectMut) {
		app := d.Node().Field("spec").Field("containers").Item("name", "app")
		app.Field("env").Item("name", "MODE").Field("value").Set("full")
		d.Node().Field("metadata").Field("labels").Field("team").Clear()
	})

	// an object's field is a map entry to an unstructured die, which an apply
	// can't remove: it's left out. A list is atomic, as nothing says it isn't,
	// so it's sent whole
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web", "namespace": "default"},
		"spec": {"containers": [
			{"name": "app", "image": "app:1", "futureField": {"from": "a newer API"}, "env": [{"name": "MODE", "value": "full"}]},
			{"name": "proxy", "image": "proxy:1"}
		]}
	}`)
	got, err = die.ReleaseMergePatch(d)
	assertJSON(t, got, err, `{
		"metadata": {"labels": {"team": null}},
		"spec": {"containers": [
			{"name": "app", "image": "app:1", "futureField": {"from": "a newer API"}, "env": [{"name": "MODE", "value": "full"}]},
			{"name": "proxy", "image": "proxy:1"}
		]}
	}`)
	u := die.MustReleaseUnstructured(d)
	if strategy, _, _ := unstructured.NestedString(u.Object, "spec", "rollout", "strategy"); strategy != "canary" {
		t.Errorf("unknown fields lost: %v", u.Object["spec"])
	}
	// a released object is an ordinary unstructured object
	_ = u.DeepCopy()
}

func TestUnstructuredDieKeysMustBeUnique(t *testing.T) {
	u := server()
	containers, _, _ := unstructured.NestedSlice(u.Object, "spec", "containers")
	_ = unstructured.SetNestedSlice(u.Object, append(containers, map[string]any{"name": "app"}), "spec", "containers")
	d := dieunstructured.Blank.DieStamp(func(d *dieunstructured.ObjectMut) { dietesting.NoError(t, die.FeedUnstructured(d, u)) })
	assertPanicsWith(t, "more than once", func() {
		d.Node().Field("spec").Field("containers").Item("name", "app").Get()
	})
}

func TestUnstructuredDieLists(t *testing.T) {
	list := dieunstructured.BlankFor("acme.dev/v1", "WorkloadList").DieStamp(func(d *dieunstructured.ObjectMut) {
		d.Node().Field("items").Set([]any{
			map[string]any{"apiVersion": "acme.dev/v1", "kind": "Workload", "metadata": map[string]any{"name": "a"}},
			map[string]any{"apiVersion": "acme.dev/v1", "kind": "Workload", "metadata": map[string]any{"name": "b"}},
		})
	})
	if !list.IsList() {
		t.Fatal("expected a list")
	}
	names := func(d *dieunstructured.Object) []string {
		var names []string
		_ = d.EachListItemWithAlloc(func(obj runtime.Object) error {
			names = append(names, obj.(*dieunstructured.ObjectMut).GetName())
			return nil
		})
		return names
	}

	// items are presented by the list, so a change to one changes the list
	list = list.DieStamp(func(d *dieunstructured.ObjectMut) {
		err := meta.EachListItem(d, func(obj runtime.Object) error {
			item := obj.(*dieunstructured.ObjectMut)
			item.SetName(item.GetName() + "-changed")
			item.Node().Field("spec").Field("replicas").Set(2)
			die.StampValue(item, func(m *map[string]any) {
				(*m)["stamped"] = true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	if got := names(list); !reflect.DeepEqual(got, []string{"a-changed", "b-changed"}) {
		t.Errorf("names %v", got)
	}
	if got := list.Node().Field("items").Get().([]any)[1].(map[string]any)["spec"]; !reflect.DeepEqual(got, map[string]any{"replicas": int64(2)}) {
		t.Errorf("spec %v", got)
	}
	if got := list.Node().Field("items").Get().([]any)[0].(map[string]any)["stamped"]; got != true {
		t.Errorf("stamped %v", got)
	}

	// the items of an immutable list are immutable
	_ = list.EachListItem(func(obj runtime.Object) error {
		item := obj.(*dieunstructured.Object)
		if !strings.HasSuffix(item.GetName(), "-changed") {
			t.Errorf("name %q", item.GetName())
		}
		assertPanicsWith(t, "immutable", func() { item.SetName("x") })
		return nil
	})

	// allocated items are copies, so a change to one leaves the list as it was
	list = list.DieStamp(func(d *dieunstructured.ObjectMut) {
		_ = meta.EachListItemWithAlloc(d, func(obj runtime.Object) error {
			obj.(*dieunstructured.ObjectMut).SetName("copy")
			return nil
		})
	})
	if got := names(list); !reflect.DeepEqual(got, []string{"a-changed", "b-changed"}) {
		t.Errorf("names %v", got)
	}

	// a copy of an item is unlinked from the list
	list = list.DieStamp(func(d *dieunstructured.ObjectMut) {
		_ = d.EachListItem(func(obj runtime.Object) error {
			die.DeepCopy(obj.(*dieunstructured.ObjectMut)).SetName("copy")
			return nil
		})
	})
	if got := names(list); !reflect.DeepEqual(got, []string{"a-changed", "b-changed"}) {
		t.Errorf("names %v", got)
	}

	object := dieunstructured.Blank.DieStamp(func(d *dieunstructured.ObjectMut) { dietesting.NoError(t, die.FeedUnstructured(d, server())) })
	if object.IsList() {
		t.Error("an object is not a list")
	}
	if err := object.EachListItem(func(runtime.Object) error { return nil }); err == nil || !strings.Contains(err.Error(), "not a list") {
		t.Errorf("error %v", err)
	}
	bad := dieunstructured.BlankFor("acme.dev/v1", "WorkloadList").DieStamp(func(d *dieunstructured.ObjectMut) {
		d.Node().Field("items").Set([]any{"not an object"})
	})
	if err := bad.EachListItem(func(runtime.Object) error { return nil }); err == nil || !strings.Contains(err.Error(), "not an object") {
		t.Errorf("error %v", err)
	}
}

func TestUnstructuredDieIndex(t *testing.T) {
	stamped := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieStamp(func(d *dieunstructured.ObjectMut) {
		d.Node().Field("spec").Field("args").Set([]any{"serve", "--port", "8080"})
		d.Node().Field("spec").Field("rules").Set([]any{
			map[string]any{"hosts": []any{"a.dev"}},
			map[string]any{"hosts": []any{"b.dev"}},
		})
	})
	d := die.Tare(stamped)

	args := d.Node().Field("spec").Field("args")
	if got := args.Index(1).Get(); got != "--port" {
		t.Errorf("arg %v", got)
	}
	if args.Index(3).Has() || args.Index(3).Get() != nil {
		t.Error("expected no element past the end")
	}
	if got := d.Node().Field("spec").Field("rules").Index(1).Field("hosts").Index(0).Get(); got != "b.dev" {
		t.Errorf("host %v", got)
	}

	stamped2 := d.DieStamp(func(d *dieunstructured.ObjectMut) {
		d.Node().Field("spec").Field("args").Index(2).Set("9090")
		d.Node().Field("spec").Field("rules").Index(0).Field("hosts").Index(0).Set("c.dev")
		d.Node().Field("spec").Field("rules").Index(1).Field("paths").Set([]any{"/"})
		d.Node().Field("spec").Field("args").Index(0).Clear()
		// past the end of the list, a mistake in the code, as a list's Remove is
		assertPanicsWith(t, "the list has 2 elements", func() { d.Node().Field("spec").Field("args").Index(5).Set("x") })
	})
	d = stamped2

	// a write through an index sets the whole list
	got, err := die.ReleaseMergePatch(d)
	assertJSON(t, got, err, `{"spec": {
		"args": ["--port", "9090"],
		"rules": [{"hosts": ["c.dev"]}, {"hosts": ["b.dev"], "paths": ["/"]}]
	}}`)

	// an index sees what was written by key, and the reverse
	stamped3 := dieunstructured.Blank.DieStamp(func(d *dieunstructured.ObjectMut) { dietesting.NoError(t, die.FeedUnstructured(d, server())) })
	keyed := stamped3.DieStamp(func(d *dieunstructured.ObjectMut) {
		containers := d.Node().Field("spec").Field("containers")
		containers.Item("name", "proxy").Field("image").Set("proxy:2")
		if got := containers.Index(1).Field("image").Get(); got != "proxy:2" {
			t.Errorf("image %v", got)
		}
		containers.Index(0).Field("image").Set("app:2")
		if got := containers.Item("name", "app").Field("image").Get(); got != "app:2" {
			t.Errorf("image %v", got)
		}
	})
	if got := keyed.Node().Field("spec").Field("containers").Index(1).Field("image").Get(); got != "proxy:2" {
		t.Errorf("image %v", got)
	}
}

func TestUnstructuredNodeType(t *testing.T) {
	d := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieStamp(func(d *dieunstructured.ObjectMut) {
		spec := d.Node().Field("spec")
		spec.Field("args").Set([]string{"serve"})
		spec.Field("replicas").Set(3)
		spec.Field("ratio").Set(0.5)
		spec.Field("paused").Set(false)
		spec.Field("cleared").Clear()
	})
	spec := d.Node().Field("spec")
	for node, want := range map[*dieunstructured.Node]dieunstructured.Type{
		spec:                        dieunstructured.TypeObject,
		spec.Field("args"):          dieunstructured.TypeList,
		spec.Field("args").Index(0): dieunstructured.TypeString,
		spec.Field("replicas"):      dieunstructured.TypeInt,
		spec.Field("ratio"):         dieunstructured.TypeFloat,
		spec.Field("paused"):        dieunstructured.TypeBool,
		spec.Field("cleared"):       dieunstructured.TypeAbsent,
		spec.Field("missing"):       dieunstructured.TypeAbsent,
		spec.Field("args").Index(1): dieunstructured.TypeAbsent,
	} {
		if got := node.Type(); got != want {
			t.Errorf("%s is %s, want %s", node.DiePath(), got, want)
		}
	}
}

func TestUnstructuredListDie(t *testing.T) {
	workload := func(name string) *dieunstructured.ObjectMut {
		stamped := dieunstructured.BlankFor("acme.dev/v1", "Workload").DieStamp(func(d *dieunstructured.ObjectMut) {
			d.Node().Field("metadata").Field("name").Set(name)
		})
		return stamped.DieMutable()
	}
	list := dieunstructured.NewList("acme.dev/v1", "WorkloadList", workload("a"), workload("b"))

	var _ metav1.ListInterface = list
	if !list.IsList() || len(list.Items) != 2 || list.Items[1].GetName() != "b" {
		t.Fatalf("items %v", list.Items)
	}
	if got := list.GetObjectKind().GroupVersionKind().Kind; got != "WorkloadList" {
		t.Errorf("kind %q", got)
	}
	list.SetResourceVersion("42")
	list.SetContinue("next")
	for _, item := range list.Items {
		item.SetLabels(map[string]string{"seen": "true"})
	}

	// apimachinery reads it as an unstructured list, and by its items
	var labeled []string
	for _, each := range []func(runtime.Object, func(runtime.Object) error) error{meta.EachListItem, meta.EachListItemWithAlloc} {
		labeled = nil
		_ = each(list, func(obj runtime.Object) error {
			o, _ := meta.Accessor(obj)
			labeled = append(labeled, o.GetName()+"="+o.GetLabels()["seen"])
			return nil
		})
		if !reflect.DeepEqual(labeled, []string{"a=true", "b=true"}) {
			t.Errorf("labeled %v", labeled)
		}
	}
	if objs, err := meta.ExtractList(list); err != nil || len(objs) != 2 {
		t.Errorf("extracted %v, %v", objs, err)
	}

	// round trips through an unstructured list
	u := list.UnstructuredList()
	if len(u.Items) != 2 || u.Items[0].GetLabels()["seen"] != "true" || u.GetResourceVersion() != "42" || u.GetContinue() != "next" {
		t.Errorf("released %v", u.UnstructuredContent())
	}
	back := dieunstructured.MustListFrom(u)
	if back.Kind != "WorkloadList" || back.GetResourceVersion() != "42" || back.Items[0].GetName() != "a" {
		t.Errorf("fed %v", back.UnstructuredContent())
	}
	// copies are independent
	copied := list.DeepCopy()
	copied.Items[0].SetName("copy")
	if list.Items[0].GetName() != "a" {
		t.Errorf("name %q", list.Items[0].GetName())
	}
}

func TestUnstructuredDieToList(t *testing.T) {
	stamped := dieunstructured.Blank.DieStamp(func(d *dieunstructured.ObjectMut) { dietesting.NoError(t, die.FeedUnstructured(d, server())) })
	if _, ok := stamped.ToList(); ok {
		t.Error("an object is not a list")
	}

	d := dieunstructured.BlankFor("acme.dev/v1", "WorkloadList").DieStamp(func(d *dieunstructured.ObjectMut) {
		d.Node().Field("metadata").Field("resourceVersion").Set("7")
		d.Node().Field("items").Set([]any{map[string]any{"metadata": map[string]any{"name": "a"}}})
	})
	list, ok := d.ToList()
	if !ok {
		t.Fatal("expected a list")
	}
	if list.Kind != "WorkloadList" || list.GetResourceVersion() != "7" || list.Items[0].GetName() != "a" {
		t.Errorf("list %v", list.UnstructuredContent())
	}
	// the list is a copy, with mutable items
	list.Items[0].SetName("b")
	if got := d.Node().Field("items").Index(0).Field("metadata").Field("name").Get(); got != "a" {
		t.Errorf("name %v", got)
	}
}

// Clients decode into an unstructured die with UnmarshalJSON, which holds
// numbers as unstructured objects do.
func TestUnmarshalJSONNumbers(t *testing.T) {
	d := dieunstructured.Blank.DieMutable()
	if err := json.Unmarshal([]byte(`{"spec": {"replicas": 3, "ratio": 0.5}}`), d); err != nil {
		t.Fatal(err)
	}
	spec := d.Node().Field("spec")
	if got := spec.Field("replicas").Get(); got != int64(3) {
		t.Errorf("replicas %v (%T)", got, got)
	}
	if got := spec.Field("ratio").Get(); got != 0.5 {
		t.Errorf("ratio %v (%T)", got, got)
	}
}

// An unstructured die's content has no schema, so it is traversed as reflect
// traverses values: a read below a value of another kind reads as absent,
// and a write that would step into one panics, without changing the die.
// Type and Len say what a node holds, so careful code never panics.
func TestUnstructuredTraversalByKind(t *testing.T) {
	d := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(`{"spec": {"name": "web", "args": ["a"], "ports": [{"name": "http"}, {"name": "http"}]}}`)))
	spec := d.Node().Field("spec")

	if got := spec.Field("name").Field("deeper"); got.Get() != nil || got.Has() || got.Type() != dieunstructured.TypeAbsent {
		t.Errorf("a field of a string reads %v", got.Get())
	}
	if got := spec.Field("args").Field("x").Get(); got != nil {
		t.Errorf("a field of a list reads %v", got)
	}
	if got := spec.Field("name").Index(0).Get(); got != nil {
		t.Errorf("an element of a string reads %v", got)
	}
	if got := spec.Field("args").Index(5).Get(); got != nil {
		t.Errorf("an element past the end reads %v", got)
	}

	before := string(die.MustReleaseJSON(d))
	assertPanicsWith(t, "is a string", func() { spec.Field("name").Field("deeper").Set("v") })
	assertPanicsWith(t, "is a list", func() { spec.Field("args").Field("x").Set("v") })
	assertPanicsWith(t, "the list has", func() { spec.Field("args").Index(5).Set("v") })
	if after := string(die.MustReleaseJSON(d)); after != before {
		t.Errorf("a refused write changed the die:\n%s\n%s", before, after)
	}
	// so the die is still whole
	if spec.Field("name").Type() != dieunstructured.TypeString || spec.Field("args").Len() != 1 {
		t.Errorf("spec %v", spec.Get())
	}

	// a key with no schema to refuse it is ambiguous where it's used; a
	// filter finds every element with it
	assertPanicsWith(t, "more than once", func() { spec.Field("ports").Item("name", "http").Get() })
	if got := spec.Field("ports").MustFind(`[?(@.name=="http")]`); len(got) != 2 {
		t.Errorf("found %d elements", len(got))
	}
}

// A value that isn't there is of the kind the first write within it makes it,
// an object of a field or a list of an element, so a write of the other kind
// panics, as within a value that is, and Writable says so.
func TestUnstructuredTraversalOfMissing(t *testing.T) {
	type node = *dieunstructured.NodeMut
	for name, tt := range map[string]struct {
		first, second func(a node) node
		clear         bool
		want          string
	}{
		"a field, then a field":            {func(a node) node { return a.Field("b") }, func(a node) node { return a.Field("c") }, false, ""},
		"a field, then an element":         {func(a node) node { return a.Field("b") }, func(a node) node { return a.Item("name", "x").Field("v") }, false, "die: .a is an object, which [name=x] can't step into"},
		"an element, then a field":         {func(a node) node { return a.Item("name", "x").Field("v") }, func(a node) node { return a.Field("b") }, false, "die: .a is a list, which .b can't step into"},
		"within a string written":          {func(a node) node { return a.Field("b") }, func(a node) node { return a.Field("b").Field("c") }, false, "die: .a.b is a string, which .c can't step into"},
		"within an element's list":         {func(a node) node { return a.Item("name", "x").Field("v") }, func(a node) node { return a.Index(0).Field("v").Field("w") }, false, "die: .v is a string, which .w can't step into"},
		"an element of an element":         {func(a node) node { return a }, func(a node) node { return a.Item("name", "x").Item("name", "y") }, true, "die: .a[name=x] is an object, which [name=y] can't step into"},
		"an element of one removed":        {func(a node) node { return a.Item("name", "x") }, func(a node) node { return a.Item("name", "x").Item("name", "y") }, true, "die: .a[name=x] is an object, which [name=y] can't step into"},
		"an element removed, then a field": {func(a node) node { return a.Item("name", "x") }, func(a node) node { return a.Field("b") }, true, ""},
		"a value removed, then an element": {func(a node) node { return a }, func(a node) node { return a.Item("name", "x").Field("v") }, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			d := dieunstructured.Blank.DieMutable()
			a := d.Node().Field("a")
			if first := tt.first(a); tt.clear {
				first.Clear()
			} else {
				first.Set("1")
			}
			before, n := string(die.MustReleaseJSON(d)), tt.second(a)
			err := n.Writable()
			if tt.want == "" {
				dietesting.NoError(t, err)
				n.Set("2")
				if got := n.Get(); got != "2" {
					t.Errorf("wrote 2, read %v, of %s", got, die.MustReleaseJSON(d))
				}
				return
			}
			if err == nil || err.Error() != tt.want {
				t.Errorf("Writable returned %v, want %s", err, tt.want)
			}
			assertPanicsWith(t, tt.want, func() { n.Set("2") })
			if after := string(die.MustReleaseJSON(d)); after != before {
				t.Errorf("a refused write changed the die:\n%s\n%s", before, after)
			}
		})
	}
}

// An element by its index is as the writes by its key left it.
func TestUnstructuredWritableOfIndexAfterKey(t *testing.T) {
	d := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(`{"a": [{"name": "x", "b": {"c": 1}}]}`)))
	a := d.Node().Field("a")
	a.Item("name", "x").Field("b").Clear()
	n := a.Index(0).Field("b").Item("name", "y").Field("v")
	dietesting.NoError(t, n.Writable())
	n.Set("2")
	if got, want := string(die.MustReleaseJSON(d)), `{"a":[{"b":[{"name":"y","v":"2"}],"name":"x"}]}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Writable says, without writing, whether a write at a node would panic,
// with the error it would panic with.
func TestUnstructuredNodeWritable(t *testing.T) {
	type spec = *dieunstructured.NodeMut
	for name, tt := range map[string]struct {
		at   func(spec) spec
		want string
	}{
		"a field":                        {func(s spec) spec { return s.Field("name") }, ""},
		"an absent field":                {func(s spec) spec { return s.Field("replicas") }, ""},
		"within an absent field":         {func(s spec) spec { return s.Field("template").Field("spec") }, ""},
		"an element":                     {func(s spec) spec { return s.Field("args").Index(0) }, ""},
		"within an element":              {func(s spec) spec { return s.Field("rules").Index(0).Field("hosts").Index(0) }, ""},
		"an element of an absent list":   {func(s spec) spec { return s.Field("volumes").Item("name", "data") }, ""},
		"a field of a string":            {func(s spec) spec { return s.Field("name").Field("deeper") }, "is a string"},
		"a field of a list":              {func(s spec) spec { return s.Field("args").Field("x") }, "is a list"},
		"an element past the end":        {func(s spec) spec { return s.Field("args").Index(5) }, "the list has 1 elements"},
		"an index of an absent list":     {func(s spec) spec { return s.Field("volumes").Index(0) }, "the list has 0 elements"},
		"past the end within an element": {func(s spec) spec { return s.Field("rules").Index(0).Field("hosts").Index(3) }, "the list has 1 elements"},
		"an ambiguous key":               {func(s spec) spec { return s.Field("ports").Item("name", "http").Field("port") }, "more than once"},
	} {
		d := dieunstructured.Blank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(`{"spec": {"name": "web", "args": ["a"], "ports": [{"name": "http"}, {"name": "http"}], "rules": [{"hosts": ["a.dev"]}]}}`)))
		n := tt.at(d.Node().Field("spec"))
		before := string(die.MustReleaseJSON(d))
		err := n.Writable()
		if after := string(die.MustReleaseJSON(d)); after != before {
			t.Errorf("%s: Writable wrote:\n%s\n%s", name, before, after)
		}
		switch {
		case tt.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
			t.Errorf("%s: %v, want %q", name, err, tt.want)
		case tt.want != "":
			// a write there panics with it
			assertPanicsWith(t, tt.want, func() { n.Set("v") })
		default:
			if name == "an element of an absent list" {
				// which is found by its key, so it's an object
				assertPanicsWith(t, "is found by its key, so it must be an object, not a string", func() { n.Set("v") })
				n.Set(map[string]any{"emptyDir": map[string]any{}})
				continue
			}
			n.Set("v")
		}
	}
}
