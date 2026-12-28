# 10. Intent

A good apprentice can say what they changed, not just show the finished part. A die keeps that record, its intent, and you learn what keeps it and what wipes it clean.

**What you'll learn**

- intent: a die's record of what you changed
- what discards intent, and what keeps it
- taring and rebasing

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## A value, and what you changed

A die holds a value, and a record of each change you made to it since it was fed: its **intent**. `Set`, `Clear`, `Remove` and every other write add to it. Reads see the value with the intent applied, so you rarely notice it, until you send the change to a server.

A controller reads an object, changes one field, and sends it back. A plain Go value can only send the whole object, which overwrites whatever another writer changed meanwhile. A die can send just its intent (lesson 11): the one field.

`die.Intent(d)` describes the intent, one change per line, which helps when debugging:

```
set .spec.replicas = 3
clear .metadata.labels["canary"]
```

**Task 1.** `Describe` returns a description of a Deployment's intent.

## Feeding starts over

Feeding a die (lesson 9) replaces its value and discards its intent: what's fed is the new starting point, as the server sent it. So feed first, then write:

```go
update := dieappsv1.DeploymentDieBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
	die.Feed(m, fromServer)    // the value
	m.Spec().Replicas().Set(3) // the intent
})
```

Decoding JSON into a mutable die, as a client does with a response, is a feed too.

**Task 2.** `Update` returns a die of a Deployment as the server sent it, with its replicas changed as its only intent. Feeding a Go value can't fail, so its error is always nil.

## Taring

`die.Tare(d)` folds a die's intent into its value, so the value stays, and there's no intent: the current value is what later writes are measured from, as taring a scale makes what's on it the new zero. Tare after a write succeeds, so the next patch doesn't send it again.

**Task 3.** `Settled` returns a copy of a die with its intent folded into its value.

## Rebasing

An update can fail because the object changed on the server meanwhile: a conflict. Then you read it again and retry the same change. `die.Rebase(m, latest)` replaces a mutable root die's value with `latest`, and keeps its intent on top. It returns an error if the intent doesn't fit the value, as it may not in an unstructured die (lesson 21), so it goes in a `die.StampE`, whose copy of a root keeps its intent:

```go
retry, err := die.StampE(update, func(m *dieappsv1.DeploymentDieMut) error {
	return die.Rebase(m, latest)
})
```

**Task 4.** `Retry` returns a copy of an update moved onto the server's latest Deployment, keeping the update's intent.

## Functions, not methods

`die.Intent`, `die.Tare` and `die.Rebase` are functions of the `die` package, like the feeds, as is `die.Has` from lesson 3. Methods would be compiled once for each type of die; a function is compiled once.

## Put it together

A controller scales a Deployment it read from the server. It sends its update with a `Send` function, which returns `ErrConflict`, and the server's latest Deployment, when the Deployment changed meanwhile. Then the controller retries the same change on the latest Deployment, up to 3 sends in all. When a send succeeds, the change is the controller's new starting point. When it gives up, its error says what change it couldn't make, so someone can make it.

**Task 5.** `Scale` scales a Deployment from the server to a number of replicas, sending the update until it succeeds, at most 3 times, and returns it, settled. After 3 conflicts, it returns an error that wraps `ErrConflict`, and describes the update's intent. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Intent and its base](../../gauges/intent), a gauge: step through writes, taring, rebasing and feeding, and see what each does to the intent and the base.
- [Patch with intent](../../../README.md#patch-with-intent) in the README.
