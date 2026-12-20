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

package base

// Lineage is a die's identity, and the identity of the die it was made from,
// for tools that follow a die back through the dies it was made from, such
// as a debugger showing what a die was before the variable holding it was
// assigned:
//
//	x := d.DieStamp(func(m *DeploymentDieMut) {
//		m.Spec().Replicas().Set(3)
//	})
//
// m is a copy of d, so m's Source is d's ID; x is made from m as the stamp
// returns, so x's Source is m's ID.
//
// An identity is unique within the process, and means nothing outside it. It
// is the identity of a die's root: the dies within a root share it, and
// differ by where they are within it. A mutable die keeps its identity as
// it's written; an immutable die written to returns a new die, made from it.
type Lineage struct {
	// ID is the identity of the die's root.
	ID uint64
	// At is where the die is within its root, empty of a root.
	At Path
	// Source is the identity of the root the die's root was made from, as
	// a copy of it, or a view of it, as a jig is, or 0 of a root made from a
	// value, such as a blank or a decoded object.
	Source uint64
	// SourceAt is where in the source the die's root was made from: the
	// location of the die within another that was copied as a new root.
	SourceAt Path
}

// LineageOf returns a die's identity, and the identity of the die it was
// made from: see [Lineage].
func LineageOf(d Die) Lineage {
	r := mustRef(d)
	source, at := r.H.Source()
	return Lineage{ID: r.H.ID(), At: r.At, Source: source, SourceAt: at}
}
