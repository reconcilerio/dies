# 20. Conversion between versions

Parts are made to more than one revision of a drawing. You learn to convert a custom resource between its versions, as its conversion webhook does.

**What you'll learn**

- converting a custom resource between versions, as its conversion webhook does
- binding fields: renamed, and reshaped through a lossless transform
- what a conversion does with fields one version hasn't

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Versions, hub and spokes

A custom resource can be served at more than one version, such as `v1` and `v2`. The API server stores each object at one version and converts it to the version each client asks for, by calling the resource's **conversion webhook**.

One version is the **hub**, usually the stored one, and each other is a **spoke**. A spoke converts to and from the hub, so a conversion between two spokes goes through the hub.

The course's own [Gizmo](../../course/gizmo) is served at two versions. v2 is the hub, and differs from v1:

| v1                       | v2                         |
| ------------------------ | -------------------------- |
| `spec.size`              | `spec.diameter`            |
| `spec.tags`: `"red,round"` | `spec.tags`: `["red", "round"]` |
| `spec.mode`              | (none)                     |
| (none)                   | `spec.paused`              |

## Bindings

With dies, a conversion is made of **bindings**, which tie a location of the spoke to one of the hub, from their blanks. One set of bindings converts both ways:

```go
var Conversion = conversion.New(gizmov2.GizmoDieBlank).
	AddSpoke(gizmov1.GizmoDieBlank,
		jigs.Bind(gizmov1.GizmoDieBlank.Spec().Size(), gizmov2.GizmoDieBlank.Spec().Diameter()),
		// …
	)
```

- `jigs.Bind` binds a value that's the same in both, even if it's renamed or moved.
- `jigs.BindVia` binds a value whose shape changes, through a **transform**: `To` presents the hub's value as the spoke's, and `From` turns it back.

**Task 1.** Bind v1's `size` to v2's `diameter`.

A transform must be **lossless**: from one shape to the other and back, a value must come back as it was, or a round trip changes an object. `jigs.CheckTransform` checks it does, for the values you give it.

**Task 2.** Write `Tags`, a lossless transform from v2's list of tags to v1's comma-separated string: no tags are `""`, and `""` is no tags, `nil`.

**Task 3.** Bind v1's tags to v2's, via `Tags`.

A conversion copies a binding only where the source has a value, so a field left unset stays unset. The metadata is converted as it is.

**Task 4.** Bind the status: its observed generation, and its conditions.

## What has no place

A field of one version with no place in the other, such as v1's `mode`, isn't lost. The conversion **stashes** it in an annotation of the converted object, `conversion.dies.reconciler.io/v1`, and restores it when converting back, so a round trip changes nothing. Bind everything the versions share, and let the rest be stashed.

## Put it together

`Conversion.Convert(json, version)` converts an object's JSON to a version, as a webhook does. `reconciler.io/dies/client/v2/conversion/webhook` serves a converter as the webhook, and the fake client of lesson 13 converts by one, `fake.WithConversion`.

The API server may convert a gizmo back and forth many times, as clients of each version read and write it, so a round trip must change nothing: each field is bound, through a lossless transform where its shape changes, or stashed.

**Task 5.** Write `Convert`, which converts a gizmo's JSON to a version, with your `Conversion`. Its test converts a v1 gizmo to v2 and back, through all your bindings.

## Check it

```sh
mentor test
```

## Going further

- [Conversion](../../../README.md#conversion) in the README, on list maps whose elements differ, and the webhook.
- [`examples/sprocket`](../../../examples/sprocket) converts a resource of two versions, gears and all.
