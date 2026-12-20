## Task 1: A stamp with one write

`Paused` is a stamp of `d`, as in lesson 2, with one write: `return d.DieStamp(func(m *dieappsv1.DeploymentDieMut) { … })`.

## Task 1: Every field has a handle

`m.Spec().Paused()` is the handle of `.spec.paused`: call its `Set(true)`.

## Task 2: Same shape, another field

`ScaledToZero` is a stamp of `d`, as `Paused` is, with one write to `m.Spec().Replicas()`, the handle of `.spec.replicas`.

## Task 2: Zero is still a value

`Set(0)` makes the replicas present, at 0: `m.Spec().Replicas().Set(0)`.

## Task 3: Removing isn't setting to zero

`DefaultReplicas` is a stamp of `d`, as `Paused` is. Setting the replicas to 0 leaves them present, at 0: the handle has a method that removes them.

## Task 3: Absence has its own method

`m.Spec().Replicas().Clear()`, inside the stamp.

## Task 4: Zero and missing read the same

`Get()` reads 0 both of `replicas: 0` and of no replicas at all. `Has()` tells them apart: check it before trusting `Get()`.

## Task 4: Ask before you trust

Keep the handle in a variable: `if r := d.Spec().Replicas(); r.Has() { return r.Get() }`, and otherwise return the default.

## Task 5: Structs have no handle

A security context is a struct, so its accessor returns a die, not a handle: it has no `Has()` of its own. Ask the `die` package whether it's present.

## Task 5: Presence is asked of the package

`return die.Has(d.Spec().Template().Spec().SecurityContext())`. Import `reconciler.io/dies/v2/die`.

## Task 6: Read before you change

`Suspend` is your functions together: `ReplicasOr(d, 1)` first, before anything changes, then `Paused(d)`, then `ScaledToZero` of the Deployment `Paused` returns.

## Task 6: Compose what you've built

`return ScaledToZero(Paused(d)), ran`, where `ran` is what `ReplicasOr` read first.
