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

package die_test

import (
	"encoding/json"
	"testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A write through a list's index sets the list whole, keeping what of its
// elements was on the wire, as a field present and empty: of those written
// and those not, through removals, and once tared.
func TestIndexWritesKeepPresence(t *testing.T) {
	read := func() *diecorev1.PodDieMut {
		m := diecorev1.PodDieBlank.DieMutable()
		dietesting.NoError(t, json.Unmarshal([]byte(`{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web"},"spec":{"tolerations":[{"key":"a","operator":"Exists","effect":""},{"key":"b","effect":""},{"key":"c","effect":""}]}}`), m))
		return m
	}
	tolerations := func(m *diecorev1.PodDieMut) string {
		var obj map[string]any
		dietesting.NoError(t, json.Unmarshal(die.MustReleaseJSON(m), &obj))
		out, _ := json.Marshal(obj["spec"].(map[string]any)["tolerations"])
		return string(out)
	}

	m := read()
	m.Spec().Tolerations().At(0).Key().Set("x")
	m.Spec().Tolerations().At(1).Value().Set("v")
	if got, want := tolerations(m), `[{"effect":"","key":"x","operator":"Exists"},{"effect":"","key":"b","value":"v"},{"effect":"","key":"c"}]`; got != want {
		t.Errorf("written:\n got %s\nwant %s", got, want)
	}
	if patch := string(die.MustReleaseApplyPatch(m)); patch != `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web"},"spec":{"tolerations":[{"effect":"","key":"x","operator":"Exists"},{"effect":"","key":"b","value":"v"},{"effect":"","key":"c"}]}}` {
		t.Errorf("apply %s", patch)
	}

	// a removal shifts the others' presence with them
	m = read()
	m.Spec().Tolerations().Remove(0)
	if got, want := tolerations(m), `[{"effect":"","key":"b"},{"effect":"","key":"c"}]`; got != want {
		t.Errorf("removed:\n got %s\nwant %s", got, want)
	}
	// a field cleared within an element is gone
	m = read()
	m.Spec().Tolerations().At(2).Effect().Clear()
	if got, want := tolerations(m), `[{"effect":"","key":"a","operator":"Exists"},{"effect":"","key":"b"},{"key":"c"}]`; got != want {
		t.Errorf("cleared:\n got %s\nwant %s", got, want)
	}
	// and taring keeps it in the base
	die.Tare(m)
	m.Spec().Tolerations().At(0).Key().Set("y")
	if got, want := tolerations(m), `[{"effect":"","key":"y","operator":"Exists"},{"effect":"","key":"b"},{"key":"c"}]`; got != want {
		t.Errorf("tared:\n got %s\nwant %s", got, want)
	}
}
