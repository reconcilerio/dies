# 11. Patches and scopes

What leaves the shop is often not a whole part but a change order: just what you changed. You learn to release intent as a patch, and to choose which changes go.

**What you'll learn**

- releasing intent as a merge patch or a server-side apply
- subresources: sending the status apart from the rest
- scopes: choosing which changes to send

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Patches from intent

Lesson 10's intent is what a patch sends. The two you'll use most:

- **A JSON merge patch**, `die.ReleaseMergePatch(d)`, sends what changed against the value the die was fed. A field you set is sent with its value, and one you cleared or removed is sent as `null`, which removes it. Fields you didn't touch aren't sent, so a change another writer made to them meanwhile survives.
- **A server-side apply**, `die.ReleaseApplyPatch(d)`, sends the fields you set, with the object's `apiVersion`, `kind`, `name` and `namespace`, which say what to apply to. The server records which manager sent each field. A removal isn't sent: an apply says what a manager wants, and the server removes what that manager no longer applies.

```go
body, err := die.ReleaseMergePatch(update)
// {"metadata":{"labels":{"canary":null}},"spec":{"replicas":3}}
```

Both encode the intent, never the whole Go value, so a field you set to its zero value, such as `replicas: 0`, is sent, and one you never touched isn't, even when its Go type would encode it as `null`.

**Task 1.** `MergePatch` returns a merge patch of the changes.

**Task 2.** `ApplyPatch` returns a server-side apply of the changes.

## Subresources

A Deployment's status is a **subresource**: the server takes changes to it only through its own endpoint, `/status`, and ignores them in a write of the rest. A controller that updates both sends two patches. A **scope** picks the part of the intent to send:

- `die.Subresource("status")` keeps only the status's intent.
- `die.MainResource()` drops every subresource's intent.

```go
status, err := die.ReleaseApplyPatch(d, die.Subresource("status"))
spec, err := die.ReleaseApplyPatch(d, die.MainResource())
```

**Task 3.** `StatusApply` returns a server-side apply of only the status.

**Task 4.** `MainApply` returns a server-side apply of everything but the status.

## Only and Except

`die.Only(locations...)` and `die.Except(locations...)` keep or drop the intent at locations, which are dies and handles of the die being released:

```go
body, err := die.ReleaseMergePatch(d, die.Only(d.Spec().Replicas(), d.Metadata().Labels()))
```

A scope is part of the release, not of the die: the die keeps all its intent, so you can release it again with another scope. Scopes passed together each narrow what the one before kept.

**Task 5.** `ScalePatch` returns a merge patch of only the replicas.

## Put it together

A Deployment has a second subresource, `/scale`, which takes the replicas as a merge patch, `{"spec":{"replicas":3}}`, as a Deployment's own patch has them. An autoscaler's permission is often to that alone, so a controller sends the replicas there, and leaves them out of the rest.

**Task 6.** `Requests` returns the requests that send a Deployment's update: an apply of the main resource without the replicas, an apply of the status to `/status`, and a merge patch of the replicas to `/scale`, in that order. Build it from your functions of the tasks above, and scopes passed together.

## Check it

```sh
mentor test
```

## Going further

- [Patches of one change](../../gauges/patches), a gauge: step through a few writes, and compare what each patch sends for them, in each scope.
- [Server-side apply](../../../README.md#server-side-apply), [Merge patches](../../../README.md#merge-patches) and [Choosing what to send](../../../README.md#choosing-what-to-send) in the README.
- Lesson 14 sends applies to a server, and shows what comes back.
