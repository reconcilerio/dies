# 3. Field handles and presence

An apprentice learns early that a missing part and a part machined down to nothing aren't the same. Here you learn to set, clear and check each field by its handle.

**What you'll learn**

- what a field's handle does: reading, setting and clearing
- presence: a field set to its zero value is not the same as a field that isn't there
- whether a die, a whole struct, is present

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## A handle is a field

A value field's accessor returns its handle. An immutable die's handles read, and a mutable die's handles write too:

| Read            | Write (mutable dies only)               |
| --------------- | --------------------------------------- |
| `Get()`: the value, or its zero value | `Set(v)`: set the value       |
| `Has()`: whether it's present         | `Clear()`: remove the field   |

A field that Go holds by pointer, such as a Deployment's `*int32` replicas, has an **optional** handle. It reads and writes values, not pointers, so you never write `ptr.To(3)`:

```go
m.Spec().Replicas().Set(3)
p := d.Spec().Replicas().Ptr() // a *int32, or nil when there are none
```

**Task 1.** `Paused` returns a copy of a Deployment with `.spec.paused` set to true. Stamp it, as in lesson 2, and set the field through its handle.

## Presence

Kubernetes tells a field that's set to its zero value from one that isn't there, and so do dies:

| Replicas         | `Get()` | `Has()` | What the server does |
| ---------------- | ------- | ------- | -------------------- |
| `replicas: 3`    | 3       | true    | runs 3 pods          |
| `replicas: 0`    | 0       | true    | runs none            |
| no replicas      | 0       | false   | runs the default, 1  |

`Set(0)` makes the field present, at 0.

**Task 2.** `ScaledToZero` returns a copy with 0 replicas: present, and 0.

`Clear()` removes the field, as though it was never set.

**Task 3.** `DefaultReplicas` returns a copy without replicas at all, so the server would set its default.

`Get()` of a field that isn't there reads its zero value, as Go does. To read a field whose absence means something, check `Has()` before trusting `Get()`.

**Task 4.** `ReplicasOr` returns the replicas, or a default when they aren't set. A Deployment with `replicas: 0` returns 0.

Presence matters most when you send changes to a server. A die records what you set and what you cleared, and lesson 10 shows how it sends exactly that: a cleared field is sent as a removal, and a field you never touched isn't sent at all.

## Is a die present?

A struct field is a die, not a handle, and its presence is asked through a function of the `die` package:

```go
import "reconciler.io/dies/v2/die"

die.Has(d.Spec().Template().Spec().SecurityContext())
```

A security context that's present but empty, `securityContext: {}`, is present, though every field in it is unset. Writing any field within a die makes the die present, and reading never does.

**Task 5.** `HasPodSecurityContext` reports whether the pod template's spec has a security context, even an empty one.

## Put it together

Suspending a Deployment stops its pods but keeps it, ready to resume: it's paused, and scaled to 0. To resume it later, you need to know how many pods it ran, and a Deployment without replicas ran the server's default, 1.

**Task 6.** `Suspend` returns a suspended copy of a Deployment, paused with 0 replicas, and the replicas it ran before it: 1 when they weren't set. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Fields](../../../README.md#fields) in the README.
- `Empty()` makes a field present and empty, such as a list with no items, `[]`, as opposed to no list.
