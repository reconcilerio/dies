## Task 1

A binding takes a location of the spoke, v1, then of the hub, v2. There's no gizmo to start from, so take both from their blanks.

## Task 1

`jigs.Bind(gizmov1.GizmoBlank.Spec().Size(), gizmov2.GizmoBlank.Spec().Diameter())`.

## Task 2

`To` turns v2's tags into v1's string, and `From` turns v1's string back into v2's tags. `strings.Join` and `strings.Split` do most of it.

## Task 2

`strings.Split("", ",")` is `[""]`, one empty tag, which wouldn't round trip: `From` returns `nil` for `""`, and `strings.Split(tags, ",")` otherwise.

## Task 3

The tags' shape changes between the versions, so their binding goes through your transform, of task 2: `jigs.BindVia` takes one after the two locations.

## Task 3

`jigs.BindVia(gizmov1.GizmoBlank.Spec().Tags(), gizmov2.GizmoBlank.Spec().Tags(), Tags)`.

## Task 4

The status's fields are the same in both versions, so they bind as the size does, in task 1: one `jigs.Bind` each.

## Task 4

Bind `Status().ObservedGeneration()` and `Status().Conditions()`, each from `gizmov1.GizmoBlank` to `gizmov2.GizmoBlank`.

## Task 5

`Conversion`, with its bindings, converts JSON for you.

## Task 5

`return Conversion.Convert(gizmo, to)`.
