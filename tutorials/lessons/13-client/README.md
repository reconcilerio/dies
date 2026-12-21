# 13. A typed client

So far your work has stayed on your bench. Now you deliver it: the dies client reads and writes objects on a server, and you try it against a fake one first.

**What you'll learn**

- the dies client: reading and writing objects on a server as dies
- testing against a fake server, in memory
- getting, creating and patching, and telling a missing object from an error

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## The dies client

`reconciler.io/dies/client/v2` is a Kubernetes client in the spirit of controller-runtime's, for dies. A `client.Client` sends requests of any kind, and `client.For` makes a **typed client** of one type, whose kind it finds in the scheme:

```go
cms := client.For[*diecorev1.ConfigMapDie](c)
```

A typed client's methods take and return that type:

| Method                       | Does                                                    |
| ---------------------------- | ------------------------------------------------------- |
| `Get(ctx, key)`              | the object of a key: its namespace and name             |
| `List(ctx, opts...)`         | the objects, as a list die (lesson 15)                  |
| `Create(ctx, obj)`           | creates an object, the whole of it                      |
| `Update(ctx, obj)`           | replaces an object, at its resource version             |
| `Patch(ctx, key, patch)`     | patches an object                                       |
| `Apply(ctx, ac, opts...)`    | server-side apply (lesson 14)                           |
| `Delete(ctx, key)`           | deletes an object                                       |

Unlike controller-runtime's client, it never writes to what you give it. It returns what the server returned, as a new die. An immutable die goes in, and an immutable die comes out, with no intent, exactly as the server has it.

```go
cm, err := cms.Get(ctx, client.ObjectKey{Namespace: "default", Name: "palette"})
color := cm.Data().At("color")
```

**Task 1.** `ConfigMaps` returns a typed client of ConfigMaps.

**Task 2.** `Color` returns the color in a ConfigMap's data, or the client's error.

## Errors from the server

A server's errors are apimachinery's, which `k8s.io/apimachinery/pkg/api/errors` asks about: `apierrors.IsNotFound(err)`, `IsConflict`, `IsInvalid` and so on. On an error, the client returns the zero value, a nil die, so check the error first.

**Task 3.** `ColorOr` returns the color, or a default if there's no such ConfigMap.

## Creating

A typed client's `Create` sends the whole of a die, as you built it from a blank, and returns the object as the server has it, with what the server set, such as its resource version.

**Task 4.** `CreatePalette` creates a ConfigMap with a color, and returns it as the server has it.

## Patching with intent

A patch of a die's intent (lesson 11) sends only what you changed, so a change someone else made meanwhile survives. `client.Intent(d)` is such a patch, and `client.KeyOf(d)` is a die's key:

```go
update := cm.DieStamp(func(m *diecorev1.ConfigMapDieMut) {
	m.Data().Set("color", "green")
})
patched, err := cms.Patch(ctx, client.KeyOf(update), client.Intent(update))
```

**Task 5.** `Recolor` changes a ConfigMap's color with a patch of only that change.

## A fake server

`reconciler.io/dies/client/v2/fake` is a client of objects held in memory, which serves requests as the API server does: resource versions, managed fields, conflicts, validation and status subresources. The lessons' tests use it, so you needn't run a cluster:

```go
c := fake.New(schemes.Default(), fake.WithObjects(palette))
```

`schemes.Default()` has the kinds of every die package your program imports.

## Put it together

A tool makes sure a palette has a color, however it finds it: it creates the palette when there's none, recolors it when its color differs, and sends nothing when it's that color already, so that running it again and again changes nothing. It reports what it did: `created`, `recolored` or `unchanged`.

**Task 6.** `EnsureColor` makes sure a palette, a ConfigMap, has a color, with a client of any kind, and reports what it did. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Dies with Kubernetes clients](../../../README.md#dies-with-kubernetes-clients) in the README, and the client's package documentation.
- [`examples/clients/controller`](../../../examples/clients/controller) is a controller written with the dies client.
- [`examples/clients/crclient`](../../../examples/clients/crclient) uses dies with controller-runtime's client.
