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

	"k8s.io/apimachinery/pkg/types"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// An integer that a float64 can't hold gets to the server as it is by every
// kind of patch, locked or not.
func TestPatchesOfLargeIntegers(t *testing.T) {
	const was, large = int64(1<<53 + 1), int64(1<<53 + 3)
	set := func(v int64) func(*diecorev1.PodDieMut) {
		return func(d *diecorev1.PodDieMut) { d.Spec().TerminationGracePeriodSeconds().Set(v) }
	}
	raw := func(pt types.PatchType, data string) func(_, _ *diecorev1.PodDie) client.Patch {
		return func(_, _ *diecorev1.PodDie) client.Patch { return client.RawPatch(pt, []byte(data)) }
	}
	ctx := context.Background()
	for name, patch := range map[string]func(read, changed *diecorev1.PodDie) client.Patch{
		"MergeFrom":          func(a, b *diecorev1.PodDie) client.Patch { return client.MergeFrom(a, b) },
		"StrategicMergeFrom": func(a, b *diecorev1.PodDie) client.Patch { return client.StrategicMergeFrom(a, b) },
		"JSONPatchFrom":      func(a, b *diecorev1.PodDie) client.Patch { return client.JSONPatchFrom(a, b) },
		"Intent":             func(_, b *diecorev1.PodDie) client.Patch { return client.Intent(b) },
		"StrategicIntent":    func(_, b *diecorev1.PodDie) client.Patch { return client.StrategicIntent(b) },
		"JSONPatch": func(_, _ *diecorev1.PodDie) client.Patch {
			return client.JSONPatch().Test("/spec/terminationGracePeriodSeconds", was).Replace("/spec/terminationGracePeriodSeconds", large)
		},
		"apply": raw(types.ApplyPatchType, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"web"},"spec":{"terminationGracePeriodSeconds":9007199254740995}}`),
		"YAML":  raw(types.ApplyYAMLPatchType, "apiVersion: v1\nkind: Pod\nmetadata:\n  name: web\nspec:\n  terminationGracePeriodSeconds: 9007199254740995\n"),
	} {
		for _, locked := range []bool{false, true} {
			pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(pod(t, "web", set(was)))))
			read, err := pods.Get(ctx, client.ObjectKey{Namespace: "default", Name: "web"})
			dietesting.NoError(t, err)
			opts := []client.PatchOption{client.FieldOwner("a"), client.ForceOwnership}
			if locked {
				opts = append(opts, client.OptimisticLockOf(read))
			}
			got, err := pods.Patch(ctx, client.KeyOf(read), patch(read, read.DieStamp(set(large))), opts...)
			if err != nil {
				t.Errorf("%s, locked %t: %v", name, locked, err)
				continue
			}
			if v := got.Spec().TerminationGracePeriodSeconds().Get(); v != large {
				t.Errorf("%s, locked %t: patched to %d, not %d", name, locked, v, large)
			}
		}
	}
}
