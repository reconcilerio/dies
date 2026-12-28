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
	"reconciler.io/dies/v2/die/base"
)

// A stamp's result is made from the mutable die its fn was passed, which is
// a copy of the die stamped.
func TestLineageOfAStamp(t *testing.T) {
	d := dieappsv1.DeploymentDieBlank
	var m *dieappsv1.DeploymentDieMut
	x := d.DieStamp(func(mut *dieappsv1.DeploymentDieMut) {
		m = mut
		m.Spec().Replicas().Set(3)
	})
	dl, ml, xl := base.LineageOf(d), base.LineageOf(m), base.LineageOf(x)
	if dl.ID == 0 || dl.Source != 0 {
		t.Errorf("a blank is a root of its own: %+v", dl)
	}
	if ml.ID == dl.ID || ml.Source != dl.ID {
		t.Errorf("the stamp's mutable die is a copy of the blank, %d: %+v", dl.ID, ml)
	}
	if xl.ID == ml.ID || xl.Source != ml.ID {
		t.Errorf("the stamp's result is made from its mutable die, %d: %+v", ml.ID, xl)
	}
	if again := base.LineageOf(d); again.ID != dl.ID {
		t.Errorf("a die keeps its identity: %d, then %d", dl.ID, again.ID)
	}
}

// The dies within a root share its identity, by where they are; a copy of
// one is a new root, made from the root, at where it was.
func TestLineageWithinARoot(t *testing.T) {
	m := dieappsv1.DeploymentDieBlank.DieMutable()
	root := base.LineageOf(m)
	spec := base.LineageOf(m.Spec())
	if spec.ID != root.ID || spec.At.String() != ".spec" {
		t.Errorf("a child is of its root, %d, at .spec: %+v", root.ID, spec)
	}
	m.Spec().Replicas().Set(3)
	if after := base.LineageOf(m); after.ID != root.ID {
		t.Errorf("a mutable die keeps its identity as it's written: %d, then %d", root.ID, after.ID)
	}
	c := base.LineageOf(die.DeepCopy(m.Spec()))
	if c.ID == root.ID || c.Source != root.ID || len(c.At) != 0 || c.SourceAt.String() != ".spec" {
		t.Errorf("a copy of a child is a root made from its root, %d, at .spec: %+v", root.ID, c)
	}
}

// An immutable die written to returns a new die, made from it; a die's base
// is made from it too.
func TestLineageOfImmutableWrites(t *testing.T) {
	d := dieappsv1.DeploymentDieBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Spec().Replicas().Set(3)
	})
	tared := die.Tare(d)
	if l := base.LineageOf(tared); l.Source != base.LineageOf(d).ID {
		t.Errorf("a tared die is made from the die: %+v", l)
	}
	if l := base.LineageOf(die.Base(d)); l.Source != base.LineageOf(d).ID {
		t.Errorf("a die's base is made from the die: %+v", l)
	}
}
