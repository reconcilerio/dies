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

import (
	"reflect"

	"reconciler.io/dies/v2/die/base"
)

// What a die does that isn't a method of it, as every method of a die is
// compiled for each die type: what dies do less often, or what only some
// code needs.

// FieldInfo is a field a die manages, as a location within it.
type FieldInfo = base.FieldInfo

// Has reports whether a die's value is present. A root is always present.
func Has(d Die) bool { return base.Has(d) }

// Intent describes the intent a die records, one operation per line: see
// [base.Intent].
func Intent(d Die) string { return base.Intent(d) }

// Root returns the root die a die is within, sharing its state, such as the
// *DeploymentDie a pod spec is within, or the die itself for a root. Assert
// it as a type, or as metav1.Object for an object's identity whatever its
// type:
//
//	namespace := die.Root(d).(metav1.Object).GetNamespace()
//
// A handle's root is its DieRoot.
func Root(d Die) Die { return base.Root(d) }

// RootType returns the type of the root value a die is within, such as
// Deployment for a die within a Deployment. A handle's is its DieRootType.
func RootType(d Die) reflect.Type { return base.RootType(d) }

// DeepCopy returns an independent copy of a die, immutable or mutable as the
// die is: neither sees the other's writes. The copy of a root keeps its
// intent; that of a die within another, or presented by a jig, is a new root
// holding its current value. It is cheap: see [base.DeepCopy].
func DeepCopy[D Die](d D) D { return base.DeepCopy(d) }

// Immutable returns an immutable copy of a mutable die: of a root, its value
// and intent; of a die within another, or presented by a jig, a new root
// holding its current value. Later writes to the die never reach the copy. It is
// the die's DieImmutable, as a function.
func Immutable[D base.ImmutableDie, M interface {
	base.MutableDie
	DieReadOnly() D
}](m M) D {
	return base.Immutable(m)
}

// Fields returns the fields a die manages, in order, as locations within it.
func Fields(d Die) []FieldInfo { return base.Fields(d) }

// Tare folds a die's intent into its base, so that its current value is the
// value later writes are measured from. Of an immutable die it returns a new
// die; a mutable die is tared in place, and returned: see [base.Tare].
func Tare[D Die](d D) D { return base.Tare(d) }

// Base returns a new root die of the value a root die's intent is over,
// without its intent: see [base.Base].
func Base[D Die](d D) D { return base.Base(d) }

// ObserverInfo describes an observer of a die: where it was registered, what
// it observes, how many times it has been called, and whether it is running.
type ObserverInfo = base.ObserverInfo

// Observers returns the observers of the root a die is within, in the order
// they were registered: see [base.Observers].
func Observers(d Die) []ObserverInfo { return base.Observers(d) }

// Clear records that a mutable die's value is absent: null in patches, or a
// removed element. On a root it resets to the zero value.
func Clear(m MutableDie) { base.Clear(m) }

// Rebase replaces a mutable root die's value with a copy of what r points
// to, keeping its intent: see [base.Rebase]. It returns an error if the intent
// doesn't fit the value, which only an unstructured value's may not.
func Rebase[P any](m interface {
	MutableDie
	DieValue(P)
}, r P) error {
	return base.Rebase(m, r)
}

// Replace replaces a mutable die's value with a copy of src's, of a die or
// handle of any root, as intent: see [base.Replace].
//
//	die.Replace(current.AggregationRule(), desired.AggregationRule())
func Replace[P any](m interface {
	MutableDie
	DieValue(P)
}, src base.LocatedAsPtr[P]) {
	base.Replace(m, src)
}
