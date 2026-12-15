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

package fields_test

import (
	"errors"
	"reflect"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Lookup is Get and Has together, as a map lookup's comma-ok: a zero value
// that is present is told apart from one that is absent.
func TestLookup(t *testing.T) {
	d, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		c := m.Spec().Template().Spec().Containers().At("app")
		return errors.Join(
			m.Spec().Replicas().Set(0),
			m.Spec().Paused().Set(false),
			m.Metadata().Labels().Set("app", ""),
			c.Image().Set("app:1"),
			c.Args().Empty(),
		)
	})
	dietesting.NoError(t, err)
	spec := d.Spec()
	app := spec.Template().Spec().Containers().At("app")

	lookup := func(name string, got any, ok bool, want any, wantOK bool) {
		t.Helper()
		if !reflect.DeepEqual(got, want) || ok != wantOK {
			t.Errorf("%s: %#v, %t; want %#v, %t", name, got, ok, want, wantOK)
		}
	}
	// a Value
	v, ok := spec.Paused().Lookup()
	lookup("present zero value", v, ok, false, true)
	n, ok := spec.MinReadySeconds().Lookup()
	lookup("absent value", n, ok, int32(0), false)
	// an Optional
	r, ok := spec.Replicas().Lookup()
	lookup("present zero optional", r, ok, int32(0), true)
	r, ok = spec.RevisionHistoryLimit().Lookup()
	lookup("absent optional", r, ok, int32(0), false)
	// a List
	l, ok := app.Args().Lookup()
	lookup("present empty list", l, ok, []string{}, true)
	l, ok = app.Command().Lookup()
	lookup("absent list", l, ok, []string(nil), false)
	// a Map, by key
	s, ok := d.Metadata().Labels().Lookup("app")
	lookup("present empty entry", s, ok, "", true)
	s, ok = d.Metadata().Labels().Lookup("tier")
	lookup("absent entry", s, ok, "", false)
	// a ListMap, by key
	c, ok := spec.Template().Spec().Containers().Lookup("app")
	lookup("present element", c.Image().Get(), ok, "app:1", true)
	c, ok = spec.Template().Spec().Containers().Lookup("sidecar")
	lookup("absent element", c.Image().Get(), ok, "", false)
}

// An unstructured node's Lookup tells a JSON null apart from an absent field.
func TestUnstructuredLookup(t *testing.T) {
	d, err := dieunstructured.BlankFor("example.dev/v1", "Widget").DieStamp(func(m *dieunstructured.ObjectMut) error {
		spec := m.Node().Field("spec")
		return errors.Join(
			spec.Field("size").Set(int64(1)),
			spec.Field("color").Set(nil),
		)
	})
	dietesting.NoError(t, err)
	spec := d.Node().Field("spec")
	for _, c := range []struct {
		field  string
		want   any
		wantOK bool
	}{
		{"size", int64(1), true},
		{"color", nil, true},
		{"shape", nil, false},
	} {
		if got, ok := spec.Field(c.field).Lookup(); got != c.want || ok != c.wantOK {
			t.Errorf("%s: %#v, %t; want %#v, %t", c.field, got, ok, c.want, c.wantOK)
		}
	}
}
