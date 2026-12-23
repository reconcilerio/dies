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

package gauge

import (
	"testing"

	yaml "go.yaml.in/yaml/v3"
)

func TestLinesOf(t *testing.T) {
	doc := `metadata:
  labels:
    app: web
    a.b/c: "x"
spec:
  containers:
  - name: app
    image: nginx
  - name: sidecar
    image: envoy
  script: |
    one
    two
status:
  conditions:
  - type: Ready
`
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(doc), &n); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path        string
		first, last int
	}{
		{".", 1, 16},
		{".metadata", 1, 4},
		{".metadata.labels", 2, 4},
		{`.metadata.labels["a.b/c"]`, 4, 4},
		{".spec.containers", 6, 10},
		{".spec.containers[name=sidecar]", 9, 10},
		{".spec.containers[name=sidecar].image", 10, 10},
		{".spec.containers[*].image", 6, 10},
		{".spec.containers[0].image", 8, 8},
		{".spec.script", 11, 13},
		{".status.conditions[type=Ready]", 16, 16},
	} {
		first, last, ok := linesOf(&n, c.path)
		if !ok || first != c.first || last != c.last {
			t.Errorf("%s at %d–%d (%t), want %d–%d", c.path, first, last, ok, c.first, c.last)
		}
	}
	for _, absent := range []string{".spec.replicas", ".spec.containers[name=db]", ".spec.containers[2]", ".metadata.labels.app.x"} {
		if _, _, ok := linesOf(&n, absent); ok {
			t.Errorf("%s found, want absent", absent)
		}
	}
}
