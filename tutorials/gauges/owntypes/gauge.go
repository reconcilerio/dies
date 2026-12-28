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
	"reconciler.io/dies/v2/die"
)

// Gauge makes a Recipe of input.yaml, from the blank of its die, which
// types.go declares, and changes it. Each statement is a step: move the
// slider to see what it did. Change the types, or the recipe, and run it
// again.
func Gauge() {
	// the blank diegen generated for Recipe, of its kind's empty value
	blank := RecipeDieBlank

	// the recipe of input.yaml, read by its path, relative to gauge.go
	fed, err := die.FeedYAMLFile(blank, "input.yaml")
	if err != nil {
		panic(err)
	}

	m := fed.DieMutable()

	// double it
	m.Spec().Servings().Set(8)

	// the ingredients are a list map, keyed by name: an element is
	// written where it is, and a strategic merge patch sends it alone
	ingredients := m.Spec().Ingredients()
	ingredients.At("flour").Amount().Set("400g")
	ingredients.At("egg").Amount().Set("4")
	ingredients.At("milk").Amount().Set("600ml")

	// the status is a subresource: choose the status scope to see it apart
	m.Status().Rating().Set(5)
}
