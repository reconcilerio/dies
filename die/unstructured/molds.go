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

package unstructured

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"
)

// Molds makes unstructured blanks in the shape of the kinds an API server
// serves. A mold is a kind's OpenAPI v3 schema, as the server publishes it:
// as a mold gives material its shape, it gives an unstructured die the
// structure the server merges by, so that its apply patches merge as the
// server merges them, as a typed die's do. Atomic objects, maps and lists are
// sent whole, and Clear on an object's field sends null where the server
// accepts it, which is for any field of a kind served from Go types, as
// built-in kinds and aggregated APIs are, and for a nullable field of a custom
// resource; elsewhere, it's left out.
//
// An unstructured die without a mold can only guess: every object is a map,
// so a field it clears is left out of an apply, and every list is atomic, so a
// write within one sends all of it.
//
// Molds reads the schemas from [Specs]: a server's, through an OpenAPI
// client, as reconciler.io/dies/client/v2's OpenAPISpecs adapts
// client-go's, such as a discovery client's OpenAPIV3(); or documents at
// hand, [StaticSpecs]. Dies make no requests of their own. Each group
// version's schema is read once, when a blank of one of its kinds is first
// made, and kept, unless its revision changes.
//
// Caveats:
//
//   - A die's mold is the schema the server served when its blank was made.
//     Make a blank again to pick up a changed CRD.
//   - A CRD's schema is published shortly after the CRD is established, not
//     with it, so making a blank right after installing a CRD can fail.
//   - Below x-kubernetes-preserve-unknown-fields, and wherever else the schema
//     doesn't say, the die guesses as it does without a mold.
//   - Only apply patches, and finding a list's elements, use the mold. Merge
//     patches don't need it: RFC 7386 merges objects and maps alike, and
//     replaces lists.
//   - A list-map key left to its default, such as a port's protocol, doesn't
//     match an element with the default set. An element may be added without
//     it, and then it can only be set to the default.
//   - Subresources aren't known: die.Subresource and die.MainResource have no
//     effect.
//   - A client zeroes the object it decodes into, mold included. DieStamp keeps
//     it; a die passed to a client directly loses it, as do the
//     items of a list a client lists into. For gives them their mold.
type Molds struct {
	specs Specs

	mu sync.Mutex
	// revisions are the revisions of the group versions there are
	// documents of
	revisions map[schema.GroupVersion]string
	// docs are the parsed schemas of a group version's document, by its
	// revision
	docs map[docKey]map[schema.GroupVersionKind]*core.Schema
}

type docKey struct {
	gv       schema.GroupVersion
	revision string
}

// Specs are the OpenAPI v3 documents of a server's group versions, which
// molds are made of, as a server publishes them at /openapi/v3:
// reconciler.io/dies/client/v2's OpenAPISpecs reads a server's through
// client-go's OpenAPI client, and [StaticSpecs] are documents at hand.
type Specs interface {
	// Revisions returns the group versions there are documents of, each
	// with a revision that changes when its document does, such as the
	// hash a server's document URL has.
	Revisions() (map[schema.GroupVersion]string, error)
	// Spec returns a group version's document, as JSON.
	Spec(gv schema.GroupVersion) ([]byte, error)
}

// StaticSpecs are OpenAPI v3 documents at hand, of group versions, as JSON,
// such as a server's saved for a test, which don't change.
type StaticSpecs map[schema.GroupVersion][]byte

func (s StaticSpecs) Revisions() (map[schema.GroupVersion]string, error) {
	out := make(map[schema.GroupVersion]string, len(s))
	for gv := range s {
		out[gv] = "static"
	}
	return out, nil
}

func (s StaticSpecs) Spec(gv schema.GroupVersion) ([]byte, error) {
	doc, ok := s[gv]
	if !ok {
		return nil, core.Errorf("die: no OpenAPI document of %s", gv)
	}
	return doc, nil
}

// NewMolds returns the molds of the schemas of OpenAPI documents.
func NewMolds(specs Specs) *Molds {
	return &Molds{specs: specs, docs: map[docKey]map[schema.GroupVersionKind]*core.Schema{}}
}

// Blank returns an immutable, empty die of a kind, in its mold. It returns an
// error if the server has no schema for the kind.
func (m *Molds) Blank(gvk schema.GroupVersionKind) (*Object, error) {
	sc, err := m.schemaOf(gvk)
	if err != nil {
		return nil, err
	}
	apiVersion, kind := gvk.ToAPIVersionAndKind()
	d := &Object{}
	core.SetState(d, &core.Holder{Base: reflect.ValueOf(map[string]any{"apiVersion": apiVersion, "kind": kind}), Schema: sc}, nil)
	return d, nil
}

