## Task 1

A new Deployment is a stamp of the blank: `dieappsv1.DeploymentBlank.DieStampE(func(m *dieappsv1.DeploymentDieMut) error { … })` gives your function a mutable copy of it.

## Task 1

Inside the stamp, `m.Metadata().Name()` is the name's handle. Return what its `Set(name)` returns.

## Task 2

`Scaled` is the same as `Named`, but stamps `d` rather than the blank, so the copy starts as `d` is.

## Task 2

`return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error { return m.Spec().Replicas().Set(replicas) })`. A stamp writes to a copy, so `d` stays as it was.

## Task 3

`m` is already mutable: `ScaleInPlace` needs no stamp.

## Task 3

`return m.Spec().Replicas().Set(replicas)`.

## Task 4

A mutable die has a method that returns an immutable copy of it, as it is now: `m.DieImmutable()`.

## Task 5

Start from `Named(name)`, of task 1, and make one mutable copy of it with `DieMutable()`. Then, for each replica from 1 up, scale it in place and keep a snapshot.

## Task 5

```go
m := d.DieMutable()
var steps []*dieappsv1.DeploymentDie
for r := int32(1); r <= replicas; r++ {
	if err := ScaleInPlace(m, r); err != nil {
		return nil, err
	}
	steps = append(steps, Snapshot(m))
}
return steps, nil
```
