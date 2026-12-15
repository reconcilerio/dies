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

package ovens_test

import (
	"testing"

	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/course/kitchen"
	"reconciler.io/dies/tutorials/internal/check"
	ovens "reconciler.io/dies/tutorials/lessons/17-foreign"
)

func TestForeign(t *testing.T) {
	oven, err := ovens.OvenBlank.DieStamp(func(m *ovens.OvenDieMut) error {
		return m.DieFeed(&kitchen.Oven{Spec: kitchen.OvenSpec{
			Temperature: 20,
			Racks:       []kitchen.Rack{{Level: 1}, {Level: 2, Dish: "bread"}},
		}})
	})
	dietesting.NoError(t, err)

	t.Run("task 1: dies of another package's types", func(t *testing.T) {
		check.Equal(t, "The Oven blank should be of kind Oven.", ovens.OvenBlank.Kind().Get(), "Oven")
		// ovens.Oven is the kitchen's Oven, aliased: one import has the types
		// and their dies
		var _ *ovens.Oven = &kitchen.Oven{}
	})

	t.Run("task 2: using the dies", func(t *testing.T) {
		d, err := check.Call2(t, func() (*ovens.OvenDie, error) { return ovens.Preheat(oven, 180) })
		check.NoError(t, "Preheat should succeed.", err)
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The oven Preheat returns should be at 180.", d.Spec().Temperature().Get(), int32(180))
		check.Equal(t, "It should keep its bread.", len(d.Spec().Racks().Get()), 2, "stamp the oven you're given.")

		_, err = check.Call2(t, func() (*ovens.OvenDie, error) { return ovens.Preheat(check.Failing(oven), 180) })
		check.Propagated(t, "When its write fails, Preheat should return the error.", err,
			"return what DieStamp returns: the stamped die, or the error your function returned.")
	})

	t.Run("task 3: metadata for markers the library hasn't", func(t *testing.T) {
		twice := &kitchen.Oven{Spec: kitchen.OvenSpec{Racks: []kitchen.Rack{{Level: 1}, {Level: 1}}}}
		_, err := check.Call2(t, func() (*ovens.OvenDie, error) {
			return ovens.OvenBlank.DieStamp(func(m *ovens.OvenDieMut) error { return m.DieFeed(twice) })
		})
		check.True(t, "An oven with two racks at level 1 should be refused.", err != nil,
			"declare `type _ = kitchen.OvenSpec`, with the marker +die:field:name=racks,listType=map,listMapKey=level above it.")
	})

	t.Run("task 4: the list map", func(t *testing.T) {
		d, err := check.Call2(t, func() (*ovens.OvenDie, error) { return ovens.Bake(oven, 1, "pie") })
		check.NoError(t, "Bake should succeed.", err)
		check.Todo(t, 4, d != nil)
		check.DeepEqual(t, "The oven Bake returns should have pie on rack 1, and bread on rack 2.", d.Spec().Racks().Get(),
			[]kitchen.Rack{{Level: 1, Dish: "pie"}, {Level: 2, Dish: "bread"}},
			"with the racks a list map, m.Spec().Racks().At(level) is the rack at that level.")

		_, err = check.Call2(t, func() (*ovens.OvenDie, error) { return ovens.Bake(check.Failing(oven), 1, "pie") })
		check.Propagated(t, "When its write fails, Bake should return the error.", err,
			"return the error of the dish's write, from the function you give DieStamp.")
	})

	t.Run("task 5: dinner", func(t *testing.T) {
		given := &kitchen.Oven{Spec: kitchen.OvenSpec{
			Temperature: 20,
			Racks:       []kitchen.Rack{{Level: 1}, {Level: 2, Dish: "bread"}},
		}}
		got, err := check.Call2(t, func() (*kitchen.Oven, error) {
			return ovens.Dinner(given, 200, map[int32]string{4: "potatoes", 1: "roast", 3: "pie"})
		})
		check.NoError(t, "Dinner should succeed.", err)
		check.Todo(t, 5, got != nil)
		check.Equal(t, "The oven Dinner returns should be at 200.", got.Spec.Temperature, int32(200),
			"feed the oven to a die, ovens.OvenBlank.DieStamp(…) with m.DieFeed(oven), then Preheat it, of task 2.")
		check.DeepEqual(t, "The oven Dinner returns should have roast on rack 1, bread on 2, then pie on 3 and potatoes on 4.", got.Spec.Racks,
			[]kitchen.Rack{{Level: 1, Dish: "roast"}, {Level: 2, Dish: "bread"}, {Level: 3, Dish: "pie"}, {Level: 4, Dish: "potatoes"}},
			"Bake, of task 4, each dish, in the order of the levels, slices.Sorted(maps.Keys(dishes)): it adds a rack that isn't there to the end.")
		check.Equal(t, "The oven given to Dinner should still be at 20.", given.Spec.Temperature, int32(20),
			"a die feeds a copy of the oven, and DieRelease returns another.")

		twice := &kitchen.Oven{Spec: kitchen.OvenSpec{Racks: []kitchen.Rack{{Level: 1}, {Level: 1}}}}
		_, err = check.Call2(t, func() (*kitchen.Oven, error) { return ovens.Dinner(twice, 200, map[int32]string{1: "roast"}) })
		check.True(t, "Dinner of an oven with two racks at level 1 should return an error.", err != nil,
			"the die refuses the oven, so the feed fails: return its error, before going on.")
	})
}