// MustBlank is [Molds.Blank], panicking rather than returning an error.
func (m *Molds) MustBlank(gvk schema.GroupVersionKind) *Object { return core.Must(m.Blank(gvk)) }

// Cast returns an immutable unstructured die in the mold of its kind, keeping
// its value and intent. It returns an error if the server has no schema for
// the die's kind.
func (m *Molds) Cast(d *Object) (*Object, error) {
	h, sc, err := m.moldOf(d)
	if err != nil {
		return nil, err
	}
	out := &Object{}
	held := &core.Holder{Base: h.Base, Ov: h.Ov, Wire: h.Wire, Schema: sc}
	held.ObserversOf(h, nil)
	core.SetState(out, held, nil)
	return out, nil
}

// MustCast is [Molds.Cast], panicking rather than returning an error.
func (m *Molds) MustCast(d *Object) *Object { return core.Must(m.Cast(d)) }

// CastMut gives a mutable unstructured die the mold of its kind, in place,
// such as an item of a list a client listed into, keeping its value and
// intent. It returns an error if the server has no schema for the die's kind.
func (m *Molds) CastMut(d *ObjectMut) (*ObjectMut, error) {
	h, sc, err := m.moldOf(d)
	if err != nil {
		return nil, err
	}
	h.Schema = sc
	return d, nil
}

// MustCastMut is [Molds.CastMut], panicking rather than returning an error.
func (m *Molds) MustCastMut(d *ObjectMut) *ObjectMut { return core.Must(m.CastMut(d)) }

func (m *Molds) moldOf(d base.DieObject) (*core.Holder, *core.Schema, error) {
	h, at := dies.MustStateOf(d)
	if len(at) > 0 || h.View != nil {
		return nil, nil, core.Errorf("die: For is only supported on a root die, not at %s", at)
	}
	sc, err := m.schemaOf(d.GetObjectKind().GroupVersionKind())
	if err != nil {
		return nil, nil, err
	}
	return h, sc, nil
}

func (m *Molds) schemaOf(gvk schema.GroupVersionKind) (*core.Schema, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	gv := gvk.GroupVersion()
	revision, ok := m.revisions[gv]
	if !ok {
		// the server may have started serving it since, as for a new CRD
		revisions, err := m.specs.Revisions()
		if err != nil {
			return nil, core.Errorf("die: reading the OpenAPI documents there are: %w", err)
		}
		m.revisions = revisions
		if revision, ok = revisions[gv]; !ok {
			return nil, core.Errorf("die: the server has no OpenAPI schema for %s; a CRD's schema is published shortly after the CRD is established", gv)
		}
	}
	key := docKey{gv, revision}
	kinds, ok := m.docs[key]
	if !ok {
		raw, err := m.specs.Spec(gv)
		if err != nil {
			return nil, core.Errorf("die: reading the OpenAPI schema for %s: %w", gvk.GroupVersion(), err)
		}
		if kinds, err = parseSchemas(raw); err != nil {
			return nil, core.Errorf("die: the OpenAPI schema for %s: %w", gvk.GroupVersion(), err)
		}
		m.docs[key] = kinds
	}
	sc, ok := kinds[gvk]
	if !ok {
		return nil, core.Errorf("die: the OpenAPI schema for %s has no kind %s", gvk.GroupVersion(), gvk.Kind)
	}
	return sc, nil
}

// openAPISchema is the part of an OpenAPI v3 schema that says how a
// server-side apply merges a value.
type openAPISchema struct {
	Ref                  string                    `json:"$ref"`
	AllOf                []*openAPISchema          `json:"allOf"`
	Type                 string                    `json:"type"`
	Properties           map[string]*openAPISchema `json:"properties"`
	Items                *openAPISchema            `json:"items"`
	AdditionalProperties json.RawMessage           `json:"additionalProperties"`
	ListType             string                    `json:"x-kubernetes-list-type"`
	ListMapKeys          []string                  `json:"x-kubernetes-list-map-keys"`
	MapType              string                    `json:"x-kubernetes-map-type"`
	IntOrString          bool                      `json:"x-kubernetes-int-or-string"`
	Nullable             bool                      `json:"nullable"`
	Default              any                       `json:"default"`
	GroupVersionKinds    []schema.GroupVersionKind `json:"x-kubernetes-group-version-kind"`
}

func (p *openAPISchema) ref() string {
	ref := p.Ref
	for _, a := range p.AllOf {
		if a.Ref != "" {
			ref = a.Ref
		}
	}
	return strings.TrimPrefix(ref, "#/components/schemas/")
}

