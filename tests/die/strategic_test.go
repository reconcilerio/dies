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
	"errors"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/strategicpatch"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// A strategic merge patch of a die's intent sends the elements of a list it
// merges by key that were written, by their keys, and patches the base to
// the die's value, as the API server merges it.
func TestReleaseStrategicMergePatch(t *testing.T) {
	served := &corev1.Pod{}
	served.Name = "web"
	served.Spec.Containers = []corev1.Container{{Name: "app", Image: "app:1"}, {Name: "sidecar", Image: "sidecar:1"}, {Name: "debug", Image: "debug:1"}}
	read := diecorev1.PodBlank.DieMutable()
	dietesting.NoError(t, read.DieFeed(served))

	changed, err := read.DieImmutable().DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Spec().Containers().At("app").Image().Set("app:2"),
			m.Spec().Containers().Remove("debug"),
			m.Status().Phase().Set(corev1.PodRunning),
		)
	})
	dietesting.NoError(t, err)
	patch := die.MustReleaseStrategicMergePatch(changed)
	if !strings.Contains(string(patch), `"$patch":"delete"`) || strings.Contains(string(patch), "sidecar:1") {
		t.Errorf("patch %s", patch)
	}
	// the patch makes the base the die's value
	base, _ := json.Marshal(served)
	merged, err := strategicpatch.StrategicMergePatch(base, patch, &corev1.Pod{})
	dietesting.NoError(t, err)
	var got corev1.Pod
	dietesting.NoError(t, json.Unmarshal(merged, &got))
	if want := changed.DieRelease(); !reflect.DeepEqual(got.Spec.Containers, want.Spec.Containers) || got.Status.Phase != corev1.PodRunning {
		t.Errorf("merged %+v, want %+v", got.Spec.Containers, want.Spec.Containers)
	}

	// a scope keeps part of the intent
	status := die.MustReleaseStrategicMergePatch(changed, die.Subresource("status"))
	if string(status) != `{"status":{"phase":"Running"}}` {
		t.Errorf("status %s", status)
	}
	// without intent, a patch is empty
	if p := die.MustReleaseStrategicMergePatch(read.DieImmutable()); string(p) != "{}" {
		t.Errorf("no intent: %s", p)
	}
	// an unstructured die has no strategies
	u, err := dieunstructured.BlankFor("v1", "Pod").DieStamp(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("metadata").Field("name").Set("web")
	})
	dietesting.NoError(t, err)
	if _, err := die.ReleaseStrategicMergePatch(u); err == nil {
		t.Error("a strategic merge patch of an unstructured die")
	}
}
