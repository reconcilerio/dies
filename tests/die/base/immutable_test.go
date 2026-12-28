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
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
)

// An immutable copy keeps a root's intent, and is of the value as it was: it
// never sees a later write. That of a die within another, or of a jig, is a
// new root.
func TestImmutable(t *testing.T) {
	d := dieappsv1.DeploymentDieBlank.DieMutable()
	d.Spec().Replicas().Set(2)
	d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1")
	ps, ok := jigsv1.PodSpecableJig.MustHoldMut(d)
	if !ok {
		t.Fatal("no jig")
	}

	root, spec, jig := d.DieImmutable(), d.Spec().DieImmutable(), ps.DieImmutable()
	if !die.Immutable(d).Equal(root) {
		t.Error("die.Immutable of the die differs from its DieImmutable")
	}
	if got, want := die.Intent(root), die.Intent(d); got != want {
		t.Errorf("the root's intent is %q, want %q", got, want)
	}

	d.Spec().Replicas().Set(7)
	d.Spec().Template().Spec().Containers().At("app").Image().Set("app:2")
	if got := root.Spec().Replicas().Get(); got != 2 {
		t.Errorf("the root's copy has %d replicas, want 2", got)
	}
	if got := spec.Replicas().Get(); got != 2 {
		t.Errorf("the spec's copy has %d replicas, want 2", got)
	}
	if got := die.Root(spec); got != die.Die(spec) {
		t.Errorf("the spec's copy is within a %T, want a root", got)
	}
	if got := jig.Template().Spec().Containers().At("app").Image().Get(); got != "app:1" {
		t.Errorf("the jig's copy has image %q, want app:1", got)
	}
}

// Generic code has DieImmutable of any mutable die, and it is the opposite of
// DieMutable.
func TestImmutableOfAnyDie(t *testing.T) {
	d := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) { d.Spec().Replicas().Set(2) })
	if got := thereAndBack(d); !got.Equal(d) || got == d {
		t.Errorf("the copy's intent is %q, want a copy with %q", die.Intent(got), die.Intent(d))
	}
}

func thereAndBack[T any, D die.DieOf[T, D, M], M die.DieMutOf[T, D, M]](d D) D {
	return d.DieMutable().DieImmutable()
}
