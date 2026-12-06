## Task 1

A die's `DieObserve` runs a function after each change to it, with the die to write to, and the change: `c.Before` and `c.After`. Observe the spec, which holds both the replicas and `paused`.

## Task 1

```go
return m.Spec().DieObserve(func(spec *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie]) error {
	replicas := c.After.Replicas()
	return spec.Paused().Set(replicas.Has() && replicas.Get() == 0)
})
```

## Task 2

`die.ObserveAt` observes a location of a die, which a function of the die returns: here, the conditions, `m.Status().Conditions()`. The observer gets the conditions' mutable list map.

## Task 2

Read `Configured` and `Deployed` with `Has` and `At(…).Status().Get()`, and set `At("Ready").Status()`. Return early when Ready already has the status: an observer that writes whether or not it changes anything never settles.

## Task 3

A list map's `DieObserveEach` observes each element: the observer gets the element's mutable die, and its change. An element that's added has no `c.Before`, and one that's removed no `c.After`: `die.Has` tells.

## Task 3

Skip a removed condition, `!die.Has(c.After)`, and one whose status didn't change, then `return condition.LastTransitionTime().Set(now())`.

## Task 4

A mutable die has a stamp that keeps its function's writes, and its observers', only if they all succeed: `DieStampAtomic`.

## Task 4

`_, err := m.DieStampAtomic(fn)`, then `return err`.

## Task 5

Observers are registered on a mutable die: make one, `m := g.DieMutable()`, and register `ReadyWhen(m)`, of task 2, and `TrackTransitions(m, now)`, of task 3, before the step writes anything.

## Task 5

Run the step all or nothing with `Try(m, step)`, of task 4, and return `nil` and its error when it fails. Otherwise `return m.DieImmutable(), nil`.
