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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A patch or an apply with an optimistic lock conflicts if the object has
// changed since it was read.
func TestOptimisticLock(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(pod(t, "web"))))
	read, err := pods.Get(ctx, client.KeyOf(pod(t, "web")))
	dietesting.NoError(t, err)
	labelled := func(v string) *diecorev1.PodDie {
		stamped, err := read.DieStamp(func(m *diecorev1.PodDieMut) error { return m.Metadata().Labels().Set("v", v) })
		dietesting.

			// of the object as it is, it patches
			NoError(t, err)
		return stamped
	}

	patched, err := pods.Patch(ctx, client.KeyOf(read), client.Intent(labelled("1")), client.OptimisticLockOf(read))
	dietesting.NoError(t, err)
	if patched.GetLabels()["v"] != "1" || patched.GetResourceVersion() == read.GetResourceVersion() {
		t.Errorf("labels %v, resource version %s", patched.GetLabels(), patched.GetResourceVersion())
	}

	// read is stale now
	if _, err := pods.Patch(ctx, client.KeyOf(read), client.Intent(labelled("2")), client.OptimisticLockOf(read)); !apierrors.IsConflict(err) {
		t.Errorf("a stale merge patch: %v", err)
	}
	jsonPatch := client.RawPatch(types.JSONPatchType, []byte(`[{"op":"add","path":"/metadata/labels/v","value":"3"}]`))
	if _, err := pods.Patch(ctx, client.KeyOf(read), jsonPatch, client.OptimisticLockOf(read)); err == nil {
		t.Error("a stale JSON patch patched")
	}
	if _, err := pods.Patch(ctx, client.KeyOf(read), jsonPatch, client.OptimisticLockOf(patched)); err != nil {
		t.Errorf("a JSON patch of the object as it is: %v", err)
	}
	if _, err := pods.Apply(ctx, ac(labelled("4")), client.FieldOwner("a"), client.OptimisticLockOf(read)); !apierrors.IsConflict(err) {
		t.Errorf("a stale apply: %v", err)
	}
	got, err := pods.Get(ctx, client.KeyOf(read))
	dietesting.NoError(t, err)
	if got.GetLabels()["v"] != "3" {
		t.Errorf("labels %v", got.GetLabels())
	}
}
