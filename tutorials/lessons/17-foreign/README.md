# 17. Dies for another package's types

Not every type comes from your own shop. You learn to make dies for another team's types, and to refine what their package says.

**What you'll learn**

- generating dies for types you don't own, such as another team's library
- aliased types: one import for the types and their dies
- adding markers the other package doesn't have

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

[`course/kitchen`](../../course/kitchen) is a library of Go types without dies: an `Oven`, with a temperature and racks, each at a level. This lesson's package is a die package for it, and <!-- cli -->`mentor test`<!-- /cli --><!-- gui **Run** --> generates the dies, and their aliases, then tests them.

## A die package for another package

The dies of Kubernetes' types, such as `reconciler.io/dies/apis/v2/apps/v1`, are in packages of their own, apart from the types in `k8s.io/api/apps/v1`. Such a die package needs only a `doc.go`, with a marker saying where its types come from:

```go
// +die:types:package=k8s.io/api/apps/v1

// Package v1 has dies for k8s.io/api/apps/v1.
package v1
```

diegen generates a die for each of the other package's types, and finds its objects' kinds from its group and version.

**Task 1.** Mark [`doc.go`](doc.go)'s package for dies of `reconciler.io/dies/tutorials/course/kitchen`.

## Aliased

By default, the die package **aliases** the other package's types and constants, `type Deployment = appsv1.Deployment`, so one import has both the types and their dies: `dieappsv1.Deployment` is an `appsv1.Deployment`, and `dieappsv1.DeploymentDie` its die. `mode=clone` copies the types instead, so the die package doesn't depend on the other package at all.

**Task 2.** Write `Preheat`, which returns a copy of an oven set to a temperature.

## Markers the other package hasn't

The markers that shape a die, such as `+listType=map`, are read from the other package's source. When it lacks one, add it with **metadata**: a declaration of the blank identifier, which adds markers to a type without declaring anything:

```go
// +die:field:name=selector,structType=atomic
type _ = v1.WidgetSpec
```

`+die:field` sets a field's markers, by its wire name: `listType`, `listMapKey`, `mapType`, `structType`, `default`, `nullable`, and more.

**Task 3.** Make an oven's racks a list map, keyed by level, with metadata on `kitchen.OvenSpec`.

**Task 4.** Write `Bake`, which returns a copy of an oven with a dish on the rack at a level.

## Put it together

The kitchen library's own code takes and returns its own `Oven`, a Go value, and knows nothing of dies. Your package's `Oven` is that type, aliased, so your dies feed one and release one with no conversion. A dinner preheats an oven, and puts each dish on the rack at its level, adding a rack the oven doesn't have yet.

**Task 5.** `Dinner` returns a copy of an oven, a kitchen `Oven`, preheated, with dishes by level, adding new racks in the order of their levels. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Dies for types from another package](../../../README.md#dies-for-types-from-another-package) in the README.
- [`apis/`](../../../apis) is the die packages of every built-in type: [`apis/core/v1/unions.go`](../../../apis/core/v1/unions.go) adds unions with metadata.
