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

package main

// emitFuncs writes the functional methods of the handle type on, a list, list
// map or map, whose receiver is named r and whose All yields k and e pairs.
// Their functions take both, or, of a list map, whose elements have their
// keys, only e. They are generic, so that they are compiled only where they are
// called: see die/fields/funcs.go.
func (pg *pkgGen) emitFuncs(r, on, k, e string, listMap bool) {
	f := pg.f
	in, of := k+", "+e, "each of All"
	pass := func(string) string { return "fn" }
	reduce := "fn"
	if listMap {
		in, of = e, "each element"
		pass = func(result string) string {
			return "func(_ " + k + ", e " + e + ") " + result + " { return fn(e) }"
		}
		reduce = "func(a A, _ " + k + ", e " + e + ") A { return fn(a, e) }"
	}
	seq := f.use("iter") + ".Seq2[" + k + ", " + e + "]"
	method := func(sig, call string) { f.p("func (%s *%s) %s { return die.%s }", r, on, sig, call) }
	f.p("")
	f.p("// Map returns fn's result for %s, in order.", of)
	method("Map[R any](fn func("+in+") R) []R", "MapSeq("+r+".All(), "+pass("R")+")")
	f.p("")
	f.p("// Reduce calls fn for %s, in order, with its last result, or", of)
	f.p("// initial at first, and returns the last.")
	method("Reduce[A any](initial A, fn func(A, "+in+") A) A", "ReduceSeq("+r+".All(), initial, "+reduce+")")
	f.p("")
	f.p("// Filter returns those of All that fn is true for, in order.")
	method("Filter[B ~bool](fn func("+in+") B) "+seq, "FilterSeq("+r+".All(), "+pass("B")+")")
	f.p("")
	if listMap {
		f.p("// Find returns the first element that fn is true for, and whether there is")
		f.p("// one: if not, the die is nil.")
		f.p("func (%s *%s) Find[B ~bool](fn func(%s) B) (%s, bool) {", r, on, in, e)
		f.p("	_, e, ok := die.FindSeq(%s.All(), %s)", r, pass("B"))
		f.p("	return e, ok")
		f.p("}")
	} else {
		f.p("// Find returns the first of All that fn is true for, and whether there is one.")
		method("Find[B ~bool](fn func("+in+") B) ("+k+", "+e+", bool)", "FindSeq("+r+".All(), fn)")
	}
	f.p("")
	f.p("// Any reports whether fn is true for any of All.")
	method("Any[B ~bool](fn func("+in+") B) bool", "AnySeq("+r+".All(), "+pass("B")+")")
	f.p("")
	f.p("// Every reports whether fn is true for every one of All.")
	method("Every[B ~bool](fn func("+in+") B) bool", "EverySeq("+r+".All(), "+pass("B")+")")
}
