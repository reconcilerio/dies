# 12. Copying between dies

Sometimes the work is to make one part match another. You learn to copy between dies so that only the differences are recorded, the shape of a controller's update.

**What you'll learn**

- copying a value from one die into another, as only the changes
- the usual shape of a controller's update: current, desired, and the difference
- using code written for Go types on a die

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Current and desired

A controller compares two objects: the **current** one, as the server has it, and the **desired** one, built from a blank, as it should be. It sends the difference.

A mutable handle's `Replace(src)` copies a value from another die's handle into this one, and `die.Replace(m, src)` does the same for a whole die, such as a spec:

```go
update := current.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
	m.Metadata().Labels().Replace(desired.Metadata().Labels())
	die.Replace(m.Spec(), desired.Spec())
})
```

The source may be any die or handle of the same type, mutable or immutable, from any root.

**Task 1.** `SyncLabels` returns a copy of the current Deployment with the desired one's labels, as only the labels that differ.

**Task 2.** `SyncSpec` returns a copy of the current Deployment with the desired one's spec.

## The copy is the difference

Replace doesn't overwrite the value whole. It records what differs as intent, as if you'd made each change by hand:

- an entry or field the destination has, and the source doesn't, is cleared, or, for a field Go holds by value, such as `minReadySeconds`, set to its zero value, as the source has it;
- one the source has, and the destination doesn't or has differently, is set;
- one that's the same in both is left alone, with no intent.

So a merge patch of the update (lesson 11) sends only the difference, and nothing at all when the two are the same. Maps and list maps are compared entry by entry, and element by element.

The copy shares nothing with the source, so later writes to one aren't seen in the other.

**Task 3.** `Reconcile` returns a merge patch that makes the current Deployment's labels and spec the desired ones.

## Go code over a die

Some code is written for Go types: a library's `func AddFinalizer(d *appsv1.Deployment, f string)`, for example. `die.StampValue` passes a copy of a mutable die's Go value to such code, and records what it changed as intent, as Replace does:

```go
die.StampValue(m, func(d *appsv1.Deployment) {
	AddFinalizer(d, "example.com/cleanup")
})
```

Use it for code you can't change. Writing through the die's own handles is clearer, and doesn't compare the whole value afterward.

**Task 4.** `WithFinalizer` returns a copy of a Deployment with a finalizer, added by `AddFinalizer`.

## Put it together

A controller reconciles a Deployment again and again, and most times nothing has changed. Its update makes the current Deployment's labels and spec the desired ones, and adds its finalizer, so it can clean up when the Deployment is deleted. When the current Deployment is as it should be already, its merge patch is `{}`, and the controller sends nothing at all.

**Task 5.** `Update` returns the merge patch of a controller's update of the current Deployment, with its finalizer, or nil when there's nothing to change. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Errors](../../../README.md#errors) in the README, on what `Replace` checks.
- Part 3 sends these patches to a server, with the die client.
