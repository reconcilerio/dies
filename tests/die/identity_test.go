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
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// A mutable die's whole-die methods return the die itself, as its field
// writes change it in place, however it was made.
func TestMutableIdentity(t *testing.T) {
	stamp := func(m *diecorev1.PodDieMut) error { return m.Metadata().Name().Set("web") }
	for name, m := range map[string]*diecorev1.PodDieMut{
		"of an immutable die": diecorev1.PodBlank.DieMutable(),
		"a zero value":        {},
		"a copy":              diecorev1.PodBlank.DieMutable().DeepCopy(),
	} {
		if got, err := m.DieStamp(stamp); err != nil || got != m {
			t.Errorf("%s: DieStamp returned another die, %v", name, err)
		}
		if got, err := m.DieStampAtomic(func(m *diecorev1.PodDieMut) error { return nil }); err != nil || got != m {
			t.Errorf("%s: DieStampAtomic returned another die, %v", name, err)
		}
		if m.Metadata().Name().Get() != "web" {
			t.Errorf("%s: name %q", name, m.Metadata().Name().Get())
		}
	}
	// and a child die of another
	pod := diecorev1.PodBlank.DieMutable()
	spec := pod.Spec()
	stamped, err := spec.DieStamp(func(*diecorev1.PodSpecDieMut) error { return nil })
	dietesting.NoError(t, err)
	if got := stamped; got != spec {
		t.Error("a child's DieStamp returned another die")
	}
	u := dieunstructured.BlankFor("v1", "Pod").DieMutable()
	stamped2, err := u.DieStamp(func(*dieunstructured.ObjectMut) error { return nil })
	dietesting.NoError(t, err)
	if got := stamped2; got != u {
		t.Error("an unstructured die's DieStamp returned another die")
	}
}

// Decoding into a die replaces its value, and its intent: the die is what
// was decoded.
func TestDecodingResetsIntent(t *testing.T) {
	m, err := diecorev1.PodBlank.DieMutable().DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Labels().Set("stamped", "yes")
	})
	dietesting.NoError(t, err)
	if die.Intent(m) == "" {
		t.Fatal("no intent")
	}
	dietesting.NoError(t, json.Unmarshal([]byte(`{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web"}}`), m))
	if intent := die.Intent(m); intent != "" {
		t.Errorf("intent after decoding: %s", intent)
	}
	if m.Metadata().Labels().Has("stamped") || m.Metadata().Name().Get() != "web" {
		t.Errorf("decoded %s", m.DieRelease().ObjectMeta.String())
	}

	u, err := dieunstructured.BlankFor("v1", "Pod").DieMutable().DieStamp(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("metadata").Field("name").Set("stamped")
	})
	dietesting.NoError(t, err)
	u.SetUnstructuredContent(map[string]any{"apiVersion": "v1", "kind": "Pod", "metadata": map[string]any{"name": "web"}})
	if intent := die.Intent(u); intent != "" || u.GetName() != "web" {
		t.Errorf("unstructured: intent %q, name %q", intent, u.GetName())
	}
}
