# 26. A reconciler

An apprenticeship ends with a masterpiece: a whole job, made with every skill you've learned. Yours is a controller's reconcile.

**What you'll learn**

- how what the course taught fits together as a controller's reconcile
- applying what an object should have, built from a blank, as its controller
- reporting status from the object you read, with an observer keeping its conditions' times

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

The tests run your functions against the fake client, with the course's Gizmo kind.

## A reconcile

A controller **reconciles** an object: it makes the world match what the object asks for, then says how that went in the object's status. A gizmo asks for a ConfigMap of its diameter and tags, so its reconcile is:

1. **Read** the gizmo. One that doesn't exist was deleted: there's nothing to do.
2. **Build** the ConfigMap it should have, from a blank (lesson 14).
3. **Apply** it, as the controller's field manager.
4. **Report** the outcome in the gizmo's status, through its status subresource (lesson 15).

Each runs again and again, so each should do the same thing, given the same gizmo: it applies what should be, whatever is, rather than changing what it finds.

## What it should have, as its controller

The desired ConfigMap is a blank with only what the controller sets: its identity, its data, and an **owner reference** to the gizmo, so that Kubernetes deletes it with the gizmo. `client.ControllerReferenceOf` makes the reference, from the client's scheme, and checks the gizmo can own it:

```go
ref, err := client.ControllerReferenceOf(c, gizmo, cm)
if err != nil {
	return nil, err
}
cm = cm.DieStamp(func(m *diecorev1.ConfigMapDieMut) {
	m.Metadata().OwnerReferences().SetValue(ref)
})
```

A list map's `SetValue` writes an element by its key, here the reference's uid.

**Task 1.** `Desired` returns the ConfigMap a gizmo should have: of its namespace and name, with data `diameter` and `tags` (comma separated), and the gizmo as its controller.

A controller applies as its own field manager, and with `client.ForceOwnership`: what it applies is what should be, so it takes the fields from any other manager rather than failing on the conflict. It shouldn't take an object another controller owns, though: before applying, read what's there, and leave it if `client.ControllerOf(existing)` is another's.

**Task 2.** `Apply` applies it as `Manager`, taking its fields from any other manager.

## Status from what you read

Lesson 15 applied status from a blank. A reconciler has the gizmo it read, though, and its status: its conditions, with their times. Decoding discards intent, so the gizmo a client returns has none, and stamping it gives intent of just what you write. Its status apply sends just that:

```go
gizmo = gizmo.DieStamp(func(m *gizmov2.GizmoDieMut) {
	m.Status().ObservedGeneration().Set(m.Metadata().Generation().Get())
})
ac, err := die.ReleaseApplyConfiguration(gizmo, die.Subresource("status"))
```

`observedGeneration` says which generation of the spec the status is of: the server increments `metadata.generation` with each change to the spec.

A condition's `lastTransitionTime` changes only when its status does, so it can't simply be set each time. An observer, as in lesson 24, set before the conditions are written, sets it when a condition is added or its status changes. Status reads the gizmo's conditions as they were from the gizmo itself, so it needs nothing else.

## Errors are status too

A reconcile that fails says so in its status, as well as returning the error, which a controller retries: the Ready condition, False, with a reason a program can match and a message a person can read.

**Task 3.** `Status` returns the gizmo with its status reporting a reconcile: `observedGeneration`, and `Ready` True with the reason `ConfigMapApplied`, or, for an error, False with the reason `ReconcileFailed` and the error as its message. A condition's `lastTransitionTime` is now when it's added or its status changes.

## Put it together

A reconcile is the steps above, in order, each from your functions. A paused gizmo asks for nothing more than to be read. A ConfigMap of another controller is left as it is, and its error is reported, in the gizmo's status, and returned, so the controller retries.

**Task 4.** `Reconcile` puts them together: get the gizmo (one that doesn't exist needs nothing), do nothing more if it's paused, apply its ConfigMap unless another controller has it, then apply its status, and return any error of the ConfigMap.

## Check it

```sh
mentor test
```

## Going further

That's your masterpiece, and the end of your apprenticeship. From here:

- [`examples/clients/controller`](../../../examples/clients/controller) is a whole controller with the dies client: it informs of Deployments through a cache, retries conflicts, and records events.
- [`examples/clients/crclient`](../../../examples/clients/crclient) adapts a controller-runtime client to the dies client, to use dies in a controller-runtime controller.
- [`examples/conditions`](../../../examples/conditions) has condition sets whose Ready follows the others, as observers.
- [Dies with Kubernetes clients](../../../README.md#dies-with-kubernetes-clients) in the README.
