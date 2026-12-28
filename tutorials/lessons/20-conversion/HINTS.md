## Task 1: Bind spoke to hub

A binding takes a location of the spoke, v1, then of the hub, v2. There's no gizmo to start from, so take both from their blanks.

## Task 1: Blanks give locations

`jigs.Bind(gizmov1.GizmoDieBlank.Spec().Size(), gizmov2.GizmoDieBlank.Spec().Diameter())`.

## Task 2: Transforms go both ways

`To` turns v2's tags into v1's string, and `From` turns v1's string back into v2's tags. `strings.Join` and `strings.Split` do most of it.

## Task 2: No string, no tags

`strings.Split("", ",")` is `[""]`, one empty tag, which wouldn't round trip: `From` returns `nil` for `""`, and `strings.Split(tags, ",")` otherwise.

## Task 3: Shapes differ, so transform

The tags' shape changes between the versions, so their binding goes through your transform, of task 2: `jigs.BindVia` takes one after the two locations.

## Task 3: `BindVia` takes the transform

`jigs.BindVia(gizmov1.GizmoDieBlank.Spec().Tags(), gizmov2.GizmoDieBlank.Spec().Tags(), Tags)`.

## Task 4: Same shape, plain bind

The status's fields are the same in both versions, so they bind as the size does, in task 1: one `jigs.Bind` each.

## Task 4: One bind per field

Bind `Status().ObservedGeneration()` and `Status().Conditions()`, each from `gizmov1.GizmoDieBlank` to `gizmov2.GizmoDieBlank`.

## Task 5: Bindings convert

`Conversion`, with its bindings, converts JSON for you.

## Task 5: One call

`return Conversion.Convert(gizmo, to)`.
