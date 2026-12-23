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

package fields

import "iter"

// The functional methods of list, list map and map handles: Map, Reduce,
// Filter, Find, Any and Every. Each declared handle type has them, over the
// functions here, called with what its All returns. A list map's call fn with
// only the element's die, which has its key; a list's and a map's with the
// index or key too, which their elements don't have. They are generic methods,
// as Go compiles one where it is called, for what it is called with, and an
// ordinary method for every handle type there is, called or not. That's why
// those that take a predicate have a type parameter, T, that only their
// predicate's type has, such as die.ElemPredicate: it is inferred, as only one
// type satisfies its constraint, so they are called as if they had none.
//
// An interface can't have generic methods, so [List], [ListMap] and [Map]
// don't have them: generic code calls the functions with what All returns. They
// also take what Filter returns, to do more with it:
//
//	images := fields.MapSeq(d.Containers().Filter(hasProbe), imageOf)

// MapSeq returns fn's result for each pair of seq, in order.
func MapSeq[K, V, R any](seq iter.Seq2[K, V], fn func(K, V) R) []R {
	var out []R
	for k, v := range seq {
		out = append(out, fn(k, v))
	}
	return out
}

// ReduceSeq returns the last result of fn, which is called for each pair of
// seq, in order, with its result for the one before, or initial for the first.
func ReduceSeq[K, V, A any](seq iter.Seq2[K, V], initial A, fn func(A, K, V) A) A {
	for k, v := range seq {
		initial = fn(initial, k, v)
	}
	return initial
}

// FilterSeq returns the pairs of seq that fn is true for, in order. It calls fn
// as they are ranged over.
func FilterSeq[K, V any](seq iter.Seq2[K, V], fn func(K, V) bool) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		for k, v := range seq {
			if fn(k, v) && !yield(k, v) {
				return
			}
		}
	}
}

// FindSeq returns the first pair of seq that fn is true for, and whether there
// is one.
func FindSeq[K, V any](seq iter.Seq2[K, V], fn func(K, V) bool) (k K, v V, ok bool) {
	for k, v := range seq {
		if fn(k, v) {
			return k, v, true
		}
	}
	return k, v, false
}

// AnySeq reports whether fn is true for a pair of seq.
func AnySeq[K, V any](seq iter.Seq2[K, V], fn func(K, V) bool) bool {
	_, _, ok := FindSeq(seq, fn)
	return ok
}

// EverySeq reports whether fn is true for every pair of seq, as it is if there
// are none.
func EverySeq[K, V any](seq iter.Seq2[K, V], fn func(K, V) bool) bool {
	for k, v := range seq {
		if !fn(k, v) {
			return false
		}
	}
	return true
}
