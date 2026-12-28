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
	"encoding/json"
	"testing"

	"reconciler.io/dies/v2/die"

	"reconciler.io/dies/tutorials/course/kitchen"
	"reconciler.io/dies/tutorials/internal/check"
	ovens "reconciler.io/dies/tutorials/lessons/17-foreign"
)

func TestForeign(t *testing.T) {
	oven := ovens.OvenDieBlank.DieStamp(func(m *ovens.OvenDieMut) {
		die.Feed(m, &kitchen.Oven{Spec: kitchen.OvenSpec{
			Temperature: 20,
			Racks:       []kitchen.Rack{{Level: 1}, {Level: 2, Dish: "bread"}},
		}})
	})

	t.Run("task 1: dies of another package's types", func(t *testing.T) {
		check.Equal(t, "The Oven blank should be of kind Oven.", ovens.OvenDieBlank.Kind().Get(), "Oven")
		// ovens.Oven is the kitchen's Oven, aliased: one import has the types
		// and their dies
		var _ *ovens.Oven = &kitchen.Oven{}
	})

	t.Run("task 2: using the dies", func(t *testing.T) {
		d := check.Call(t, func() *ovens.OvenDie { return ovens.Preheat(oven, 180) })
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The oven Preheat returns should be at 180.", d.Spec().Temperature().Get(), int32(180))
		check.Equal(t, "It should keep its bread.", len(d.Spec().Racks().Get()), 2, "stamp the oven you're given.")
	})

	t.Run("task 3: metadata for markers the library hasn't", func(t *testing.T) {
		// written as Go values, as the racks have no accessors by level until
		// they're a list map
		m := oven.DieMutable()
		die.Tare(m)
		die.StampValue(m, func(o *kitchen.Oven) { o.Spec.Racks[1].Dish = "cake" })
		b, err := check.Call2(t, func() ([]byte, error) { return die.ReleaseApplyPatch(m) })
		check.NoError(t, "Releasing an apply of the oven should succeed.", err)
		var apply kitchen.Oven
		check.NoError(t, "The apply should be an oven's JSON.", json.Unmarshal(b, &apply))
		check.DeepEqual(t, "An apply that changes the dish on rack 2 should send only that rack, not rack 1.", apply.Spec.Racks,
			[]kitchen.Rack{{Level: 2, Dish: "cake"}},
			"declare `type _ = kitchen.OvenSpec`, with the marker +die:field:name=racks,listType=map,listMapKey=level above it: then an apply sends each rack that changed by its level, rather than the whole list.")
	})

	t.Run("task 4: the list map", func(t *testing.T) {
		d := check.Call(t, func() *ovens.OvenDie { return ovens.Bake(oven, 1, "pie") })
		check.Todo(t, 4, d != nil)
		check.DeepEqual(t, "The oven Bake returns should have pie on rack 1, and bread on rack 2.", d.Spec().Racks().Get(),
			[]kitchen.Rack{{Level: 1, Dish: "pie"}, {Level: 2, Dish: "bread"}},
			"with the racks a list map, m.Spec().Racks().At(level) is the rack at that level.")
	})

	t.Run("task 5: dinner", func(t *testing.T) {
		given := &kitchen.Oven{Spec: kitchen.OvenSpec{
			Temperature: 20,
			Racks:       []kitchen.Rack{{Level: 1}, {Level: 2, Dish: "bread"}},
		}}
		got := check.Call(t, func() *kitchen.Oven {
			return ovens.Dinner(given, 200, map[int32]string{4: "potatoes", 1: "roast", 3: "pie"})
		})
		check.Todo(t, 5, got != nil)
		check.Equal(t, "The oven Dinner returns should be at 200.", got.Spec.Temperature, int32(200),
			"feed the oven to a die, ovens.OvenDieBlank.DieStamp(…) with die.Feed(m, oven), then Preheat it, of task 2.")
		check.DeepEqual(t, "The oven Dinner returns should have roast on rack 1, bread on 2, then pie on 3 and potatoes on 4.", got.Spec.Racks,
			[]kitchen.Rack{{Level: 1, Dish: "roast"}, {Level: 2, Dish: "bread"}, {Level: 3, Dish: "pie"}, {Level: 4, Dish: "potatoes"}},
			"Bake, of task 4, each dish, in the order of the levels, slices.Sorted(maps.Keys(dishes)): it adds a rack that isn't there to the end.")
		check.Equal(t, "The oven given to Dinner should still be at 20.", given.Spec.Temperature, int32(20),
			"a die feeds a copy of the oven, and die.Release returns another.")
	})
}
