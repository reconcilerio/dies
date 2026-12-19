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

package client_test

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"reconciler.io/dies/client/v2"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func TestPatchesOfDifferences(t *testing.T) {
	a := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "web", Labels: map[string]string{"a/b": "1", "x": "y"}}, Data: map[string]string{"k": "v"}}
	b := a.DeepCopy()
	b.Labels["a/b"] = "2"
	delete(b.Labels, "x")
	b.Data["n"] = "m"
	for name, tc := range map[string]struct {
		patch client.Patch
		want  string
	}{
		"merge":           {client.MergeFrom(a, b), `{"data":{"n":"m"},"metadata":{"labels":{"a/b":"2","x":null}}}`},
		"strategic merge": {client.StrategicMergeFrom(a, b), `{"data":{"n":"m"},"metadata":{"labels":{"a/b":"2","x":null}}}`},
		"JSON":            {client.JSONPatchFrom(a, b), `[{"op":"add","path":"/data/n","value":"m"},{"op":"remove","path":"/metadata/labels/x"},{"op":"replace","path":"/metadata/labels/a~1b","value":"2"}]`},
		"built":           {client.JSONPatch().Test("/a", nil).Move("/b", "/c"), `[{"op":"test","path":"/a","value":null},{"from":"/b","op":"move","path":"/c"}]`},
	} {
		data, err := tc.patch.Data()
		dietesting.NoError(t, err)
		if string(data) != tc.want {
			t.Errorf("%s: %s\n want %s", name, data, tc.want)
		}
	}
	if got := client.JSONPointer("spec", "containers", 0, "a~b/c"); got != "/spec/containers/0/a~0b~1c" {
		t.Errorf("pointer %s", got)
	}
}
