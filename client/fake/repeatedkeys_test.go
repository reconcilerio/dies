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

package fake_test

import (
	"context"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
)

// One pod with two env of a name, as a Go client can create, is listed with
// the others, and an update of it keeps both.
func TestListWithRepeatedKeys(t *testing.T) {
	ctx := context.Background()
	pod := func(name string, env ...any) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1", "kind": "Pod", "metadata": map[string]any{"name": name, "namespace": "default"},
			"spec": map[string]any{"containers": []any{map[string]any{"name": "app", "image": "app:1", "env": env}}},
		}}
	}
	a := func(v string) any { return map[string]any{"name": "A", "value": v} }
	c := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(pod("one", a("1")), pod("two", a("first"), a("last")))))
	l, err := c.List(ctx)
	if err != nil || len(l.Items) != 2 {
		t.Fatalf("listed %v, error %v", l, err)
	}
	two, err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: "two"})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := c.Update(ctx, two.DieStamp(func(d *diecorev1.PodDieMut) { d.Metadata().Labels().Set("seen", "true") }))
	if err != nil {
		t.Fatal(err)
	}
	if env := updated.Spec().Containers().At("app").Env(); die.AtomicListOf(env).Len() != 2 || env.At("A").Value().Get() != "last" {
		t.Errorf("updated, env is %v", env.Get())
	}
}
