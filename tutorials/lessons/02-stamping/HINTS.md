## Task 1: New things start from the blank

A new Deployment is a stamp of the blank: `dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) { … })` gives your function a mutable copy of it.

## Task 1: A stamp writes to its copy

Inside the stamp, `m.Metadata().Name()` is the name's handle: call its `Set(name)`. Return what `DieStamp` returns.

## Task 2: A stamp can start from anything

`Scaled` is the same as `Named`, but stamps `d` rather than the blank, so the copy starts as `d` is.

## Task 2: The original never changes

`return d.DieStamp(func(m *dieappsv1.DeploymentDieMut) { m.Spec().Replicas().Set(replicas) })`. A stamp writes to a copy, so `d` stays as it was.

## Task 3: Mutable needs no stamp

`m` is already mutable: `ScaleInPlace` needs no stamp.

## Task 3: Write straight through the handle

`m.Spec().Replicas().Set(replicas)`.

## Task 4: Mutable dies can go back

The `die` package, `reconciler.io/dies/v2/die`, has a function that returns an immutable copy of a mutable die, as it is now: `die.Immutable(m)`. Import the package beside `dieappsv1`.

## Task 5: One copy, many snapshots

Start from `Named(name)`, of task 1, and make one mutable copy of it with `DieMutable()`. Then, for each replica from 1 up, scale it in place and keep a snapshot.

## Task 5: Scale, then snapshot, each step

```go
m := Named(name).DieMutable()
var steps []*dieappsv1.DeploymentDie
for r := int32(1); r <= replicas; r++ {
	ScaleInPlace(m, r)
	steps = append(steps, Snapshot(m))
}
return steps
```
