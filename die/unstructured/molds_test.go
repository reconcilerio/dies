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
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/base"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// thingSchema is a group version's OpenAPI v3 document, as a server publishes
// it, with a kind whose fields merge in each of the ways a server merges.
const thingSchema = `{"components": {"schemas": {
	"dev.acme.v1.Thing": {
		"type": "object",
		"x-kubernetes-group-version-kind": [{"group": "acme.dev", "version": "v1", "kind": "Thing"}],
		"properties": {
			"apiVersion": {"type": "string"},
			"kind": {"type": "string"},
			"metadata": {"allOf": [{"$ref": "#/components/schemas/io.k8s.apimachinery.pkg.apis.meta.v1.ObjectMeta"}]},
			"spec": {
				"type": "object",
				"properties": {
					"ports": {
						"type": "array",
						"x-kubernetes-list-type": "map",
						"x-kubernetes-list-map-keys": ["name"],
						"items": {"type": "object", "properties": {"name": {"type": "string"}, "port": {"type": "integer"}}}
					},
					"args": {"type": "array", "items": {"type": "string"}},
					"ref": {"allOf": [{"$ref": "#/components/schemas/dev.acme.v1.Ref"}]},
					"granularRef": {"allOf": [{"$ref": "#/components/schemas/dev.acme.v1.Ref"}], "x-kubernetes-map-type": "granular"},
					"selector": {"type": "object", "additionalProperties": {"type": "string"}},
					"minReady": {"type": "integer", "nullable": true},
					"count": {"type": "integer"},
					"template": {"type": "object", "x-kubernetes-preserve-unknown-fields": true}
				}
			}
		}
	},
	"dev.acme.v1.Ref": {
		"type": "object",
		"x-kubernetes-map-type": "atomic",
		"properties": {"name": {"type": "string"}, "key": {"type": "string"}}
	},
	"io.k8s.apimachinery.pkg.apis.meta.v1.ObjectMeta": {
		"type": "object",
		"properties": {
			"name": {"type": "string"},
			"namespace": {"type": "string"},
			"labels": {"type": "object", "additionalProperties": {"type": "string"}}
		}
	}
}}}`

// fakeSpecs are documents of group versions, counting the reads of their
// revisions.
type fakeSpecs struct {
	docs  map[schema.GroupVersion]string
	calls int
}

func (f *fakeSpecs) Revisions() (map[schema.GroupVersion]string, error) {
	f.calls++
	out := map[schema.GroupVersion]string{}
	for gv := range f.docs {
		out[gv] = "1"
	}
	return out, nil
}

func (f *fakeSpecs) Spec(gv schema.GroupVersion) ([]byte, error) { return []byte(f.docs[gv]), nil }

var acmeV1 = schema.GroupVersion{Group: "acme.dev", Version: "v1"}

var thingGVK = schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Thing"}

func thingMolds() *dieunstructured.Molds {
	return dieunstructured.NewMolds(&fakeSpecs{docs: map[schema.GroupVersion]string{acmeV1: thingSchema}})
}

// a thing as the server has it
func serverThing(t *testing.T, d *dieunstructured.Object) *dieunstructured.Object {
	t.Helper()
	m := d.DieMutable()
	dietesting.NoError(t, die.FeedJSON(m, []byte(`{
		"apiVersion": "acme.dev/v1", "kind": "Thing",
		"metadata": {"name": "web", "namespace": "default", "labels": {"team": "a"}},
		"spec": {
			"ports": [{"name": "http", "port": 80}],
			"args": ["a", "x"],
			"ref": {"name": "settings", "key": "color"},
			"granularRef": {"name": "settings", "key": "color"},
			"selector": {"app": "web"},
			"minReady": 5,
			"template": {"spec": {"replicas": 1}}
		}
	}`)))
	return die.Immutable(m)
}

