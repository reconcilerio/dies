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

package die

import "reconciler.io/dies/v2/die/base"

// Observe returns a copy of an immutable root die observed: fn is called
// after each change to a die derived from it, such as within its DieStamp, as
// [ObserveMut] calls it. It panics on a die within another, or a jig: observe
// a part of an immutable root within a stamp of the root. See [base.Observe].
//
//	observed := die.Observe(DeploymentDieBlank, func(m *DeploymentDieMut, c die.Change[*DeploymentDie]) { ... })
func Observe[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]](d D, fn func(m M, c Change[D])) D {
	return base.Observe(d, fn)
}

// ObserveMut observes a mutable die: fn is called after each mutation that
// changes its value, with the die, mutable, as the mutation left it, so fn may
// write to it, and the change, as immutable dies. The observer is kept by the
// dies derived from the die. It is a mutable die's DieObserve, for generic
// code. See [base.ObserveMut].
//
//	die.ObserveMut(m.Spec(), func(spec *DeploymentSpecDieMut, c die.Change[*DeploymentSpecDie]) {
//		replicas := c.After.Replicas()
//		spec.Paused().Set(replicas.Has() && replicas.Get() == 0)
//	})
func ObserveMut[D base.ImmutableDie, M interface {
	base.MutableDie
	DieReadOnly() D
}](m M, fn func(m M, c Change[D])) {
	base.ObserveMut(m, fn)
}

// ObserveAt observes a mutable die at target, a location within it: a die
// within it, or a handle, such as a field's or a list map's. After each
// mutation that changes the target, fn is called with a mutable handle to it,
// within the die as the mutation left it, and the change, as LI, the target's
// immutable form, its DieReadOnly: as it was when the observer last saw it, and
// now. The handle's DieRoot is the changed die, so fn may write anywhere in it.
// It is a mutable die's DieObserveAt, for generic code.
//
// A function of a handle and its change, such as one that keeps a resource's
// conditions, observes dies of any type that have that location:
//
//	die.ObserveAt(widget, widget.Status().Conditions(), readyConditions.Observe)
//
// It is [ObserveMut] for a location within the die, and behaves as it does:
// the observer is kept by the dies derived from the die, cascades, settles
// and is held within an atomic stamp. Observe an immutable die within a stamp
// of its root. It panics if the target is of another die, such as the one that
// the die is a copy of.
func ObserveAt[L interface {
	Located
	DieReadOnly() LI
}, LI any](m MutableDie, target L, fn func(l L, c Change[LI])) {
	base.ObserveAt(m, target, fn)
}
