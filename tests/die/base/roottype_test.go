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

package base_test

import (
	"reflect"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
)

// The root type of a die is of its root's value, whether the die is a root,
// within another, or within a jig, which is a root of its own type.
func TestRootType(t *testing.T) {
	d := dieappsv1.DeploymentDieBlank.DieMutable()
	ps, ok := jigsv1.PodSpecableJig.MustHoldMut(d)
	if !ok {
		t.Fatal("no jig")
	}
	for name, tt := range map[string]struct {
		d    die.Die
		want reflect.Type
	}{
		"a root":          {dieappsv1.DeploymentDieBlank, reflect.TypeFor[dieappsv1.Deployment]()},
		"a die":           {d.Spec().Template().Spec(), reflect.TypeFor[dieappsv1.Deployment]()},
		"a copy of a die": {die.DeepCopy(d.Spec().Template().Spec()), reflect.TypeFor[diecorev1.PodSpec]()},
		"a zero die":      {new(dieappsv1.DeploymentDie), reflect.TypeFor[dieappsv1.Deployment]()},
		"a jig's die":     {ps.Template().Spec(), reflect.TypeFor[jigsv1.PodSpecable]()},
	} {
		if got := die.RootType(tt.d); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}

// A location within a die of another type is refused, rather than silently
// matching nothing, whether it is a die or a handle.
func TestLocationsOfAnotherTypeAreRefused(t *testing.T) {
	d := dieappsv1.DeploymentDieBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) { m.Spec().Replicas().Set(3) })
	for name, l := range map[string]die.Located{
		"a root":         diecorev1.PodDieBlank,
		"a die":          diecorev1.PodDieBlank.Spec(),
		"a mutable die":  diecorev1.PodDieBlank.DieMutable().Spec(),
		"a handle":       diecorev1.PodDieBlank.Spec().NodeName(),
		"a list of dies": diecorev1.PodDieBlank.Spec().Containers(),
	} {
		t.Run(name, func(t *testing.T) {
			panicsWith(t, "is within v1.Pod, not v1.Deployment", func() {
				_, _ = die.ReleaseApplyPatch(d, die.Only(l))
			})
		})
	}
	// of its own type, or a bare path, which has none, it isn't
	for _, l := range []die.Located{d.Spec(), dieappsv1.DeploymentDieBlank.Spec().Replicas(), d.Spec().DiePath()} {
		if _, err := die.ReleaseApplyPatch(d, die.Only(l)); err != nil {
			t.Error(err)
		}
	}
}
