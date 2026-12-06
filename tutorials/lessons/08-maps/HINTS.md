## Task 1

`m.Metadata().Labels()` is the labels' map, in a stamp of `d`. It has a method that sets an entry by its key.

## Task 1

`return m.Metadata().Labels().Set(key, value)`.

## Task 2

The labels' map, as in task 1, has a method that removes an entry by its key.

## Task 2

In a stamp of `d`: `return m.Metadata().Labels().Remove(key)`.

## Task 3

Reads are on the immutable die, without a stamp. An empty label reads as `""`, as a missing one does: ask the map whether the key is there, too.

## Task 3

`labels := d.Metadata().Labels()`, then `return labels.At("tier"), labels.Has("tier")`.

## Task 4

A map's dies keep its keys sorted for you.

## Task 4

`return d.Metadata().Labels().Keys()`.

## Task 5

`Set` sets one entry: range over the annotations you're given, and set each, in one stamp. Setting an entry keeps the others.

## Task 5

Collect each `Set`'s error, `errs = append(errs, m.Metadata().Annotations().Set(k, v))`, and return `errors.Join(errs...)`.

## Task 6

The pod template has metadata of its own: `m.Spec().Template().Metadata().Labels()`. A map has a method that makes it present and empty, `labels: {}`.

## Task 6

`return m.Spec().Template().Metadata().Labels().Empty()`.

## Task 7

Read the tier first, with `Tier(d)`, of task 3, before anything changes it. Then use `Annotated`, `Labeled` and `Unlabeled`, each on what the one before returned.

## Task 7

```go
if previous, ok := Tier(d); ok {
	if d, err = Annotated(d, map[string]string{"previous-tier": previous}); err != nil {
		return nil, err
	}
}
```

Then `d, err = Labeled(d, "tier", tier)`, and `return Unlabeled(d, "canary")`.
