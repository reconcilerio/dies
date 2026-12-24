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

// A Scope narrows the intent a patch is released from, for that patch: the
// die keeps all of its intent. Intent a scope leaves out is folded into the
// value the patch is made against, so the patch sends only what the scope
// keeps. A scope can be kept in a variable and passed to several releases:
//
//	status := die.Subresource("status")
//	body, err := die.ReleaseApplyPatch(d, status)
//
// Scopes passed together each narrow what the one before kept.
type Scope = base.Scope

// Only keeps the intent at and below the locations, such as
// d.Spec().Replicas(), which are within the die released. One of every element
// of a list map, or every entry of a map, by its AtEach, is of each there's
// intent for, such as d.Spec().Containers().AtEach().Image(). An element set
// whole is intent for the element, not for its fields.
func Only(at ...Located) Scope { return base.Only(at...) }

// Except keeps the intent but at and below the locations. One within a value
// written whole, such as an element that was set, is left out of it, but for an
// element's key, which identifies it, and within what is only sent whole, as an
// atomic value is by an apply, and a list by a merge patch: it's sent with the
// value it has.
func Except(at ...Located) Scope { return base.Except(at...) }

// Subresource keeps the intent for a subresource, such as "status", as the
// fields its type marks as served through it.
func Subresource(name string) Scope { return base.Subresource(name) }

// MainResource keeps the intent for the main resource, leaving out every
// subresource's.
func MainResource() Scope { return base.MainResource() }
