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
	"fmt"
	"slices"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/unstructured"
)

// countSpec is a named type of observer, which DieObserve takes as it does a
// literal.
type countSpec func(m *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie])

// A mutable die's DieObserve observes the die in place, as part of its root,
// and in the copies of its root.
func TestDieObserveOfAMutableDie(t *testing.T) {
	m := dieappsv1.DeploymentBlank.DieMutable()
	var log []string
	m.Spec().DieObserve(countSpec(func(spec *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie]) {
		log = append(log, fmt.Sprintf("%d to %d", c.Before.MinReadySeconds().Get(), c.After.MinReadySeconds().Get()))
		die.Root(spec).(*dieappsv1.DeploymentDieMut).Metadata().Labels().Set("ready", fmt.Sprint(spec.MinReadySeconds().Get()))
	}))
	m.Metadata().Name().Set("web") // not the spec
	m.Spec().MinReadySeconds().Set(3)
	stamped := m.DieImmutable().DieStamp(func(m *dieappsv1.DeploymentDieMut) { m.Spec().MinReadySeconds().Set(5) })
	if want := []string{"0 to 3", "3 to 5"}; !slices.Equal(log, want) {
		t.Errorf("observed %q, want %q", log, want)
	}
	if got, was := stamped.Metadata().Labels().At("ready"), m.Metadata().Labels().At("ready"); got != "5" || was != "3" {
		t.Errorf("labels %q of the stamp and %q of the die, want 5 and 3", got, was)
	}
}

// Unstructured dies have it too.
func TestDieObserveOfAnUnstructuredDie(t *testing.T) {
	calls := 0
	m := unstructured.Blank.DieMutable()
	m.DieObserve(func(m *unstructured.ObjectMut, c die.Change[*unstructured.Object]) { calls++ })
	m.SetName("web")
	if calls != 1 {
		t.Errorf("the observer was called %d times, want 1", calls)
	}
}
