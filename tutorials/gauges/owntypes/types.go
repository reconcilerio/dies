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

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// The gauge's own types, marked for dies: mentor generates their dies, beside
// them, before each run. Add a field, mark it, and run the gauge: gauge.go
// can use it at once. Lesson 16 explains each marker.

// +die:object:apiVersion=kitchen.example.dev/v1,kind=Recipe
// +kubebuilder:subresource:status

// Recipe is a dish, and what it takes to make it.
type Recipe struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   RecipeSpec   `json:"spec,omitempty"`
	Status RecipeStatus `json:"status,omitempty"`
}

// +die
type RecipeSpec struct {
	Servings int32 `json:"servings,omitempty"`
	// +listType=map
	// +listMapKey=name
	Ingredients []Ingredient `json:"ingredients,omitempty"`
}

// +die
type Ingredient struct {
	Name   string `json:"name"`
	Amount string `json:"amount,omitempty"`
}

// +die
type RecipeStatus struct {
	Rating int32 `json:"rating,omitempty"`
}
