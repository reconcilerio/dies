# 23. JSONPath

An experienced hand can point to any spot on a part. You learn to find locations in a die with JSONPath, and to write through what you find.

**What you'll learn**

- finding locations in a die with kubectl's JSONPath expressions
- reaching the root from a part
- writing through what an expression finds

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Finding locations

Accessors reach one field at a time. An expression reaches many: every container's image, or every container but one. `reconciler.io/dies/v2/die/jsonpath` finds locations within a die with kubectl's JSONPath:

```go
images, err := jsonpath.FindValues[string](d, ".spec.template.spec.containers[*].image")
for _, image := range images {
	fmt.Println(image.Get())
}
```

| Function                     | Finds                                    |
| ---------------------------- | ---------------------------------------- |
| `FindValues[V](d, expr)`     | handles that read, such as `die.Value[string]` |
| `FindDies[D](d, expr)`       | immutable dies, such as `*diecorev1.ContainerDie` |
| `FindValuesMut[V](m, expr)`  | handles that write, of a mutable die     |
| `FindDiesMut[M](m, expr)`    | mutable dies                             |

A match is a live location within the die, not a copy, so a write through it is recorded as intent, as any other write.

**Task 1.** `Images` returns the image of each of a Deployment's containers, in order.

## The expressions

- `.` is the die you query, and `$` is its root: a function of a pod spec can reach the namespace of the object it's in, `$.metadata.namespace`.
- `[*]` is every element, and `['a','b']` a union of fields.
- `[?(@.name=='app')]` is a filter, of the elements it matches.

**Task 2.** `Namespace` returns the namespace of the object a pod spec is part of.

**Task 3.** `Sidecars` returns the containers of a pod spec that aren't named `app`.

A field the type doesn't have is an error, rather than finding nothing, so a typo doesn't go unnoticed. A path with no wildcards or filters resolves even when nothing is there yet, so a write through it creates it.

The expression is text the die checks when you find with it, so `FindValuesMut` returns an error: write through matches in a `die.StampE`, whose function returns it.

**Task 4.** `Pin` returns a copy of a Deployment whose every container and init container runs an image.

## Put it together

A cluster pulls the images a platform provides, every container's but `app`'s, which the team builds, through a mirror registry of its namespace's, such as `mirror.prod`: `envoy:1` is pulled as `mirror.prod/envoy:1`. A namespace without a mirror pulls them as they are.

**Task 5.** `Mirror` returns a copy of a Deployment whose containers and init containers but `app` pull their images through its namespace's mirror, of a map of mirrors by namespace. Build it from your functions and expressions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [JSONPath](../../../README.md#jsonpath) in the README.
- Lesson 25 binds a jig's list to locations JSONPath finds, with `jigs.All`.
