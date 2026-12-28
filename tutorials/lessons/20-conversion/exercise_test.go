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

package conversions_test

import (
	"encoding/json"
	"testing"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"reconciler.io/dies/v2/die/jigs"

	gizmov1 "reconciler.io/dies/tutorials/course/gizmo/v1"
	gizmov2 "reconciler.io/dies/tutorials/course/gizmo/v2"
	"reconciler.io/dies/tutorials/internal/check"
	conversions "reconciler.io/dies/tutorials/lessons/20-conversion"
)

const v1Gizmo = `{
	"apiVersion": "course.dies.reconciler.io/v1",
	"kind": "Gizmo",
	"metadata": {"name": "spinner", "generation": 3},
	"spec": {"size": 12, "tags": "red,round", "mode": "turbo"},
	"status": {"observedGeneration": 3, "conditions": [{"type": "Ready", "status": "True", "reason": "Spinning", "message": "", "lastTransitionTime": "2026-01-01T00:00:00Z"}]}
}`

// convert converts a gizmo with the learner's conversion, and decodes it
func convert(t *testing.T, obj string, to schema.GroupVersion) map[string]any {
	t.Helper()
	b, err := check.Call2(t, func() ([]byte, error) { return conversions.Conversion.Convert([]byte(obj), to) })
	if !check.NoError(t, "Converting a gizmo should succeed.", err) {
		t.FailNow()
	}
	var out map[string]any
	if !check.NoError(t, "The converted gizmo should be JSON.", json.Unmarshal(b, &out)) {
		t.FailNow()
	}
	return out
}

// at reads a value of decoded JSON at a path of keys.
func at(v any, keys ...string) any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

func TestConversion(t *testing.T) {
	t.Run("task 1: a renamed field", func(t *testing.T) {
		v2 := convert(t, v1Gizmo, gizmov2.SchemeGroupVersion)
		check.Equal(t, "Converted to v2, the gizmo's diameter should be its v1 size, 12.", at(v2, "spec", "diameter"), any(float64(12)),
			"jigs.Bind(gizmov1.GizmoDieBlank.Spec().Size(), gizmov2.GizmoDieBlank.Spec().Diameter()) binds a field to its new name.")
	})

	t.Run("task 2: a lossless transform", func(t *testing.T) {
		check.Equal(t, "Tags.To of [red round] should be \"red,round\".", check.Call(t, func() string { return conversions.Tags.To([]string{"red", "round"}) }), "red,round")
		check.Todo(t, 2, conversions.Tags.From("red", nil) != nil)
		err := jigs.CheckTransform(conversions.Tags,
			[][]string{nil, {"red"}, {"red", "round"}},
			[]string{"", "red", "red,round"},
		)
		check.NoError(t, "Tags should be lossless: each list and string should round trip.", err,
			"strings.Join(tags, \",\") and strings.Split(tags, \",\"), but no tags are nil, not [\"\"]: Split of \"\" is a list of one empty tag.")
	})

	t.Run("task 3: a field whose shape changes", func(t *testing.T) {
		v2 := convert(t, v1Gizmo, gizmov2.SchemeGroupVersion)
		check.DeepEqual(t, "Converted to v2, the gizmo's tags should be a list.", at(v2, "spec", "tags"), any([]any{"red", "round"}),
			"jigs.BindVia(v1's tags, v2's tags, Tags) binds them through your transform.")
	})

	t.Run("task 4: the status", func(t *testing.T) {
		v2 := convert(t, v1Gizmo, gizmov2.SchemeGroupVersion)
		check.Equal(t, "Converted to v2, the gizmo's observed generation should be 3.", at(v2, "status", "observedGeneration"), any(float64(3)),
			"bind every field the versions share, the status's too: what isn't bound isn't converted.")
		conditions, _ := at(v2, "status", "conditions").([]any)
		check.Equal(t, "Converted to v2, the gizmo should have its Ready condition.", len(conditions), 1,
			"jigs.Bind(gizmov1.GizmoDieBlank.Status().Conditions(), gizmov2.GizmoDieBlank.Status().Conditions())")
	})

	t.Run("task 5: a round trip", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return conversions.Convert([]byte(v1Gizmo), gizmov2.SchemeGroupVersion) })
		check.NoError(t, "Convert to v2 should succeed.", err)
		check.Todo(t, 5, b != nil)
		var v2 map[string]any
		check.NoError(t, "Convert should return JSON.", json.Unmarshal(b, &v2))
		check.Equal(t, "Convert to v2 should return a v2 gizmo.", at(v2, "apiVersion"), any("course.dies.reconciler.io/v2"),
			"return Conversion.Convert(gizmo, to).")
		back := convert(t, string(b), gizmov1.SchemeGroupVersion)
		check.Equal(t, "Converted to v2 and back, the gizmo should keep its mode, which v2 hasn't.", at(back, "spec", "mode"), any("turbo"),
			"a conversion stashes what it drops in an annotation, and restores it converting back: check every field is bound or stashed.")
		check.Equal(t, "Converted to v2 and back, the gizmo should have its tags.", at(back, "spec", "tags"), any("red,round"))
		check.Equal(t, "Converted back, the gizmo should have no annotations left.", at(back, "metadata", "annotations"), nil)

		_, err = check.Call2(t, func() ([]byte, error) {
			return conversions.Convert([]byte(`{"apiVersion":`), gizmov2.SchemeGroupVersion)
		})
		check.True(t, "Convert of JSON that doesn't parse should return an error.", err != nil,
			"return what Conversion.Convert returns: the JSON, or its error.")
	})
}
