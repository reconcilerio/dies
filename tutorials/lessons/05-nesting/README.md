# 5. Nested dies, roots and unions

Real work is rarely flat. You learn to reach deep into a part, to know where you are within it, and to shape just one piece of it.

**What you'll learn**

- reaching into a struct, and writing deep within an object
- a die's root, and its path within it
- stamping part of a die
- unions: fields of which only one may be set

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Dies within dies

A field that's a struct with a die of its own returns that die, a **child**, so a chain of accessors reaches any field:

```go
sa := d.Spec().Template().Spec().ServiceAccountName().Get()
```

A child reads and writes its part of the object it's within, which is the die at the top: its **root**. A child of an immutable die is immutable, and a child of a mutable die is mutable, so writing within a stamp is just a longer chain:

```go
m.Spec().Template().Spec().ServiceAccountName().Set("web-sa")
```

Nothing is copied: a child is a view of its root, and writing to a mutable child changes the root.

**Task 1.** `WithServiceAccount` returns a copy of a Deployment whose pods run as a service account: `.spec.template.spec.serviceAccountName`.

## Root and path

Every die knows where it is:

- `die.Root(d)` returns the root, as a `die.Die`, an interface of any die. A type assertion gets its type back: `die.Root(spec).(*dieappsv1.DeploymentDie)`.
- `DiePath()` returns the path from the root, such as `.spec.template.spec`, as in lesson 1. A root's path is `.`.

**Task 2.** `Owner` returns the Deployment a pod spec is within.

## Stamping a child

`DieStamp` works on children too:

- **On a mutable child,** the function gets the child itself, so its writes change the root. That groups writes to one part of an object:

  ```go
  m.Spec().Template().Spec().SecurityContext().DieStamp(func(sc *diecorev1.PodSecurityContextDieMut) {
  	sc.RunAsNonRoot().Set(true)
  	sc.FSGroup().Set(2000)
  })
  ```

  It returns the child, which you already have.

- **On an immutable child,** the stamp copies the child into a new root, a die of its own, and returns it. The object it came from doesn't change, and the new die's path is `.`.

**Task 3.** `Harden` sets a mutable Deployment's pod security context to run as non-root, as a user, in one stamp of the security context.

**Task 4.** `PodSpecOf` returns a copy of a Deployment's pod spec, as a die of its own, with its service account set. The Deployment doesn't change.

## Unions

Some structs hold one of several fields, such as a probe, which checks with `exec`, `httpGet`, `tcpSocket` or `grpc`, and only one of them. Such a set of fields is a **union**. Writing to one member of a union clears the others, so a die never holds two:

```go
p := probe.DieStamp(func(m *diecorev1.ProbeDieMut) {
	m.HTTPGet().Path().Set("/healthz") // and exec, if it was set, is cleared
})
```

A cleared member is a removal, as `Clear()` makes, so it's sent to the server too.

**Task 5.** `HTTPProbe` returns a copy of a probe that checks an HTTP path, whatever it checked before.

## Put it together

A platform team secures each Deployment before it ships: its pods run as their own service account, as a user who isn't root, and its app container's liveness probe checks `/healthz` over HTTP, whatever it checked before, so the platform's health checks see it.

**Task 6.** `Secure` returns a secured copy of a Deployment, with a service account and a user. Build it from your functions of the tasks above: the probe is a union within the Deployment, as it is within a probe of its own.

## Check it

```sh
mentor test
```

## Going further

- [Immutable and mutable dies](../../../README.md#immutable-and-mutable-dies) in the README, on stamping children.
- A struct embedded in another, as a probe embeds its handler, is flattened: `p.HTTPGet()` reaches the handler's field, and `p.ProbeHandler()` is the handler as a die of its own.
