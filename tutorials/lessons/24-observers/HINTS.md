## Task 1: Observers see every change

A mutable die's `DieObserve` runs a function after each change to a mutable die, with the die to write to, and the change: `c.Before` and `c.After`. Observe the spec, which holds both the replicas and `paused`.

## Task 1: Before and after

```go
m.Spec().DieObserve(func(spec *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie]) {
	replicas := c.After.Replicas()
	spec.Paused().Set(replicas.Has() && replicas.Get() == 0)
})
```

## Task 2: Observe one location

`die.ObserveAt` observes a location of a die, which it takes after the die: here, the conditions, `m.Status().Conditions()`. The observer gets the conditions' mutable list map.

## Task 2: Write only when it changes

Read `Configured` and `Deployed` with `Has` and `At(…).Status().Get()`, and set `At("Ready").Status()`. Return early when Ready already has the status: an observer that writes whether or not it changes anything never settles.

## Task 3: Observe each element

A list map's `AtEach` is a location of every element, whose `DieObserve` observes each: the observer gets the element's mutable die, and its change. An element that's added has no `c.Before`, and one that's removed no `c.After`: `die.Has` tells.

## Task 3: Removed has no After

Skip a removed condition, `!die.Has(c.After)`, and one whose status didn't change, then `condition.LastTransitionTime().Set(now())`.

## Task 4: All or nothing

The `die` package has a stamp of a mutable die that keeps its function's writes, and its observers', only if they all succeed: `die.StampMutAtomic`.

## Task 4: An atomic stamp

`_, err := die.StampMutAtomic(m, fn)`, then `return err`.

## Task 5: Register before you write

Observers are registered on a mutable die: in `die.StampE(g, func(m *gizmov2.GizmoDieMut) error { … })`, register `ReadyWhen(m)`, of task 2, and `TrackTransitions(m, now)`, of task 3, before the step writes anything.

## Task 5: Try inside the stamp

Within the stamp, run the step all or nothing with `return Try(m, step)`, of task 4. Return `nil` and the stamp's error when it fails, and otherwise its die.
