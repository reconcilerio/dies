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

package dynamic_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/openapi"
	clienttesting "k8s.io/client-go/testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// A custom kind, with no Go type, whose schema has a nullable field: an
// unstructured die of its mold clears it as null in an apply, and one without
// leaves it out.
var thingGVK = schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Thing"}

const thingSchema = `{"components": {"schemas": {
	"dev.acme.v1.Thing": {
		"type": "object",
		"x-kubernetes-group-version-kind": [{"group": "acme.dev", "version": "v1", "kind": "Thing"}],
		"properties": {
			"apiVersion": {"type": "string"},
			"kind": {"type": "string"},
			"metadata": {"allOf": [{"$ref": "#/components/schemas/io.k8s.apimachinery.pkg.apis.meta.v1.ObjectMeta"}]},
			"spec": {"type": "object", "properties": {"minReady": {"type": "integer", "nullable": true}}}
		}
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

type fakeOpenAPI map[string]string

func (f fakeOpenAPI) Paths() (map[string]openapi.GroupVersion, error) {
	paths := map[string]openapi.GroupVersion{}
	for path, doc := range f {
		paths[path] = fakeGroupVersion(doc)
	}
	return paths, nil
}

type fakeGroupVersion string

func (g fakeGroupVersion) Schema(string) ([]byte, error) { return []byte(g), nil }
func (g fakeGroupVersion) ServerRelativeURL() string     { return "/openapi/v3/apis/acme.dev/v1" }

func newThingClient(t *testing.T) (client.Client, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	cs := schemes.NewComposite()
	dietesting.NoError(t, schemes.NewBuilder(diecorev1.SchemeBuilder.Add).AddToComposite(cs))
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(thingGVK, meta.RESTScopeNamespace)
	thing := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "acme.dev/v1", "kind": "Thing",
		"metadata": map[string]any{"namespace": "default", "name": "web"},
		"spec":     map[string]any{"minReady": int64(5)},
	}}
	dyn := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), thing)
	return dynamic.New(dyn, mapper, cs), dyn
}

// thingRef is the identity of the existing thing, as a die of its mold.
func thingRef(t *testing.T) *dieunstructured.Object {
	t.Helper()
	molds := dieunstructured.NewMolds(client.OpenAPISpecs(fakeOpenAPI{"apis/acme.dev/v1": thingSchema}))
	stamped, err := molds.MustBlank(thingGVK).DieStamp(func(m *dieunstructured.ObjectMut) error {
		return errors.Join(
			m.Node().Field("metadata").Field("namespace").Set("default"),
			m.Node().Field("metadata").Field("name").Set("web"),
		)
	})
	dietesting.

		// clearsAsNull checks that a die has its mold: clearing a nullable field
		// sends null.
		NoError(t, err)
	return stamped

}

func clearsAsNull(t *testing.T, d *dieunstructured.Object) {
	t.Helper()
	stamped, err := d.DieStamp(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("spec").Field("minReady").Clear()
	})
	dietesting.NoError(t, err)
	got, err := die.ReleaseApplyPatch(stamped)
	if err != nil || !strings.Contains(string(got), `"minReady":null`) {
		t.Errorf("apply %s, %v; want the mold's null", got, err)
	}
}

func TestUnstructuredDies(t *testing.T) {
	ctx := context.Background()
	c, dyn := newThingClient(t)
	ref := thingRef(t)
	// an unstructured die's type has no kind, so its client is of a kind,
	// and of a prototype, whose mold its results are of
	if _, err := client.ForE[*dieunstructured.Object](c); err == nil {
		t.Error("made a client of an unstructured die without its kind")
	}
	things := client.ForKind(c, thingGVK, client.WithPrototype(ref))

	thing, err := things.Get(ctx, client.KeyOf(ref))
	dietesting.NoError(t, err)
	if got := thing.Node().Field("spec").Field("minReady").Get(); got != int64(5) {
		t.Errorf("minReady %v", got)
	}
	if intent := die.Intent(thing); intent != "" {
		t.Errorf("intent of a returned die: %s", intent)
	}
	clearsAsNull(t, thing)

	thing, err = thing.DieStamp(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("metadata").Field("labels").Field("tier").Set("frontend")
	})
	dietesting.NoError(t, err)
	thing, err = things.Patch(ctx, client.KeyOf(thing), client.Intent(thing))
	dietesting.NoError(t, err)
	if got := thing.Node().Field("metadata").Field("labels").Field("tier").Get(); got != "frontend" {
		t.Errorf("tier label %v", got)
	}
	clearsAsNull(t, thing)

	// the fake applies by a strategic merge of the stored object's Go type,
	// which an unstructured object hasn't, so the apply is answered here
	var applied string
	dyn.PrependReactor("patch", "things", func(a clienttesting.Action) (bool, runtime.Object, error) {
		p := a.(clienttesting.PatchAction)
		applied = string(p.GetPatch())
		u := &unstructured.Unstructured{}
		return true, u, u.UnmarshalJSON(p.GetPatch())
	})
	stamped, err := thing.DieStamp(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("spec").Field("minReady").Set(int64(7))
	})
	dietesting.NoError(t, err)
	cfg := stamped.DieMustReleaseApplyConfiguration()
	thing, err = things.Apply(ctx, cfg, client.FieldOwner("test"))
	dietesting.NoError(t, err)
	// the apply configuration keeps the result, of the die's mold too
	result, err := cfg.Applied()
	dietesting.NoError(t, err)
	if got := result.Node().Field("spec").Field("minReady").Get(); got != int64(7) {
		t.Errorf("applied minReady %v", got)
	}
	clearsAsNull(t, result)
	// the intent and identity only, not the labels the die was fed
	if want := `{"apiVersion":"acme.dev/v1","kind":"Thing","metadata":{"name":"web","namespace":"default"},"spec":{"minReady":7}}`; applied != want {
		t.Errorf("applied %s, want %s", applied, want)
	}
	// the result is of the applied die's mold
	clearsAsNull(t, thing)

	// a mutable unstructured die, of its prototype's mold
	mut, err := client.ForKind(things, thingGVK, client.WithPrototype(ref.DieMutable())).Get(ctx, client.KeyOf(ref))
	dietesting.NoError(t, err)
	clearsAsNull(t, mut.DieImmutable())

	// a list's items are of the prototype's mold
	list, err := things.List(ctx)
	dietesting.NoError(t, err)
	if n := len(list.Items); n != 1 {
		t.Fatalf("%d items", n)
	}
	if list.Kind != "ThingList" {
		t.Errorf("list kind %q", list.Kind)
	}
	clearsAsNull(t, list.Items[0])

	// without a prototype, its results have no mold
	bare, err := client.ForKind[*dieunstructured.Object](c, thingGVK).Get(ctx, client.KeyOf(ref))
	dietesting.NoError(t, err)
	// (the apply was answered, not stored)
	if got := bare.Node().Field("spec").Field("minReady").Get(); got != int64(5) {
		t.Errorf("minReady %v", got)
	}
}
