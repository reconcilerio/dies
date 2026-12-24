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
	"math"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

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

// Numbers are compared, and sent, as they are: integers over 2^53, which a
// float64 rounds, differ from their neighbours.
func TestPatchesOfLargeIntegers(t *testing.T) {
	const n = int64(1 << 53)
	obj := func(spec map[string]any) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{"apiVersion": "acme.dev/v1", "kind": "Gadget", "spec": spec}}
	}
	a := obj(map[string]any{"changed": n, "same": n + 1, "list": []any{n}, "nested": map[string]any{"max": n, "min": n + 1}})
	b := obj(map[string]any{"changed": n + 1, "same": n + 1, "list": []any{n + 1}, "nested": map[string]any{"max": int64(math.MaxInt64), "min": n + 1}, "added": n + 1})
	for name, tc := range map[string]struct {
		patch client.Patch
		want  string
	}{
		"merge": {client.MergeFrom(a, b), `{"spec":{"added":9007199254740993,"changed":9007199254740993,"list":[9007199254740993],"nested":{"max":9223372036854775807}}}`},
		"JSON":  {client.JSONPatchFrom(a, b), `[{"op":"add","path":"/spec/added","value":9007199254740993},{"op":"replace","path":"/spec/changed","value":9007199254740993},{"op":"replace","path":"/spec/list","value":[9007199254740993]},{"op":"replace","path":"/spec/nested/max","value":9223372036854775807}]`},
	} {
		data, err := tc.patch.Data()
		dietesting.NoError(t, err)
		if string(data) != tc.want {
			t.Errorf("%s: %s\n want %s", name, data, tc.want)
		}
	}
}
