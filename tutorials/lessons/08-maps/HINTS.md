## Task 1: Labels are a map

`m.Metadata().Labels()` is the labels' map, in a stamp of `d`. It has a method that sets an entry by its key.

## Task 1: Set by key

`return m.Metadata().Labels().Set(key, value)`.

## Task 2: Maps remove by key

The labels' map, as in task 1, has a method that removes an entry by its key.

## Task 2: One call removes

In a stamp of `d`: `return m.Metadata().Labels().Remove(key)`.

## Task 3: Empty and missing read the same

Reads are on the immutable die, without a stamp. An empty label reads as `""`, as a missing one does: ask the map whether the key is there, too.

## Task 3: `At` reads, `Has` checks

`labels := d.Metadata().Labels()`, then `return labels.At("tier"), labels.Has("tier")`.

## Task 4: Map keys come sorted

A map's dies keep its keys sorted for you.

## Task 4: Nothing to sort yourself

`return d.Metadata().Labels().Keys()`.

## Task 5: Set one at a time

`Set` sets one entry: range over the annotations you're given, and set each, in one stamp. Setting an entry keeps the others.

## Task 5: Range and set in one stamp

`for k, v := range annotations { m.Metadata().Annotations().Set(k, v) }`, inside the stamp.

## Task 6: Templates have metadata too

The pod template has metadata of its own: `m.Spec().Template().Metadata().Labels()`. A map has a method that makes it present and empty, `labels: {}`.

## Task 6: Present but empty

`m.Spec().Template().Metadata().Labels().Empty()`, inside the stamp.

## Task 7: Read before writing

Read the tier first, with `Tier(d)`, of task 3, before anything changes it. Then use `Annotated`, `Labeled` and `Unlabeled`, each on what the one before returned.

## Task 7: Chain the copies

```go
if previous, ok := Tier(d); ok {
	d = Annotated(d, map[string]string{"previous-tier": previous})
}
```

Then `return Unlabeled(Labeled(d, "tier", tier), "canary")`.
