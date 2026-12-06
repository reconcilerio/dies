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
)

// Preheat returns a copy of an oven, set to a temperature.
func Preheat(o *OvenDie, temperature int32) (*OvenDie, error) {
	return o.DieStampE(func(m *OvenDieMut) error {
		return m.Spec().Temperature().Set(temperature)
	})
}

// Bake returns a copy of an oven with a dish on the rack at a level.
func Bake(o *OvenDie, level int32, dish string) (*OvenDie, error) {
	return o.DieStampE(func(m *OvenDieMut) error {
		return m.Spec().Racks().At(level).Dish().Set(dish)
	})
}

// Dinner returns a copy of an oven, preheated to a temperature, with each
// dish on the rack at its level, adding racks in the order of their levels.
func Dinner(oven *Oven, temperature int32, dishes map[int32]string) (*Oven, error) {
	o, err := OvenBlank.DieStampE(func(m *OvenDieMut) error {
		return m.DieFeed(oven)
	})
	if err == nil {
		o, err = Preheat(o, temperature)
	}
	for _, level := range slices.Sorted(maps.Keys(dishes)) {
		if err != nil {
			break
		}
		o, err = Bake(o, level, dishes[level])
	}
	if err != nil {
		return nil, err
	}
	return o.DieRelease(), nil
}
