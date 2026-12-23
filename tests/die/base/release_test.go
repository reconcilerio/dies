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
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// refed returns a mutable die of a die's value, in code generic over the die:
// a die's functions infer its types from its constraint.
func refed[T any, D die.DieOf[T, D, M], M die.DieMutOf[T, D, M]](t *testing.T, d D) M {
	t.Helper()
	var value *T = die.Release(d)
	m := d.DieMutable()
	dietesting.NoError(t, die.Feed(m, value))
	return m
}

func TestReleaseAndFeedInGenericCode(t *testing.T) {
	d := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) { m.Spec().Replicas().Set(3) })
	m := refed(t, d)
	if got := die.Release(m); got.Spec.Replicas == nil || *got.Spec.Replicas != 3 {
		t.Errorf("released %+v", got.Spec)
	}
	if intent := die.Intent(m); intent != "" {
		t.Errorf("a fed root has intent: %s", intent)
	}
	// a release is a copy
	*die.Release(m).Spec.Replicas = 5
	if got := m.Spec().Replicas().Get(); got != 3 {
		t.Errorf("a change to the released value changed the die: %d", got)
	}
}
