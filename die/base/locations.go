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

import (
	"reconciler.io/dies/v2/die/internal/core"
)

// Path is a location in an object's wire schema: a sequence of steps, such
// as .spec.template.spec.containers[name=app].
type Path = core.Path

// Located is anything that identifies a location within a root die: a [Path],
// a die or a handle.
type Located = core.Located

// LocatedAs is a location of a value of type X: a die for X, or a handle to
// a leaf of type X.
//
// It is an interface type literal, rather than a type of its own, so that
// the bases, of the pointer type P of a die's value rather than of the value
// type, have it as interface{ Located; DieValue(P) }: the same type, where P
// is *X.
type LocatedAs[X any] = interface {
	Located
	DieValue(*X)
}

// LocatedAsPtr is [LocatedAs] by the pointer type P of the value:
// LocatedAsPtr[*X] is LocatedAs[X]. Generic code of the pointer type takes
// it, as the bases and the field tables do, so that Go, which compiles a
// generic function once for each shape of its type arguments, every pointer
// type being one shape and every struct its own, compiles it once for every
// die rather than once for each.
type LocatedAsPtr[P any] = interface {
	Located
	DieValue(P)
}
