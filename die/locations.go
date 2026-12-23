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

// Values returns copies of the values at a location, those that are present:
// of one through every element of a list map, or every entry of a map, by its
// AtEach, the value in each that has one, in list or key order, and of any
// other, its value, or none if it's absent.
//
//	images := die.Values(podSpec.Containers().AtEach().Image()) // []string
//	ports := die.Values(podSpec.Containers().AtEach().Ports().AtEach()) // []corev1.ContainerPort
//
// A list is one value, so its Values are one slice: its Get returns its
// elements.
func Values[X any](l LocatedAs[X]) []X { return base.Values(l) }

// Locations returns what a location is of, of its type and within the same
// die: of one through every element of a list map, or every entry of a map, by
// its AtEach, the location in each there is, in list or key order, and of any
// other, itself. Those of a mutable die write to it. Unlike [Values], it has those absent too, which a
// write sets:
//
//	for _, policy := range die.Locations(podSpec.Containers().AtEach().ImagePullPolicy()) {
//		policy.Set(corev1.PullAlways)
//	}
//
// It is of the elements there are when it's called: an observer, registered
// with DieObserve, is of those added later too.
func Locations[L Located](l L) []L { return base.Locations(l) }
