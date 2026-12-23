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

package ovens

import (
	"maps"
	"slices"

	"reconciler.io/dies/v2/die"
)

/*mentor:stub
// TODO(3): the kitchen library doesn't say its racks are a list map, keyed
// by level: say so, with metadata on kitchen.OvenSpec.
*/
/*mentor:end*/

// Preheat returns a copy of an oven, set to a temperature.
func Preheat(o *OvenDie, temperature int32) *OvenDie {
	/*mentor:stub
	// TODO(2): set the oven's temperature.
	return nil
	*/
	return o.DieStamp(func(m *OvenDieMut) {
		m.Spec().Temperature().Set(temperature)
	})
	/*mentor:end*/
}

// Bake returns a copy of an oven with a dish on the rack at a level.
func Bake(o *OvenDie, level int32, dish string) *OvenDie {
	/*mentor:stub
	// TODO(4): set the dish of the rack at the level.
	return nil
	*/
	return o.DieStamp(func(m *OvenDieMut) {
		m.Spec().Racks().At(level).Dish().Set(dish)
	})
	/*mentor:end*/
}

// Dinner returns a copy of an oven, preheated to a temperature, with each
// dish on the rack at its level, adding racks in the order of their levels.
func Dinner(oven *Oven, temperature int32, dishes map[int32]string) (*Oven, error) {
	/*mentor:stub
	// TODO(5): feed the oven to a die, preheat it, and bake each dish, with
	// your functions above, then release it.
	return nil, nil
	*/
	d, err := die.StampE(OvenBlank, func(m *OvenDieMut) error {
		return die.Feed(m, oven)
	})
	if err != nil {
		return nil, err
	}
	o := Preheat(d, temperature)
	for _, level := range slices.Sorted(maps.Keys(dishes)) {
		o = Bake(o, level, dishes[level])
	}
	return die.Release(o), nil
	/*mentor:end*/
}
