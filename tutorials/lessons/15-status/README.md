# 15. Status and lists

A finished job comes with a report of its state. You learn to write status apart from the rest, to keep conditions, and to find objects by namespace and label.

**What you'll learn**

- the status subresource, and why a controller writes status apart
- conditions
- listing, by namespace and by label

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## The status subresource

An object's spec is what its user wants, and its status what a controller has observed. Most kinds keep them apart, with status as a **subresource**: the server ignores status in a write of the object, and a write to its `/status` endpoint changes only the status. So a user's write can't overwrite what the controller reported, and a controller's status write can't change the spec.

A typed client's `SubResource("status")` is a client of that endpoint. Apply status through it, with a status scope (lesson 11), so the apply sends only the status:

```go
ac, err := die.ReleaseApplyConfiguration(d, die.Subresource("status"))
applied, err := deployments.SubResource("status").Apply(ctx, ac, client.FieldOwner("my-controller"))
```

Build the apply from a blank of the object's identity, as lesson 14 did: it says only what this controller reports.

**Task 1.** `ReportReady` applies a Deployment's ready replicas to its status.

## Conditions

Many kinds report what they've observed as **conditions**: a list map keyed by type, each with a status, `True`, `False` or `Unknown`, a reason and a message. A Deployment's include `Available` and `Progressing`:

```go
available := m.Status().Conditions().At(dieappsv1.DeploymentAvailable)
available.Status().Set(diecorev1.ConditionTrue)
available.Reason().Set("MinimumReplicasAvailable")
```

As conditions merge by type, a controller applies only the conditions it owns, and others' survive.

**Task 2.** `MarkAvailable` applies a Deployment's `Available` condition, true, with a reason.

## Lists

`List` returns a **list die**, such as `*dieappsv1.DeploymentListDie`, whose `Items` are dies:

```go
list, err := deployments.List(ctx, client.InNamespace("default"), client.MatchingLabels{"tier": "web"})
for _, d := range list.Items {
	fmt.Println(d.Metadata().Name().Get())
}
```

Without `client.InNamespace`, `List` lists every namespace. `client.MatchingLabels` selects by labels, and `client.HasLabels`, `client.MatchingFields` and `client.Limit` narrow and page a list too.

**Task 3.** `Names` returns the names of the Deployments in a namespace.

**Task 4.** `Tier` returns the names of a namespace's Deployments with a `tier` label.

## Put it together

A health checker has found a tier of a namespace healthy, and marks each of its Deployments available, with a reason. It leaves the other tiers' Deployments alone, and what other managers report in their status, such as the Deployment controller's ready replicas: its apply says only what it owns. An apply is all of a manager's intent (lesson 14), though, so the health checker reports all its status in each apply, as `MarkAvailable` does, and never a part of it.

**Task 5.** `MarkTierAvailable` marks each Deployment of a namespace's tier available, with a reason, and returns their names. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Lists](../../../README.md#lists) in the README.
- Lesson 24 keeps conditions up to date with observers.