// With the server's schema, an unstructured die's apply follows the schema as
// a typed die's follows its type.
func TestMoldsApplyPatches(t *testing.T) {
	blank, err := thingMolds().Blank(thingGVK)
	if err != nil {
		t.Fatal(err)
	}
	d := serverThing(t, blank).DieStamp(func(d *dieunstructured.ObjectMut) {
		spec := d.Node().Field("spec")
		// an object's nullable field: null; a custom resource's validation
		// rejects null for another, which is left out
		spec.Field("minReady").Clear()
		spec.Field("count").Clear()
		// a map entry: left out
		d.Node().Field("metadata").Field("labels").Field("team").Clear()
		spec.Field("selector").Field("app").Clear()
		// an atomic list: whole
		spec.Field("args").Index(1).Set("b")
		// an atomic struct: whole, a granular one: only what changed
		spec.Field("ref").Field("key").Set("colour")
		spec.Field("granularRef").Field("key").Set("colour")
		// a list map: by key
		spec.Field("ports").Item("name", "metrics").Field("port").Set(int64(9090))
		// below preserve-unknown-fields, as without a schema: a map
		spec.Field("template").Field("spec").Field("replicas").Clear()
	})
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "acme.dev/v1", "kind": "Thing",
		"metadata": {"name": "web", "namespace": "default"},
		"spec": {
			"minReady": null,
			"args": ["a", "b"],
			"ref": {"name": "settings", "key": "colour"},
			"granularRef": {"key": "colour"},
			"ports": [{"name": "metrics", "port": 9090}]
		}
	}`)

	// without a schema, the same intent is guessed at: the field is a map
	// entry, left out, and so is every other removal; the atomic list is sent
	// as the element written, and the atomic struct as the field written
	plain := serverThing(t, dieunstructured.Blank).DieStamp(func(d *dieunstructured.ObjectMut) {
		spec := d.Node().Field("spec")
		spec.Field("minReady").Clear()
		spec.Field("ref").Field("key").Set("colour")
	})
	got, err = die.ReleaseApplyPatch(plain)
	assertJSON(t, got, err, `{
		"apiVersion": "acme.dev/v1", "kind": "Thing",
		"metadata": {"name": "web", "namespace": "default"},
		"spec": {"ref": {"key": "colour"}}
	}`)
}

// The schema is part of the die: feeding, copying and the client-shaped
// operations keep it.
func TestMoldsAreKept(t *testing.T) {
	molds := thingMolds()
	blank, err := molds.Blank(thingGVK)
	if err != nil {
		t.Fatal(err)
	}
	clearsAsNull := func(t *testing.T, d *dieunstructured.Object) {
		t.Helper()
		stamped := d.DieStamp(func(d *dieunstructured.ObjectMut) {
			d.Node().Field("spec").Field("minReady").Clear()
		})
		got, err := die.ReleaseApplyPatch(stamped)
		if err != nil || !strings.Contains(string(got), `"minReady":null`) {
			t.Errorf("apply %s, %v; want the schema's null", got, err)
		}
	}
	clearsAsNull(t, serverThing(t, blank))
	clearsAsNull(t, die.Immutable(serverThing(t, blank).DieMutable()))
	clearsAsNull(t, die.DeepCopy(serverThing(t, blank)))

	// a client zeroes the object it decodes into, holder and all
	read := blank.DieStamp(func(d *dieunstructured.ObjectMut) {
		*d = dieunstructured.ObjectMut{}
		dietesting.NoError(t, json.Unmarshal([]byte(`{"apiVersion": "acme.dev/v1", "kind": "Thing", "spec": {"minReady": 5}}`), d))
	})
	clearsAsNull(t, read)

	// For gives a die without one its kind's schema, such as a listed item
	listed := serverThing(t, dieunstructured.Blank)
	withSchema, err := molds.Cast(listed)
	if err != nil {
		t.Fatal(err)
	}
	clearsAsNull(t, withSchema)
}

// A server that converts a kind through Go types, as for built-in kinds and
// aggregated APIs, takes null as absent for any field, so a die of one sends
// null for any field cleared, as a typed die of one does. A CRD's validation
// rejects it, unless the field is nullable. Which a kind is shows in its
// definition's name: a Go package's, or the CRD's group, version and kind.
func TestMoldsGoTypedKinds(t *testing.T) {
	for _, c := range []struct {
		definition string
		null       bool
	}{
		{"io.k8s.api.acme.v1.Thing", true},
		{"io.example.thing-apiserver.pkg.apis.acme.v1.Thing", true},
		{"dev.acme.v1.Thing", false},
	} {
		t.Run(c.definition, func(t *testing.T) {
			doc := strings.ReplaceAll(thingSchema, "dev.acme.v1.Thing", c.definition)
			molds := dieunstructured.NewMolds(dieunstructured.StaticSpecs{acmeV1: []byte(doc)})
			blank, err := molds.Blank(thingGVK)
			if err != nil {
				t.Fatal(err)
			}
			stamped := serverThing(t, blank).DieStamp(func(d *dieunstructured.ObjectMut) {
				d.Node().Field("spec").Field("count").Clear()
			})
			got, err := die.ReleaseApplyPatch(stamped)
			if err != nil || strings.Contains(string(got), `"count":null`) != c.null {
				t.Errorf("apply %s, %v; want null %v", got, err, c.null)
			}
		})
	}
}

func TestMoldsErrors(t *testing.T) {
	api := &fakeSpecs{docs: map[schema.GroupVersion]string{acmeV1: thingSchema}}
	molds := dieunstructured.NewMolds(api)
	if _, err := molds.Blank(schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Other"}); err == nil || !strings.Contains(err.Error(), "no kind Other") {
		t.Errorf("err %v", err)
	}
	// a group version the server didn't serve when the paths were read is
	// looked for again, as for a CRD installed since
	if _, err := molds.Blank(schema.GroupVersionKind{Group: "new.dev", Version: "v1", Kind: "Thing"}); err == nil || !strings.Contains(err.Error(), "no OpenAPI schema for new.dev/v1") {
		t.Errorf("err %v", err)
	}
	api.docs[schema.GroupVersion{Group: "new.dev", Version: "v1"}] = strings.ReplaceAll(thingSchema, `"group": "acme.dev"`, `"group": "new.dev"`)
	if _, err := molds.Blank(schema.GroupVersionKind{Group: "new.dev", Version: "v1", Kind: "Thing"}); err != nil {
		t.Errorf("err %v", err)
	}
	// once at first, then once for each miss; a hit reads nothing
	if _, err := molds.Blank(thingGVK); err != nil {
		t.Errorf("err %v", err)
	}
	if api.calls != 3 {
		t.Errorf("revisions read %d times, want 3", api.calls)
	}
}

// Patches fed to an unstructured die follow its mold, and release again as
// the same patch; without a mold, lists are set whole.
func TestMoldsFeedPatches(t *testing.T) {
	blank, err := thingMolds().Blank(thingGVK)
	if err != nil {
		t.Fatal(err)
	}
	apply := []byte(`{
		"apiVersion": "acme.dev/v1", "kind": "Thing",
		"metadata": {"name": "web", "namespace": "default"},
		"spec": {
			"minReady": null,
			"args": ["a", "b"],
			"ref": {"name": "settings", "key": "colour"},
			"ports": [{"name": "metrics", "port": 9090}]
		}
	}`)
	fed := serverThing(t, blank).DieMutable()
	dietesting.NoError(t, die.FeedApplyPatch(fed, apply))
	got, err := die.ReleaseApplyPatch(fed)
	assertJSON(t, got, err, string(apply))
	// the list map's other elements are kept, as the element is found by key
	ports := fed.Node().Field("spec").Field("ports")
	if ports.Len() != 2 || ports.Item("name", "http").Field("port").Get() != int64(80) {
		t.Errorf("ports %v", ports.Get())
	}

	merge := []byte(`{"metadata": {"labels": {"team": null}}, "spec": {"minReady": 7, "ports": [{"name": "http", "port": 8080}]}}`)
	fed = serverThing(t, blank).DieMutable()
	dietesting.NoError(t, die.FeedMergePatch(fed, merge))
	got, err = die.ReleaseMergePatch(fed)
	assertJSON(t, got, err, string(merge))
	if fed.Node().Field("metadata").Field("labels").Field("team").Has() || fed.Node().Field("spec").Field("ports").Len() != 1 {
		t.Errorf("fed %v", fed.Node().Get())
	}

	// without a mold, the list map's element can't be found by key, so the
	// list is set whole
	plain := serverThing(t, dieunstructured.Blank).DieMutable()
	dietesting.NoError(t, die.FeedApplyPatch(plain, apply))
	if ports := plain.Node().Field("spec").Field("ports"); ports.Len() != 1 {
		t.Errorf("ports %v, want the list set whole", ports.Get())
	}
}

// Mistakes in navigating an unstructured die panic with a die's error, as
// reflect's do; expressions and kinds, which can come from elsewhere, return
// it, and their Must forms panic with it.
func TestUnstructuredErrors(t *testing.T) {
	d := serverThing(t, dieunstructured.Blank)
	panicsWithDieError(t, "a negative index", func() { d.Node().Field("spec").Field("args").Index(-1) })
	panicsWithDieError(t, "Item with an odd number of arguments", func() { d.Node().Item("name") }) //nolint:staticcheck // the odd argument is the point
	panicsWithDieError(t, "Item with a key that isn't a string", func() { d.Node().Item(1, "a") })
	if _, err := d.Node().Find("{.spec[}"); err == nil {
		t.Error("Find of a bad expression returned no error")
	}
	if _, err := thingMolds().Blank(schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Other"}); err == nil {
		t.Error("Blank of an unknown kind returned no error")
	}
	defer func() {
		if _, ok := recover().(*base.Error); !ok {
			t.Error("Blank of an unknown kind didn't panic with a die's error")
		}
	}()
	thingMolds().MustBlank(schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Other"})
}

func panicsWithDieError(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		if _, ok := recover().(*base.Error); !ok {
			t.Errorf("%s didn't panic with a die's error", name)
		}
	}()
	fn()
}

// keyedSchema has a list map, one with a key that has a default, and a list
// that isn't one.
const keyedSchema = `{"components": {"schemas": {
	"dev.acme.v1.Thing": {
		"type": "object",
		"x-kubernetes-group-version-kind": [{"group": "acme.dev", "version": "v1", "kind": "Thing"}],
		"properties": {
			"apiVersion": {"type": "string"},
			"kind": {"type": "string"},
			"conditions": {
				"type": "array",
				"x-kubernetes-list-type": "map",
				"x-kubernetes-list-map-keys": ["type"],
				"items": {"$ref": "#/components/schemas/dev.acme.v1.Condition"}
			},
			"history": {"type": "array", "items": {"$ref": "#/components/schemas/dev.acme.v1.Condition"}},
			"ports": {
				"type": "array",
				"x-kubernetes-list-type": "map",
				"x-kubernetes-list-map-keys": ["port", "protocol", "level"],
				"items": {"type": "object", "properties": {
					"port": {"type": "integer"}, "protocol": {"type": "string", "default": "TCP"},
					"level": {"type": "integer", "default": 4}, "name": {"type": "string"}
				}}
			}
		}
	},
	"dev.acme.v1.Condition": {"type": "object", "properties": {"type": {"type": "string"}, "status": {"type": "string"}, "reason": {"type": "string"}}}
}}}`

func keyedThing(t *testing.T, mold bool) *dieunstructured.ObjectMut {
	t.Helper()
	d := dieunstructured.Blank
	if mold {
		var err error
		d, err = dieunstructured.NewMolds(&fakeSpecs{docs: map[schema.GroupVersion]string{acmeV1: keyedSchema}}).Blank(thingGVK)
		dietesting.NoError(t, err)
	}
	const conditions = `[{"type": "Ready", "status": "False"}, {"type": "Live", "status": "True"}]`
	m := d.DieMutable()
	dietesting.NoError(t, die.FeedJSON(m, []byte(`{"apiVersion": "acme.dev/v1", "kind": "Thing",
		"conditions": `+conditions+`, "history": `+conditions+`, "ports": [{"port": 53, "name": "dns"}, {"port": 53, "protocol": "UDP", "name": "udp"}]}`)))
	return m
}

// What Find and Item return is at the element's identity: a list map's keys,
// if the mold says it's one, or otherwise its index for Find, and the fields
// given for Item. Only the fields of that path are locked.
func TestElementsAreFoundByTheirKeys(t *testing.T) {
	type object = *dieunstructured.ObjectMut
	find := func(expr string) func(object) *dieunstructured.NodeMut {
		return func(d object) *dieunstructured.NodeMut { return d.Node().MustFind(expr)[0] }
	}
	item := func(list, field, value string) func(object) *dieunstructured.NodeMut {
		return func(d object) *dieunstructured.NodeMut { return d.Node().Field(list).Item(field, value) }
	}
	for _, tt := range []struct {
		mold   bool
		at     func(object) *dieunstructured.NodeMut
		path   string
		locked string
	}{
		{true, find(`$.conditions[?(@.status=='False')]`), `.conditions[type=Ready]`, "type"},
		{true, find(`$.conditions[0]`), `.conditions[type=Ready]`, "type"},
		{true, item("conditions", "status", "False"), `.conditions[type=Ready]`, "type"},
		{true, item("conditions", "type", "Ready"), `.conditions[type=Ready]`, "type"},
		{true, find(`$.history[?(@.status=='False')]`), `.history[0]`, ""},
		{true, item("history", "status", "False"), `.history[status=False]`, "status"},
		{false, find(`$.conditions[?(@.status=='False')]`), `.conditions[0]`, ""},
		{false, find(`$.conditions[?(@.type=='Ready')]`), `.conditions[0]`, ""},
		{false, item("conditions", "type", "Ready"), `.conditions[type=Ready]`, "type"},
	} {
		d := keyedThing(t, tt.mold)
		n := tt.at(d)
		if got := n.DiePath().String(); got != tt.path {
			t.Errorf("mold %v: found at %s, want %s", tt.mold, got, tt.path)
			continue
		}
		for _, field := range []string{"reason", "status", "type"} {
			if field == tt.locked {
				assertPanicsWith(t, "is found by its "+field+", so writing through it can't change it", func() { n.Field(field).Set("New") })
				continue
			}
			n.Field(field).Set("New")
			if got := n.Field(field).Get(); got != "New" {
				t.Errorf("mold %v %s: %s is %v after it's written", tt.mold, tt.path, field, got)
			}
		}
	}
}

// An element is added to a list map by its keys. A key with a default may be
// left out, and then it's the default's.
func TestAddingToAMoldsListMap(t *testing.T) {
	d := keyedThing(t, true)
	n := d.Node().Field("conditions").Item("status", "Unknown")
	if err := n.Field("reason").Writable(); err == nil || !strings.Contains(err.Error(), "to add one, give its type") {
		t.Errorf("writable: %v", err)
	}
	assertPanicsWith(t, "has no element [status=Unknown], and the list is keyed by [type]: to add one, give its type", func() { n.Field("reason").Set("x") })
	d.Node().Field("conditions").Item("type", "New").Field("status").Set("True")
	port := d.Node().Field("ports").Item("port", int64(80))
	port.Field("name").Set("http")
	port.Field("level").Set(int64(4))
	port.Field("protocol").Set("TCP")
	assertPanicsWith(t, "is found by its level", func() { port.Field("level").Set(int64(5)) })
	assertPanicsWith(t, "is found by its protocol", func() { port.Field("protocol").Set("UDP") })
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{"apiVersion": "acme.dev/v1", "kind": "Thing",
		"conditions": [{"type": "New", "status": "True"}],
		"ports": [{"port": 80, "name": "http", "level": 4, "protocol": "TCP"}]}`)
}

// Without a mold, a list is sent whole, as the server replaces it whole unless
// its schema says otherwise. Nothing is sent of one that isn't there.
func TestListsWithoutAMoldAreSentWhole(t *testing.T) {
	d := keyedThing(t, false)
	d.Node().Field("conditions").Item("type", "Ready").Field("status").Set("True")
	d.Node().Field("other").Item("type", "Ready").Clear()
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{"apiVersion": "acme.dev/v1", "kind": "Thing",
		"conditions": [{"type": "Ready", "status": "True"}, {"type": "Live", "status": "True"}]}`)

	d = keyedThing(t, false)
	d.Node().Field("conditions").Item("type", "Ready").Clear()
	got, err = die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{"apiVersion": "acme.dev/v1", "kind": "Thing", "conditions": [{"type": "Live", "status": "True"}]}`)
}
