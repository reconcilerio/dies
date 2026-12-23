## Task 1: Foreign types: one package marker

A package of dies for another package's types is one marker, on the package clause in `doc.go`: `+die:types:package=` and the import path.

## Task 1: Marker, blank line, doc

`// +die:types:package=reconciler.io/dies/tutorials/course/kitchen`, then a blank line, then the package's doc comment, above `package ovens`.

## Task 2: Generated dies are yours

The generated dies are your package's, as your own types' were in lesson 16: `Preheat` stamps the oven it's given.

## Task 2: Stamp the oven

`return o.DieStamp(func(m *OvenDieMut) { m.Spec().Temperature().Set(temperature) })`.

## Task 3: Mark what you can't edit

You can't add comments to the library's types. Metadata is a declaration of the blank identifier, which adds markers to a type without declaring anything; `+die:field` marks one of its fields, by its JSON name.

## Task 3: Metadata on the blank identifier

```go
import "reconciler.io/dies/tutorials/course/kitchen"

// +die:field:name=racks,listType=map,listMapKey=level
type _ = kitchen.OvenSpec
```

## Task 4: Racks become a list map

With the racks a list map, of task 3, `At(level)` is the rack at a level, as a die. `Bake` stamps the oven, as `Preheat` does.

## Task 4: Index by level

`return m.Spec().Racks().At(level).Dish().Set(dish)`.

## Task 5: Same type, so it feeds

Your package's `Oven` is the kitchen's, so a die feeds it as it is: `d, err := die.StampE(OvenBlank, func(m *OvenDieMut) error { return die.Feed(m, oven) })`, and check its error. Then `Preheat` the die, of task 2.

## Task 5: Bake in level order, then release

`Bake` each dish, of task 4, in the order of the levels: `for _, level := range slices.Sorted(maps.Keys(dishes)) { o = Bake(o, level, dishes[level]) }`. Then `return die.Release(o), nil`, the kitchen's `Oven` again. Import `maps` and `slices`.