// parseSchemas reads the schema of each kind in a group version's OpenAPI v3
// document.
func parseSchemas(raw []byte) (map[schema.GroupVersionKind]*core.Schema, error) {
	var doc struct {
		Components struct {
			Schemas map[string]*openAPISchema `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	c := &converter{defs: doc.Components.Schemas, done: map[string]*core.Schema{}}
	kinds := map[schema.GroupVersionKind]*core.Schema{}
	for name, def := range c.defs {
		for _, gvk := range def.GroupVersionKinds {
			sc := c.def(name, "")
			if sc == nil {
				continue
			}
			// a copy, as the definition may be another kind's too
			kind := *sc
			kind.GoTypes = !crdDefinition(name, gvk)
			kinds[gvk] = &kind
		}
	}
	return kinds, nil
}

// crdDefinition reports whether a kind's definition is a CRD's, whose
// validation rejects null for a field that isn't nullable, rather than a type
// a server converts through Go types, where null is absent: a built-in type,
// or an aggregated API server's. A CRD's definition is named for its group,
// version and kind, as dev.example.v1.Widget is for example.dev/v1 Widget,
// even for a *.k8s.io group, as Gateway API's are; a Go type's for its
// package, as io.k8s.api.apps.v1.Deployment and
// io.k8s.sample-apiserver.pkg.apis.wardle.v1alpha1.Flunder are.
func crdDefinition(name string, gvk schema.GroupVersionKind) bool {
	labels := strings.Split(gvk.Group, ".")
	slices.Reverse(labels)
	return name == strings.Join(append(labels, gvk.Version, gvk.Kind), ".")
}

type converter struct {
	defs map[string]*openAPISchema
	// done are the definitions converted, by name and map type, which also
	// ends a recursive type's recursion
	done map[string]*core.Schema
}

// def converts a definition, as a property of its type with a map type of
// its own, if any, sees it.
func (c *converter) def(name, mapType string) *core.Schema {
	key := name + "/" + mapType
	if sc, ok := c.done[key]; ok {
		return sc
	}
	p := c.defs[name]
	if p == nil {
		return nil
	}
	// stored before it's filled in, for the types that refer to themselves
	sc := &core.Schema{}
	c.done[key] = sc
	if got := c.convert(p, mapType); got != nil {
		*sc = *got
	} else {
		c.done[key] = nil
		return nil
	}
	return sc
}

// convert converts a schema; mapType, if set, is a property's own map type,
// such as granular on a field of an atomic type.
func (c *converter) convert(p *openAPISchema, mapType string) *core.Schema {
	sc := c.convertType(p, mapType)
	if sc != nil && p.Nullable && !sc.Nullable {
		n := *sc
		n.Nullable = true
		sc = &n
	}
	return sc
}

// defaults returns the defaults of those of an element's fields that have one.
func (c *converter) defaults(p *openAPISchema, fields []string) map[string]any {
	for p != nil && p.ref() != "" {
		p = c.defs[p.ref()]
	}
	if p == nil {
		return nil
	}
	var out map[string]any
	for _, f := range fields {
		if prop := p.Properties[f]; prop != nil && prop.Default != nil {
			if out == nil {
				out = map[string]any{}
			}
			out[f] = prop.Default
			if n, ok := prop.Default.(float64); ok && n == float64(int64(n)) {
				// as an unstructured object has it
				out[f] = int64(n)
			}
		}
	}
	return out
}

func (c *converter) convertType(p *openAPISchema, mapType string) *core.Schema {
	if p == nil {
		return nil
	}
	if mapType == "" {
		mapType = p.MapType
	}
	if ref := p.ref(); ref != "" {
		return c.def(ref, mapType)
	}
	if p.IntOrString {
		return &core.Schema{Kind: core.SchemaScalar}
	}
	switch p.Type {
	case "array":
		if p.ListType == "map" {
			return &core.Schema{Kind: core.SchemaListMap, Keys: p.ListMapKeys, Defaults: c.defaults(p.Items, p.ListMapKeys), Elem: c.convert(p.Items, "")}
		}
		// atomic, the default, or a set, which the die sends whole
		return &core.Schema{Kind: core.SchemaAtomic}
	case "string", "integer", "number", "boolean":
		return &core.Schema{Kind: core.SchemaScalar}
	}
	if len(p.Properties) > 0 {
		if mapType == "atomic" {
			return &core.Schema{Kind: core.SchemaAtomic}
		}
		sc := &core.Schema{Kind: core.SchemaObject, Fields: map[string]*core.Schema{}}
		for name, prop := range p.Properties {
			sc.Fields[name] = c.convert(prop, "")
		}
		return sc
	}
	var values openAPISchema
	if len(p.AdditionalProperties) > 0 && json.Unmarshal(p.AdditionalProperties, &values) == nil {
		if mapType == "atomic" {
			return &core.Schema{Kind: core.SchemaAtomic}
		}
		return &core.Schema{Kind: core.SchemaMap, Elem: c.convert(&values, "")}
	}
	// an object of any shape, such as below x-kubernetes-preserve-unknown-fields
	return nil
}
