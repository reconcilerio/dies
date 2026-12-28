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
	"reconciler.io/dies/v2/die"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// A copy is of the die's own type, and so immutable or mutable as it is,
// even of a die held as a die of any type.
func TestDeepCopyIsOfTheSameType(t *testing.T) {
	for name, d := range map[string]die.Die{
		"immutable":    dieappsv1.DeploymentDieBlank,
		"mutable":      dieappsv1.DeploymentDieBlank.DieMutable(),
		"a child":      dieappsv1.DeploymentDieBlank.DieMutable().Spec(),
		"unstructured": dieunstructured.BlankFor("v1", "Pod").DieMutable(),
	} {
		c := die.DeepCopy(d)
		if c == d || reflect.TypeOf(c) != reflect.TypeOf(d) {
			t.Errorf("%s: the copy is a %T, the same die: %t; want another %T", name, c, c == d, d)
		}
		if die.Root(c) != c {
			t.Errorf("%s: the copy isn't a root", name)
		}
	}
}

// A copy of a root keeps its intent, that of a die within another doesn't,
// and neither the copy nor the die sees the other's writes.
func TestDeepCopyIsIndependent(t *testing.T) {
	d := dieappsv1.DeploymentDieBlank.DieMutable()
	d.Spec().Replicas().Set(1)
	root, spec := die.DeepCopy(d), die.DeepCopy(d.Spec())
	if got, want := die.Intent(root), die.Intent(d); got != want {
		t.Errorf("the root's copy has intent %q, want %q", got, want)
	}
	if got := die.Intent(spec); got != "" {
		t.Errorf("the spec's copy has intent %q, want none", got)
	}
	d.Spec().Replicas().Set(2)
	root.Spec().Replicas().Set(3)
	spec.Replicas().Set(4)
	if a, b, c := d.Spec().Replicas().Get(), root.Spec().Replicas().Get(), spec.Replicas().Get(); a != 2 || b != 3 || c != 4 {
		t.Errorf("replicas %d, %d and %d, want 2, 3 and 4", a, b, c)
	}
}
