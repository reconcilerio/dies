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

package molds_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"testing"

	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"

	"reconciler.io/dies/tutorials/internal/check"
	molds "reconciler.io/dies/tutorials/lessons/22-molds"
)

const doc = "testdata/example.dev-v1.json"

// widget is a widget as the server has it, read without its mold.
func widget(t *testing.T) *dieunstructured.Object {
	m := dieunstructured.BlankFor("example.dev/v1", "Widget").DieMutable()
	dietesting.NoError(t, die.FeedJSON(m, []byte(`{
		"apiVersion": "example.dev/v1", "kind": "Widget",
		"metadata": {"namespace": "default", "name": "web"},
		"spec": {
			"hosts": [{"name": "a", "weight": 1}, {"name": "b", "weight": 2}],
			"ref": {"name": "settings", "key": "color"}
		}
	}`)))
	return m.DieImmutable()
}

// hostsApplied returns the hosts an apply patch of a change to host a's
// weight sends.
func hostsApplied(t *testing.T, d *dieunstructured.Object) []any {
	t.Helper()
	update, err := d.DieStamp(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("spec").Field("hosts").Item("name", "a").Field("weight").Set(int64(5))
	})
	dietesting.NoError(t, err)
	var patch struct {
		Spec struct {
			Hosts []any `json:"hosts"`
		} `json:"spec"`
	}
	dietesting.NoError(t, json.Unmarshal(die.MustReleaseApplyPatch(update), &patch))
	return patch.Spec.Hosts
}

func TestMolds(t *testing.T) {
	// molds without the Widget's
	none := dieunstructured.NewMolds(dieunstructured.StaticSpecs{})
	load := func(t *testing.T) *dieunstructured.Molds {
		m, err := check.Call2(t, func() (*dieunstructured.Molds, error) { return molds.Load(doc) })
		if !check.True(t, "Load should return molds, as this task needs.", m != nil && err == nil, "do task 1 first.") {
			t.FailNow()
		}
		return m
	}

	t.Run("task 1: molds of a saved document", func(t *testing.T) {
		m, err := check.Call2(t, func() (*dieunstructured.Molds, error) { return molds.Load(doc) })
		check.NoError(t, "Load should succeed.", err)
		check.Todo(t, 1, m != nil)
		_, err = m.Blank(molds.WidgetKind)
		check.NoError(t, "The molds Load returns should have a Widget's.", err,
			"dieunstructured.StaticSpecs maps a group version, WidgetKind.GroupVersion(), to its document's bytes.")

		_, err = check.Call2(t, func() (*dieunstructured.Molds, error) { return molds.Load("testdata/missing.json") })
		check.True(t, "Load of a file that isn't there should return an error that it isn't.", errors.Is(err, fs.ErrNotExist),
			"return the error os.ReadFile returns.")
	})

	t.Run("task 2: a blank in its mold", func(t *testing.T) {
		m := load(t)
		blank, err := check.Call2(t, func() (*dieunstructured.Object, error) { return molds.Blank(m) })
		check.NoError(t, "Blank should succeed.", err)
		check.Todo(t, 2, blank != nil)
		check.Equal(t, "The blank should be a Widget.", blank.Node().Field("kind").Get(), any("Widget"))
		stamped, err := blank.DieStamp(func(m *dieunstructured.ObjectMut) error {
			return m.Node().Field("spec").Field("hosts").Item("name", "b").Field("weight").Set(int64(2))
		})
		dietesting.NoError(t, err)
		hosts := hostsApplied(t, stamped)
		check.Equal(t, "An apply of a change to one host should send every host, as the mold says hosts are atomic.", len(hosts), 2,
			"molds.Blank(WidgetKind) is a blank in its mold.")

		_, err = check.Call2(t, func() (*dieunstructured.Object, error) { return molds.Blank(none) })
		check.True(t, "Blank of molds without the Widget's should return an error.", err != nil,
			"return what molds.Blank returns: the blank, or its error.")
	})

	t.Run("task 3: casting into a mold", func(t *testing.T) {
		m := load(t)
		check.Equal(t, "Without its mold, an apply of a change to one host sends only that host.", len(hostsApplied(t, widget(t))), 1)
		shaped, err := check.Call2(t, func() (*dieunstructured.Object, error) { return molds.Shape(m, widget(t)) })
		check.NoError(t, "Shape should succeed.", err)
		check.Todo(t, 3, shaped != nil)
		check.Equal(t, "In its mold, an apply of a change to one host should send every host.", len(hostsApplied(t, shaped)), 2,
			"molds.Cast(d) returns the die in its kind's mold.")
		check.Equal(t, "The widget Shape returns should keep its value.", shaped.Node().Field("spec").Field("ref").Field("key").Get(), any("color"))

		_, err = check.Call2(t, func() (*dieunstructured.Object, error) { return molds.Shape(none, widget(t)) })
		check.True(t, "Shape into molds without the Widget's should return an error.", err != nil,
			"return what molds.Cast returns: the die in its mold, or its error.")
	})

	t.Run("task 4: an apply as the server merges it", func(t *testing.T) {
		m := load(t)
		b, err := check.Call2(t, func() ([]byte, error) { return molds.Reweigh(m, widget(t), "a", 5) })
		check.NoError(t, "Reweigh should succeed.", err)
		check.Todo(t, 4, b != nil)
		var got, want any
		check.NoError(t, "Reweigh should return JSON.", json.Unmarshal(b, &got))
		_ = json.Unmarshal([]byte(`{"apiVersion": "example.dev/v1", "kind": "Widget", "metadata": {"namespace": "default", "name": "web"},
			"spec": {"hosts": [{"name": "a", "weight": 5}, {"name": "b", "weight": 2}]}}`), &want)
		check.DeepEqual(t, "Reweigh should apply both hosts, a's weight changed.", got, want,
			"Shape the widget into its mold first, with your function of task 3, then stamp the weight, and release die.ReleaseApplyPatch of the stamp.")

		_, err = check.Call2(t, func() ([]byte, error) { return molds.Reweigh(none, widget(t), "a", 5) })
		check.True(t, "Reweigh into molds without the Widget's should return an error.", err != nil,
			"return the error Shape returns, before going on.")
		_, err = check.Call2(t, func() ([]byte, error) { return molds.Reweigh(m, check.Failing(widget(t)), "a", 5) })
		check.Propagated(t, "When the weight's write fails, Reweigh should return the error.", err,
			"return the error of the weight's stamp, rather than releasing a patch.")
	})
}
