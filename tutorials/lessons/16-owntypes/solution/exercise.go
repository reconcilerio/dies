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

package recipes

import (
	"errors"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"reconciler.io/dies/v2/die"
)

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

// Pancakes returns a recipe for pancakes, for 4: 200g of flour and 2 eggs.
func Pancakes() (*RecipeDie, error) {
	return RecipeBlank.DieStampE(func(m *RecipeDieMut) error {
		ingredients := m.Spec().Ingredients()
		return errors.Join(
			m.Metadata().Name().Set("pancakes"),
			m.Spec().Servings().Set(4),
			ingredients.At("flour").Amount().Set("200g"),
			ingredients.At("egg").Amount().Set("2"),
		)
	})
}

// Publish returns the requests that publish Pancakes with a rating: an
// apply of the recipe's main resource, and a merge patch of its status.
func Publish(rating int32) (recipe, status []byte, err error) {
	d, err := Pancakes()
	if err != nil {
		return nil, nil, err
	}
	d, err = d.DieStampE(func(m *RecipeDieMut) error {
		return m.Status().Rating().Set(rating)
	})
	if err != nil {
		return nil, nil, err
	}
	if recipe, err = die.ReleaseApplyPatch(d, die.MainResource()); err != nil {
		return nil, nil, err
	}
	if status, err = die.ReleaseMergePatch(d, die.Subresource("status")); err != nil {
		return nil, nil, err
	}
	return recipe, status, nil
}
