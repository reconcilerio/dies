# 14. Server-side apply

In a busy shop, several hands work on the same part. You learn server-side apply: saying what you want, and letting the server merge it with the work of others.

**What you'll learn**

- server-side apply: saying what you want, and letting the server merge it
- field managers, and why a controller builds what it applies from a blank
- conflicts between managers, and forcing ownership

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Saying what you want

A server-side apply sends the fields a **field manager**, such as a controller, wants, and the server merges them with everyone else's. The server records which manager owns each field. A manager's apply is **all** its intent: a field it applied before and leaves out now is one it no longer wants, which the server removes, if nobody else owns it.

So a controller builds what it applies from a blank, with only the fields it cares about, every time. It doesn't read the object and change it: a read object has everyone's fields, and applying them would claim them all.

```go
desired := dieappsv1.DeploymentDieBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
	m.Metadata().Namespace().Set("default")
	m.Metadata().Name().Set("web")
	m.Spec().Template().Spec().Containers().At("app").Image().Set("app:2")
})
```

**Task 1.** `Desired` returns a Deployment from a blank: its namespace and name, a selector and pod labels of `app: <name>`, and an `app` container running an image.

## Applying with the client

`die.ReleaseApplyConfiguration(d)` releases a die's intent as an apply configuration, which the client's `Apply` sends. An apply needs a field manager, `client.FieldOwner`:

```go
ac, err := die.ReleaseApplyConfiguration(desired)
applied, err := deployments.Apply(ctx, ac, client.FieldOwner("my-controller"))
```

The object's namespace and name say what to apply to. The server creates it if it isn't there.

**Task 2.** `Apply` applies a Deployment as `Manager`, and returns it as the server has it.

## Conflicts

Two managers may own the same field only if they agree on its value. When a manager applies a different value to a field another owns, the server refuses with a **conflict**, `apierrors.IsConflict(err)`, naming the other manager:

```
Apply failed with 1 conflict: conflict with "autoscaler": .spec.replicas
```

A conflict means two controllers disagree. Usually one of them shouldn't set that field: a Deployment's controller leaves the replicas to its autoscaler. When a manager really should take a field over, `client.ForceOwnership` takes it from the others.

**Task 3.** `Scale` applies only a Deployment's replicas, as another manager. It returns the server's conflict if another manager owns them.

**Task 4.** `ForceScale` is `Scale`, taking the replicas from whoever owns them.

## Put it together

A deploy tool rolls out an image, and scales the Deployment. It applies the Deployment as `Manager`, and the replicas as a manager of their own, `ScaleManager`: if `Manager` applied them, its next apply of the Deployment, without them, would remove them. When an autoscaler owns the replicas, the tool leaves them to it, and still rolls out the image, unless it's told to force them.

**Task 5.** `Deploy` rolls out an image and scales a Deployment, and returns it as the server has it. Without force, a conflict over the replicas leaves them as they are, and isn't an error. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Server-side apply](../../../README.md#server-side-apply) in the README, on how `Clear` and `Empty` are sent.
- Kubernetes' [server-side apply](https://kubernetes.io/docs/reference/using-api/server-side-apply/) documentation.
