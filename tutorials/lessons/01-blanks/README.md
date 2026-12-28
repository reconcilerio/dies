# 1. Blanks and reading fields

Every apprentice starts at the stock rack. Before you shape anything, you learn the blanks a die starts from, and how to read what's on one.

**What you'll learn**

- what a die is, and where the dies for Kubernetes' types come from
- blanks: the starting point of every die
- reading fields through their handles, and telling an unset field from one set to zero
- every die and field knows where it is

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## A die wraps a Kubernetes object

A die holds a Kubernetes value, such as an `appsv1.Deployment`, and gives you an accessor for each of its fields. The dies for Kubernetes' own types are in `reconciler.io/dies/apis/v2`, one package for each API group and version. The packages mirror `k8s.io/api`, so the dies for `k8s.io/api/apps/v1` are in `reconciler.io/dies/apis/v2/apps/v1`:

```go
import dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
```

Each type has two dies: an immutable one, such as `*dieappsv1.DeploymentDie`, and a mutable one, `*dieappsv1.DeploymentDieMut`. This lesson only reads, so it only needs the immutable kind. The next lesson writes.

## Blanks

Every die starts from a **blank**: an empty, immutable die of its type. An object's blank already has its type metadata, its `apiVersion` and `kind`, as a Kubernetes object needs them:

```go
d := dieappsv1.DeploymentDieBlank // a *DeploymentDie: an empty Deployment
```

A blank can't be changed, so it's safe to share. Every die you make starts from one.

**Task 1.** `BlankKind` returns the kind the Deployment blank has.

## Reading fields

Each field has an accessor of the same name. A field that holds a struct, such as a Deployment's `spec`, returns that struct's die, so you can follow the accessors down, as you'd follow a YAML path:

```go
d.Spec().Template().Spec() // the pod spec within the Deployment
```

A field that holds a value, such as a string or a number, returns a **handle** to it. A handle reads with `Get()`, and `Has()` says whether the field is set at all:

```go
d.Metadata().Name().Get() // "" when there's no name
d.Spec().Replicas().Has() // false when replicas aren't set
```

`Has()` matters because a field set to its zero value and a field that isn't there read alike. A Deployment with `replicas: 0` is scaled to nothing, while one without replicas gets the default of 1. `Get()` reads 0 for both, and `Has()` tells them apart.

A list of named items, such as a pod's containers, is looked up by name with `At`:

```go
d.Spec().Template().Spec().Containers().At("app").Image().Get()
```

Lesson 6 has the rest of what lists do. For now, it's enough that **reads never fail**: reading something that isn't there, such as a container the pod doesn't have, reads its zero value.

**Task 2.** `AppImage` returns the image of the container named `app`. The Deployment has a sidecar too, listed first.

**Task 3.** `Replicas` returns the replicas and whether they're set. A Deployment with `replicas: 0` has them set, to 0. One without replicas doesn't have them set.

## Every die knows where it is

Each die and handle knows its location within the object it's part of, as a path such as `.spec.template.spec`. `DiePath()` returns it:

```go
d.Spec().Template().DiePath().String() // ".spec.template"
```

Locations come up again later: they choose what a patch sends, and where a validation error is.

**Task 4.** `ReplicasPath` returns where a Deployment's replicas are, such as `.metadata.name` for its name.

## Put it together

A dashboard shows a line for each Deployment: what its app runs, and how many pods. A Deployment without replicas runs the server's default, 1, and the line says so, and where the field it's missing is, so that someone can set it:

| The Deployment                 | Its line                                      |
| ------------------------------ | --------------------------------------------- |
| app `web:1.4`, `replicas: 3`   | `web:1.4 runs 3`                              |
| app `web:1.4`, `replicas: 0`   | `web:1.4 runs 0`                              |
| app `web:1.4`, no replicas     | `web:1.4 runs 1, as .spec.replicas isn't set` |

**Task 5.** `Summary` returns a Deployment's line. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Using dies](../../../README.md#using-dies), and [Fields](../../../README.md#fields) in the README.
- `reconciler.io/dies/apis/v2` has a package for every group and version of Kubernetes' API.
