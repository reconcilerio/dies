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

import (
	"strings"
	"unicode"
)

// emitFuncs writes the functional methods of the handle type on, a list, list
// map or map, whose receiver is named r and whose All yields k and e pairs.
// Their functions take both, or, of a list map, whose elements have their
// keys, only e. They are generic, so that they are compiled only where they are
// called: see die/fields/funcs.go. The parameters of their functions are named,
// as editors name those of the function literal they complete.
func (pg *pkgGen) emitFuncs(r, on, k, e string, listMap bool) {
	f := pg.f
	key, elem := "key", "value"
	if strings.HasPrefix(e, "*") {
		elem = initial(e)
	}
	if k == "int" {
		key = "i"
		if elem == key {
			elem = "e"
		}
	}
	in, of := key+" "+k+", "+elem+" "+e, "each of All"
	if k == e {
		in = key + ", " + elem + " " + e
	}
	pred := "die.EntryPredicate[" + k + ", " + e + ", T]"
	if k == "int" {
		pred = "die.ItemPredicate[" + e + ", T]"
	}
	pass := func(string) string { return "fn" }
	reduce := "fn"
	if listMap {
		in, of = elem+" "+e, "each element"
		pred = "die.ElemPredicate[" + e + ", T]"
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
	method("Reduce[A any](initial A, fn func(acc A, "+in+") A) A", "ReduceSeq("+r+".All(), initial, "+reduce+")")
	f.p("")
	f.p("// Filter returns those of All that fn is true for, in order.")
	method("Filter[T struct{}](fn "+pred+") "+seq, "FilterSeq("+r+".All(), "+pass("bool")+")")
	f.p("")
	if listMap {
		f.p("// Find returns the first element that fn is true for, and whether there is")
		f.p("// one: if not, the die is nil.")
		f.p("func (%s *%s) Find[T struct{}](fn %s) (%s, bool) {", r, on, pred, e)
		f.p("	_, e, ok := die.FindSeq(%s.All(), %s)", r, pass("bool"))
		f.p("	return e, ok")
		f.p("}")
	} else {
		f.p("// Find returns the first of All that fn is true for, and whether there is one.")
		method("Find[T struct{}](fn "+pred+") ("+k+", "+e+", bool)", "FindSeq("+r+".All(), fn)")
	}
	f.p("")
	f.p("// Any reports whether fn is true for any of All.")
	method("Any[T struct{}](fn "+pred+") bool", "AnySeq("+r+".All(), "+pass("bool")+")")
	f.p("")
	f.p("// Every reports whether fn is true for every one of All.")
	method("Every[T struct{}](fn "+pred+") bool", "EverySeq("+r+".All(), "+pass("bool")+")")
}

// initial returns the first letter of a type's name, without its package, in
// lower case: c of *diecorev1.ContainerDie.
func initial(typ string) string {
	name := strings.TrimPrefix(typ[strings.LastIndex(typ, ".")+1:], "*")
	return string(unicode.ToLower([]rune(name)[0]))
}
