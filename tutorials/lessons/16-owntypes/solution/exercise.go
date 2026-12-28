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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"reconciler.io/dies/v2/die"
)

/*mentor:stub
// Recipe is a dish, and what it takes to make it.
//
// TODO(1): mark Recipe for an object's die, of kitchen.example.dev/v1 and
// kind Recipe, and mark each of the types below for a die.
// TODO(3): give Recipe a status subresource.
type Recipe struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   RecipeSpec   `json:"spec,omitempty"`
	Status RecipeStatus `json:"status,omitempty"`
}

type RecipeSpec struct {
	Servings int32 `json:"servings,omitempty"`
	// TODO(2): make the ingredients a list map, keyed by name.
	Ingredients []Ingredient `json:"ingredients,omitempty"`
}

type Ingredient struct {
	Name   string `json:"name"`
	Amount string `json:"amount,omitempty"`
}

type RecipeStatus struct {
	Rating int32 `json:"rating,omitempty"`
}
*/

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

/*mentor:end*/

// Pancakes returns a recipe for pancakes, for 4: 200g of flour and 2 eggs.
func Pancakes() *RecipeDie {
	/*mentor:stub
	// TODO(4): stamp the blank, once its dies are generated.
	return nil
	*/
	return RecipeDieBlank.DieStamp(func(m *RecipeDieMut) {
		m.Metadata().Name().Set("pancakes")
		m.Spec().Servings().Set(4)
		ingredients := m.Spec().Ingredients()
		ingredients.At("flour").Amount().Set("200g")
		ingredients.At("egg").Amount().Set("2")
	})
	/*mentor:end*/
}

// Publish returns the requests that publish Pancakes with a rating: an
// apply of the recipe's main resource, and a merge patch of its status.
func Publish(rating int32) (recipe, status []byte, err error) {
	/*mentor:stub
	// TODO(5): rate your pancakes, and release each request with a scope.
	return nil, nil, nil
	*/
	d := Pancakes().DieStamp(func(m *RecipeDieMut) {
		m.Status().Rating().Set(rating)
	})
	if recipe, err = die.ReleaseApplyPatch(d, die.MainResource()); err != nil {
		return nil, nil, err
	}
	if status, err = die.ReleaseMergePatch(d, die.Subresource("status")); err != nil {
		return nil, nil, err
	}
	return recipe, status, nil
	/*mentor:end*/
}
