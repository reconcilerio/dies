# 24. Observers

A watchful mentor notices every change on the floor. You learn observers: functions a die calls after each change, which may make changes of their own in response.

**What you'll learn**

- observers: functions a die calls after each change, which may write in response
- observing a die, a location, and each element of a list map
- atomic stamps, which make several writes one change, or none

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Rules that keep themselves

Some fields follow from others: a Ready condition from the conditions it depends on, a condition's `lastTransitionTime` from its status. Code that writes the others has to remember to update them, every time. An **observer** does it for you: a function a die calls after each change to what it observes, which may write in response.

```go
m.Spec().DieObserve(func(spec *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie]) {
	replicas := c.After.Replicas()
	spec.Paused().Set(replicas.Has() && replicas.Get() == 0)
})
```

The observer gets the die, mutable, to write, and a `die.Change` of immutable dies of it, `Before` and `After`, to read. It returns nothing, as writes do: an observer's writes are of content the die has already checked.

**Task 1.** `PauseAtZero` keeps a Deployment paused while its replicas are present and 0. It registers an observer on a mutable die, which the tests then write to, as do the tasks after it.

## Three ways to observe

| Register                                   | Observes                                         |
| ------------------------------------------ | ------------------------------------------------ |
| `m.DieObserve(fn)`                         | a die                                            |
| `location.DieObserve(fn)`                  | a location within a die: a field, a list map, a map |
| `listMap.AtEach().DieObserve(fn)`          | each element of a list map: called once for each element added, removed or changed |

A location's observer gets its mutable handle, such as a list map of conditions:

```go
m.Status().Conditions().DieObserve(func(conditions *diemetav1.ConditionDieListMapMut, c die.Change[*diemetav1.ConditionDieListMap]) {
	// …
})
```

`m.DieObserveAt(location, fn)` does the same, registered on the die `m`, and generic code has functions: `die.ObserveMut(m, fn)` and `die.ObserveAt(m, location, fn)`.

`AtEach` is a location of every element, and one within it, such as `AtEach().Status()`, is of a field of each. The observer gets one element's, and its change: for an added element, `die.Has(c.Before)` is false, and for a removed one, `die.Has(c.After)` is.

**Task 2.** `ReadyWhen` keeps a gizmo's `Ready` condition the aggregate of its `Configured` and `Deployed` conditions: True when both are True, False when either is False, and Unknown otherwise.

**Task 3.** `TrackTransitions` sets a condition's `lastTransitionTime` to now when it's added, or its status changes.

## How they run

- **A change is compared, not just written.** An observer is called only if what it observes is different from what it last saw.
- **Observers cascade.** An observer's writes notify the other observers: Ready's observer adds a Ready condition, and a lastTransitionTime observer stamps its time.
- **Observers settle.** An observer isn't called for its own writes while it runs, but it is called again afterward if its location changed, until it stops changing. So an observer writes only when what it would write differs, or it never settles, and the write that set it off panics.
- **Copies keep them.** A die's observers are copied to its stamps and copies.

## Atomic stamps

Observers see each write as it's made, so writing a condition's status, then its reason, calls them twice, the first time half done. `die.StampMutAtomic` holds the notifications until its function returns, so its writes are one change. If the function returns an error, or panics, it rolls back everything: its writes, and what the observers wrote in response. Its function returns an error, unlike a stamp's, so that work that can fail, such as a client's call, can call the change off.

```go
_, err := die.StampMutAtomic(m, func(m *gizmov2.GizmoDieMut) error {
	return deploy(m) // all or nothing
})
```

It is also a method of the die, `m.DieStampAtomic(…)`.

**Task 4.** `Try` runs a function's writes, and its observers', as one change, kept only if it succeeds.

## Put it together

A gizmo's controller reconciles it a step at a time, and each step writes some of its conditions. The controller's rules keep the rest: Ready follows the others, and each condition's lastTransitionTime follows its status, Ready's too, as observers cascade. A step that fails leaves the gizmo as it was, so the next reconcile starts from what's true.

**Task 5.** `Reconcile` returns a copy of a gizmo after a step, with Ready and every lastTransitionTime kept by your rules, or nil and the step's error when it fails. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Observers and what sets them off](../../gauges/observers), a gauge: step through writes to a die with two observers, and see what each observes, which statements call them, and how they cascade and settle.
- [Observers](../../../README.md#observers) in the README.
- [`examples/conditions`](../../../examples/conditions) has condition sets that cascade, and messages and reasons too.
