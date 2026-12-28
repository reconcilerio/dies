# 9. Feeding and releasing

Material comes into the shop, and parts go out. You learn to feed a die its material and to release what you've made.

**What you'll learn**

- feeding a die: from a Go value, JSON, YAML or a file
- releasing a die: to a Go value or JSON
- why a die keeps fields its Go type doesn't have

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Feeding

Dies exchange values with the code around them: a Go value from a library, JSON from a server, YAML from a file. Putting a value into a die is **feeding** it, and taking one out is **releasing** it.

Feeding replaces a die's value: the feeds take a mutable die, and those that decode return an error when what they're given isn't of the die's type, as content from outside may be anything, so they go in a `die.StampE`, as in lesson 4. You met `die.FeedJSON` there. The `die` package has a function for each other form:

```go
d, err := die.StampE(dieappsv1.DeploymentDieBlank, func(m *dieappsv1.DeploymentDieMut) error {
	return die.FeedYAML(m, data) // or die.FeedJSON(m, data)
})
```

`die.Feed(m, &deployment)` feeds a Go value, which is already of the die's type, so it returns no error, and can go in a `DieStamp`. The die of an object, such as a Deployment, also has it as a method, `m.DieFeed(&deployment)`.

They're functions, rather than methods of each die, so that Go compiles them once rather than for each type of die.

For test fixtures, `die.FeedYAMLFile(dieappsv1.DeploymentDieBlank, "testdata/web.yaml")` reads a file into a new immutable die, with no mutable die to make, and `die.MustFeedYAMLFile` panics on an error, for fixtures in package variables.

**Task 1.** `FromYAML` returns a die of a Deployment's YAML.

**Task 2.** `FromFile` returns a die of a Deployment in a YAML file.

## Releasing

Every die releases, mutable or immutable:

| Release                    | Returns                                |
| -------------------------- | -------------------------------------- |
| `die.Release(d)`           | a copy of its Go value, such as `*appsv1.Deployment` |
| `die.ReleaseJSON(d)`       | its JSON, and an error                 |
| `die.ReleaseYAML(d)`       | its YAML, and an error                 |

The die of an object also has `d.DieRelease()`, which is `die.Release(d)`.

A release is a copy: changing the Go value you get back doesn't change the die.

**Task 3.** `Value` returns a die's Deployment, as a Go value.

**Task 4.** `ToJSON` returns a Deployment's JSON.

## Fields a Go type doesn't have

Kubernetes adds fields to its types with each release. A program built against an older `k8s.io/api` reads an object from a newer server, changes one field, and writes it back. Through a Go struct, the new fields are dropped on the way in, and lost on the way out.

A die keeps them. When it decodes JSON or YAML, it keeps the fields its Go type doesn't have, and encodes them again: what comes out of `die.ReleaseJSON` is what went into `die.FeedJSON`, plus your changes. `die.Release` returns a Go value, so it can't keep them.

## Put it together

An autoscaler reads a Deployment's JSON from a newer server than it was built for, sets its replicas, and sends the JSON back. It mustn't drop the fields its version of Kubernetes doesn't know, or it would erase what others set.

**Task 5.** `Rescale` reads a Deployment's JSON, sets its replicas, and returns its JSON, keeping every field, even those this version of Kubernetes doesn't know. Feed a mutable copy of the blank and write to it, then release it with your `ToJSON`.

## Check it

```sh
mentor test
```

## Going further

- [Feeding and releasing](../../../README.md#feeding-and-releasing) in the README, with every form: raw extensions, unstructured objects and patches.
