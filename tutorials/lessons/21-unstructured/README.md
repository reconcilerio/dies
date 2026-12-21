# 21. Unstructured dies

Now you take up the tools of an experienced hand. Sometimes work arrives with no drawing at all: kinds without Go types. You learn to shape it anyway, with unstructured dies.

**What you'll learn**

- dies of kinds without Go types, such as another project's custom resources
- reading and writing them through nodes
- checking a write can be made, in content of any shape
- reaching into part of one with a typed die

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

The functions are of `example.dev/v1` Widgets, which have no Go types.

## Kinds without types

You can't always import a kind's Go types: they might not be known at compile time, or there may be none. Kubernetes code uses `unstructured.Unstructured` for those, a map of maps. `reconciler.io/dies/v2/die/unstructured` has dies of them: `dieunstructured.Object`, immutable, and `dieunstructured.ObjectMut`, mutable. They record intent and release patches like any other die, and they're `metav1.Object`s and `runtime.Unstructured`s, so clients take them.

```go
d := dieunstructured.BlankFor("example.dev/v1", "Widget").DieStamp(func(m *dieunstructured.ObjectMut) {
	m.SetNamespace("default")
	m.SetName("web")
	m.Node().Field("spec").Field("replicas").Set(int64(3))
})
```

**Task 1.** `Widget` returns a new widget with a namespace, a name and replicas.

## Nodes

An unstructured die has no accessors of its own fields, as it doesn't know them. You walk it through **nodes**: `Node()` is its root, and each step returns another node:

| Step                    | Into                                                     |
| ----------------------- | -------------------------------------------------------- |
| `Field(name)`           | an object's field                                        |
| `Item(key, value, …)`   | a list's element by its keys, such as `Item("name", "http")` |
| `Index(i)`              | a list's element by its position                         |

A node reads with `Get()`, an `any` of JSON's types (`int64` for integers, `string`, `bool`, `map[string]any`, `[]any`), and `Has()`, `Keys()`, `Len()` and `Type()`. A mutable die's node writes too: `Set(v)`, `Clear()`, `EmptyObject()` and `EmptyList()`. Writing to an item that isn't there adds it, as `At` does in a list map.

**Task 2.** `Replicas` returns a widget's replicas, and whether it has any.

**Task 3.** `WithPort` returns a copy of a widget with a named port, in `.spec.ports`, a list keyed by name.

## Checking before writing

A typed die's content was checked when it was fed, so its writes can't fail. An unstructured die's content is whatever it was fed: a widget's `.spec` might be a string, where your code expects an object. Writing into it would panic, as any write that can't be made does (lesson 4).

So code that handles content it doesn't control checks first. A node's `Writable()` returns the error a write at it would panic with, or nil, without writing anything:

```go
n := m.Node().Field("spec").Field("replicas")
if err := n.Writable(); err != nil {
	return nil, err // .spec is a string, say
}
n.Set(int64(3))
```

It finds what would stop the write: a step into a value of another kind, a key that matches more than one item, or an index past the end of a list.

**Task 4.** `Rescaled` returns a copy of a widget with replicas, or an error when the widget's content can't hold them.

## A typed die of a part

Often the kind is unknown, but part of it isn't: a pod template is a pod template, whatever it's in. `dieunstructured.JigAs` reads a node through a typed die, with all its accessors, and `JigAsMut` writes through one, to the unstructured die, as intent:

```go
spec := dieunstructured.JigAsMut[*diecorev1.PodSpecDieMut](m.Node().Field("spec").Field("template").Field("spec"))
spec.Containers().At("app").Image().Set("app:2")
```

Such a die is a **jig**: it holds nothing of its own, and its reads and writes go to the die it's of. Lesson 25 makes jigs of your own.

**Task 5.** `AppImage` returns the image of the app container of a widget's pod template, at `.spec.template`, read through a typed die.

**Task 6.** `WithAppImage` returns a copy of a widget whose app container runs an image, written through a typed die.

## Put it together

A rollout tries a new image on a canary before the whole widget: a new widget beside it, named `<name>-canary` in its namespace, with 1 replica, the same ports, and its app container running the new image. A widget whose app runs the image already needs no canary.

**Task 7.** `Canary` returns the canary of a widget for an image, or nil when it needs none. Build it from your functions of the tasks above: a list node's `Len()` and `Index(i)` range over the widget's ports.

## Check it

```sh
mentor test
```

## Going further

- [Unstructured dies](../../../README.md#unstructured-dies) in the README.
- Lesson 22 gives an unstructured die the shape the server merges it by.
