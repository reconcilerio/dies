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
// to, keeping its intent: see [base.Rebase].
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
