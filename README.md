# Dies - immutable, fluent builders for Kubernetes resources <!-- omit in toc -->

[![Go Reference: dies](https://img.shields.io/badge/reference-dies-007d9c?logo=go&logoColor=white)](https://pkg.go.dev/reconciler.io/dies/v2)
[![Go Reference: apis](https://img.shields.io/badge/reference-apis-007d9c?logo=go&logoColor=white)](https://pkg.go.dev/reconciler.io/dies/apis/v2)
[![Go Reference: client](https://img.shields.io/badge/reference-client-007d9c?logo=go&logoColor=white)](https://pkg.go.dev/reconciler.io/dies/client/v2)
[![CI](https://github.com/reconcilerio/dies/actions/workflows/ci.yaml/badge.svg)](https://github.com/reconcilerio/dies/actions/workflows/ci.yaml)
[![codecov](https://codecov.io/gh/reconcilerio/dies/branch/main/graph/badge.svg?token=vyXLcPBdV3)](https://codecov.io/gh/reconcilerio/dies)
[![Contributor Covenant](https://img.shields.io/badge/Contributor%20Covenant-2.1-4baaaa.svg)](CODE_OF_CONDUCT.md)

> [!IMPORTANT]
> Dies v2 is currently experimental, breaking changes may occur. For a stable API, [Dies v0](https://github.com/reconcilerio/dies/tree/release/v0) is recommended.

Dies build and change Kubernetes resources fluently, in tests and in controllers. This project has dies for every built-in Kubernetes API, and a generator, `diegen`, that creates dies for custom resources.

A die records what you change, not just the resulting value. It knows whether you left a field alone, set it to its zero value, or cleared it. So it can send exactly that as a server-side apply or a JSON merge patch, without sending stale values back to the server or clearing what other writers own.

In a workshop, a die is the tool in a press that gives material its shape. A blank is fed in, stamped, and released as a formed part. The names here follow that:

- **Blank:** every die starts from one, such as `DeploymentDieBlank`.
- **Feed:** `die.Feed` and the `die.Feed…` functions give a die its material, such as an object, JSON, YAML, or what the server has.
- **Stamp:** `DieStamp`, the field accessors and `die.StampValue` shape a die, and it records each change as intent.
- **Release:** `die.Release` and the `die.Release…` functions give you the part. `die.ReleaseApplyPatch` and `die.ReleaseMergePatch` release only what was stamped, as a patch.
- **Jig:** a jig holds dies of different shapes the same way, so the same tools work on each.

v2 is a rewrite, and its API is not compatible with v0. The v0 API is documented at [pkg.go.dev/reconciler.io/dies](https://pkg.go.dev/reconciler.io/dies). We skipped v1 so that both versions can be used in a project during the transition.


- [Getting started](#getting-started)
- [Using dies](#using-dies)
	- [Fields](#fields)
	- [Immutable and mutable dies](#immutable-and-mutable-dies)
	- [Feeding and releasing](#feeding-and-releasing)
	- [Errors](#errors)
- [Patch with intent](#patch-with-intent)
	- [Server-side apply](#server-side-apply)
	- [Merge patches](#merge-patches)
	- [Choosing what to send](#choosing-what-to-send)
- [Dies with Kubernetes clients](#dies-with-kubernetes-clients)
	- [Apply configurations](#apply-configurations)
	- [Lists](#lists)
- [Unstructured dies](#unstructured-dies)
	- [Molds: unstructured dies with the server's schema](#molds-unstructured-dies-with-the-servers-schema)
- [Jigs](#jigs)
- [Conversion](#conversion)
- [Observers](#observers)
- [Every element](#every-element)
- [JSONPath](#jsonpath)
- [Validation and defaulting](#validation-and-defaulting)
	- [Checks from markers](#checks-from-markers)
	- [Updates](#updates)
	- [Field errors](#field-errors)
- [Die methods](#die-methods)
- [Creating dies](#creating-dies)
	- [diegen](#diegen)
	- [Dies for types from another package](#dies-for-types-from-another-package)
	- [Dies for your own types](#dies-for-your-own-types)
	- [Markers](#markers)
	- [Generated names](#generated-names)
	- [Names of list maps](#names-of-list-maps)
	- [Generated tests](#generated-tests)
- [Conformance](#conformance)
- [Known Limitations](#known-limitations)
- [Community](#community)
	- [Code of Conduct](#code-of-conduct)
	- [Communication](#communication)
	- [Contributing](#contributing)
- [Acknowledgements](#acknowledgements)
- [License](#license)


## Getting started

New to dies? The [tutorials](tutorials) teach them hands-on, as an apprenticeship in the tool and die shop, one lesson at a time, from the first blank to jigs and observers. Run in a [Codespace](https://codespaces.new/reconcilerio/dies?devcontainer_path=.devcontainer/devcontainer.json) or on your own machine.

[![Open in GitHub Codespaces](https://github.com/codespaces/badge.svg)](https://codespaces.new/reconcilerio/dies?devcontainer_path=.devcontainer/devcontainer.json)

Dies are three modules, released together at the same version, so require them at the same one:

```sh
go get reconciler.io/dies/v2@v2.38.0 reconciler.io/dies/apis/v2@v2.38.0 reconciler.io/dies/client/v2@v2.38.0
```

| Module | What it has |
|---|---|
| `reconciler.io/dies/v2` | The die API (`die`, `fields`, `jigs`, `conversion`, `validation`, unstructured dies, …) and the generator, `diegen`. It depends on apimachinery, not on Kubernetes' API types or client-go. |
| `reconciler.io/dies/apis/v2` | Dies for the built-in APIs: `k8s.io/api`, apiextensions and kube-aggregator. |
| `reconciler.io/dies/client/v2` | A client of dies, its informer cache, fake and streams, CEL validation and a conversion webhook: what needs client-go or the API server's code. |

A version is `v2.<Kubernetes minor>.<patch>`: `v2.38.x` is of Kubernetes 1.38, its `k8s.io/api` and client-go `v0.38.x`. A patch has the dies' fixes and features; a Kubernetes minor, and its API's changes, comes with a new minor. Use only the core and `apis` for dies of the built-in APIs, and add `client` to read and write them.

Dies for the built-in APIs are in `reconciler.io/dies/apis/v2/<group>/<version>`, following the layout of `k8s.io/api`. Each die package aliases the upstream package's types and constants, and re-exports its functions and variables, so one import gives you both the types and their dies, and the helpers that go with the types, such as `diemetav1.Now()`.

```go
import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
)

deployment := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
	d.Metadata().Namespace().Set("default")
	d.Metadata().Name().Set("web")
	d.Spec().Replicas().Set(2)
	app := d.Spec().Template().Spec().Containers().At("app")
	app.Image().Set("registry.example/app:1")
	app.Env().At("MODE").Value().Set("production")
	app.Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: 8080}).Name().Set("http")
})

obj := deployment.DieRelease() // a *appsv1.Deployment
```

## Using dies

Every type with a die has a blank, `<Type>Blank`, to start from. Blanks for objects already have their `apiVersion` and `kind`.

### Fields

Each field has one accessor method, named after the field. What it returns depends on the field's type:

| Field                                  | Accessor returns                                   | For example                                 |
| -------------------------------------- | -------------------------------------------------- | ------------------------------------------- |
| A struct with a die                    | The child die                                      | `d.Spec().Template()`                       |
| A list map, such as containers by name | A `die.ListMap`, whose elements are dies           | `podSpec.Containers().At("app")`            |
| Any other list, such as an atomic list | A `die.List`, whose elements are reached by index | `c.Args().SetValue("--verbose")`, `role.Rules().At(0)` |
| A map with string keys                 | A `die.Map`, such as a `*die.StringMap`            | `d.Metadata().Labels().Set("tier", "web")`  |
| Anything else, held by value           | A `die.Value`, such as a `*die.StringValue`        | `c.Image().Get()`, `c.Image().Set("app:2")` |
| Anything else, held by pointer         | A `die.Optional`, such as a `*die.Int32Optional`, which reads and writes the value | `d.Spec().Replicas().Set(2)`, `.Ptr()`      |

An immutable die's handles read: `die.Value`, `die.Optional`, `die.ListMap` and `die.Map`. A mutable die's handles, `die.ValueMut`, `die.OptionalMut`, `die.ListMapMut` and `die.MapMut`, also write (see [Immutable and mutable dies](#immutable-and-mutable-dies)). Writes return nothing: one the die can't hold panics (see [Errors](#errors)).

Every leaf handle has `Get`, `Has` and `Lookup`; a mutable die's also have `Set` and `Clear`, and lists and maps also have `Empty`:

- `Has` reports whether the field is present, as the server sent it or as you set it. A zero value can be present.
- `Lookup` is `Get` and `Has` together, as a map lookup's comma-ok: `if replicas, ok := spec.Replicas().Lookup(); ok { … }`. A map's and a list map's `Lookup(k)` look up a key, as `At(k)` and `Has(k)` together: `team, ok := d.Metadata().Labels().Lookup("team")`.
- `Set` records the value, even when it's the zero value.
- `Clear` records that the field is absent.
- `Empty` records a list or map that is present and empty.

A list map's elements are found by their keys. `At` returns the element's die, and its first write creates the element with its keys set. List maps also have `Has`, `Lookup`, `Keys`, `Len` and `All`, and a mutable die's have `Remove`, `Set` and `SetValue`. `Remove(k)` returns the element as a die of its own, or nil if there was none. `Set` takes a die of an element, from any root, and `SetValue` a value, `containers.SetValue(corev1.Container{Name: "app", Image: "app:2"})`. Either appends the element if the list has none with its key, or replaces the one it has. To change an element's key, see [Changing an element's key](#changing-an-elements-key). A replacement is recorded as the diff, as `Replace` records one, so fields the element doesn't have are cleared. A Go value doesn't have an `omitempty` field that is empty, as its JSON doesn't: to send a zero value, such as `tty: false`, set the field through its handle. A list map with more than one key, such as container ports keyed by port and protocol, takes a generated key type, such as `ContainerPortDieKey`. A key with a default, such as a port's protocol, which defaults to `TCP`, matches whether it's set or not.

Lists that aren't list maps, such as a container's `args` or a role's `rules`, are `die.List`s. The API server replaces such a list whole, and every write through one writes the whole list, so patches are as they would be for a value. But you needn't build it whole:

- `At(i)` returns the element at index `i`: its die, such as a `*PolicyRuleDie`, where the element type has one, or a `die.Value` where it doesn't, such as a string. Write through it as through any die or handle. Its path is its index, as in `rules[1].verbs[0]` in a validation error. Reading an index the list doesn't have returns zero values, so you can name the location before the list has it, such as to observe it. Writing one panics, as `Remove` of one does, and as a slice's index does; `Append` adds elements, and `Len` says how many there are. A negative index panics.
- `Set(items...)` sets the list to copies of dies or handles of the element type, from any root, immutable and mutable mixed. `SetValue(items...)` sets it to copies of values. Setting no items sets the list present and empty.
- `Append(items...)` and `AppendValue(items...)` append, creating the list if it's absent.
- `Remove(i)` removes an element, moving those after it down one, and `Replace`, `Clear` and `Empty` are as other handles have them.
- `Get`, `Has`, `Lookup`, `Len` and `All` read.

```go
role.Rules().Set(readRule, writeRule.DieMutable())
role.Rules().AppendValue(rbacv1.PolicyRule{Verbs: []string{"watch"}})
role.Rules().At(0).Verbs().AppendValue("list")
c.Args().SetValue("--verbose", "--port=8080")
```

Lists, list maps and maps have functions in place of loops over `All`. A list map's `fn` takes an element's die, which has its key. A list's takes the index and the element's die or handle, and a map's the key and value:

| Method                    | Returns                                                                               |
| ------------------------- | ------------------------------------------------------------------------------------- |
| `Map(fn)`                 | A slice of `fn`'s results, of any type                                                |
| `Reduce(initial, fn)`     | The last result of `fn`, which takes its result for the element before                |
| `Filter(fn)`              | An iterator, as `All`'s, of the indexes or keys and elements that `fn` is true for, which it calls as you range over it |
| `Find(fn)`                | The first element that `fn` is true for, after its index or key unless it's a list map's, and whether there is one: if not, the others are zero, so an element's die is nil |
| `Any(fn)`, `Every(fn)`    | Whether `fn` is true for any, or for all                                              |

```go
images := spec.Containers().Map(func(c *diecorev1.ContainerDie) string { return c.Image().Get() })
```

An element's die reads a key field with a default as absent when it's not set. The key that `All` yields has the default, such as a port's `TCP`.

To remove what matches, range over `Filter`, in an [atomic stamp](#observers) if observers should see one change:

```go
updated, err := pod.DieStampAtomic(func(d *diecorev1.PodDieMut) error {
	containers := d.Spec().Containers()
	for name := range containers.Filter(isSidecar) {
		containers.Remove(name)
	}
	return nil
})
```

A list that isn't a list map moves its elements down as one is removed, so collect the indexes `Filter` yields first, then remove them from the last to the first.

Bytes, which are a base64 string on the wire, and types with JSON of their own stay `die.Value`s.

A struct embedded without a json name, as a `Volume` embeds its `VolumeSource`, is flattened, as on the wire: `vol.Secret()` reaches the source's field directly. The embedded struct has an accessor of its own too, named for its type, for code that works with it whole: `vol.VolumeSource()` is a die of the volume's source fields, and feeding, clearing or replacing it changes only those fields, not the volume's name.

### Repeated keys

A list map should have one element for each key, but an API server may store more: many built-in lists aren't checked, so a container can have two environment variables of one name. A die is liberal in what it accepts and conservative in what it writes:

- **It holds what it's given.** A feed, a decode or a rebase keeps every element, with its unknown fields. `Get()` and the releases return them all, so an object that's read and written back is the same.
- **A key is one element, the last with it,** as the kubelet reads environment variables. `At`, `Has`, `Lookup`, `Len`, `Keys`, `All` and `AtEach` have each key once.
- **A write through a key leaves one element with it,** where the first was, and `Remove` removes them all. Other keys' elements aren't touched.
- **A write doesn't repeat a key** that the list didn't: that panics, as [other mistakes](#errors) do.
- **An apply can't send one.** The server refuses an apply that repeats a key, so releasing one that would is an error. Merge patches and updates send the list as it is.

To reach every element, or to put a list map in another order without giving it whole, use it as an atomic list, by index, with `die.AtomicListOf`, or `die.AtomicListMutOf` to write:

```go
env := die.AtomicListMutOf(app.Env())
env.Remove(0)                 // by index: the first of two of the same name
env.Set(env.At(1), env.At(0)) // in another order
```

Each write through it is of the whole list, so an apply of it takes ownership of every element.

A list map that's given whole keeps the order it's given in, as from `die.StampValue`, `die.Replace` or a handle's `Replace`: init containers run in theirs. What differs is written element by element, which leaves the elements where they were and adds new ones after them. Where that isn't the order given, such as when elements are swapped, or one is added before another, the list is set whole instead, as an atomic list is, so an apply of it takes ownership of every element, too.

Two cases are still refused: an unstructured die's `Item` of a key more than one element has, and a jig that binds one list map to several sources, such as a pod's containers and init containers, when two sources have the same key.

### Changing an element's key

An element of a list map is found by its key, so the key is part of the path to its die, and a write through the die can't change it. A mutable list map's elements have a type of their own, such as `ContainerDieElemMut`: a `ContainerDieMut` whose key only reads. `containers.At("app").Name()` has `Get`, `Has` and `Lookup`, but not `Set` or `Clear`.

An element written whole, as by `die.StampValue`, `die.Feed` or `die.Replace`, still has its key in the value. Leaving the key as it is, or out, is fine: the element keeps it. A different one panics, or is an error of a feed that decodes.

A function of any container takes a `*ContainerDieMut`. An element's `DieMut` is itself as one, without a copy, so its writes are the element's. Its key has a `Set`, which still panics if the key would change:

```go
func pin(c *diecorev1.ContainerDieMut) { c.ImagePullPolicy().Set(corev1.PullIfNotPresent) }

pin(containers.At("app").DieMut())
```

To change a key, remove the element, change it, and set it. `Remove` returns the element as a die of its own, a `*ContainerDieMut` whose key can be written, with its intent and the fields the Go type doesn't have, and `Set` puts it back with them:

```go
ports := c.Ports()
dns := ports.Remove(diecorev1.ContainerPortDieKey{ContainerPort: 53})
dns.ContainerPort().Set(5353)
dns.Protocol().Set(corev1.ProtocolUDP) // each part of the key, in any order
ports.Set(dns)
```

Nothing is checked against the list's other elements until `Set`, which replaces the element that has the key, if there is one. Two elements can swap keys if both are removed first. An element that's removed and set as it was leaves the die as it was, its patches included. One with a new key goes at the end of the list. It's new to the server, so an apply sends it whole, and the server removes the one with the old key only if this manager owned it.

All of this holds through a [jig](#jigs) too, and an element removed from a jig that combines several lists goes back to the one it's from. In a list without keys, or a jig's plain object, an element that's removed and set goes at the end.

Only the keys in a die's path are locked. An element found by its index, as `die.AtomicListMutOf(ports).At(0)`, has none, so any of its fields can be written, and nor has a copy of an element, such as `At(k).DieImmutable().DieMutable()`. The list can't repeat a key after any one write, so change several key fields at once, with `die.StampValue`.

### Immutable and mutable dies

Every die type comes in two: an immutable die, such as `DeploymentDie`, and a mutable die, such as `DeploymentDieMut`. An immutable die only reads. It has no methods that write, and nothing writes to it, so a die you hold never changes underneath you. A mutable die also writes, in place.

Blanks are immutable. `DieStamp` passes a mutable copy of a die to a function, and returns an immutable die of the result, leaving the original unchanged. That lets you capture a die partway through and derive variations from it, which is what makes dies useful for test fixtures:

```go
base := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
	d.Metadata().Name().Set("web")
	d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1")
})

scaled := base.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
	d.Spec().Replicas().Set(3)
})
// base is unchanged
```

Writes can't fail, so neither can a stamp. Work into a die that can fail, such as a feed or a client reading into it, uses `DieStampE`, whose function returns an error, which it returns with the die:

```go
current, err := dieappsv1.DeploymentDieBlank.DieStampE(func(d *dieappsv1.DeploymentDieMut) error {
	return c.Get(ctx, key, d)
})
```

The children of an immutable die are immutable, and those of a mutable die are mutable. On a mutable die, `DieStamp` passes the die itself, which groups writes to part of it, as the condition in [Server-side apply](#server-side-apply) does. `DieStamp` on a die within an immutable one makes the copy a new root, holding the die's current value.

- `DieMutable()` returns a mutable copy of an immutable die, and `DieImmutable()` an immutable copy of a mutable one. Only an immutable die has `DieMutable`, and only a mutable die `DieImmutable`. Both always copy: an immutable die never sees writes to a mutable die it was copied from, or to one copied from it.
- `die.ImmutableDie` and `die.MutableDie` are an immutable and a mutable die of any type, for functions that take only one kind, such as a jig's `Hold` and `HoldMut`. Passing the other kind doesn't compile.
- `die.DeepCopy(d)` copies a die, as the same kind of die.
- `die.StampValue(d, func(r *T))` passes a copy of a mutable die's Go value to a function, for code written for the Go type. The die works out what the function changed, and records it as intent, as writes through its accessors would: a field it sets to its zero value, such as `r.Spec.Paused = false`, is set, not cleared.

Both kinds of object die implement `runtime.Object` and `metav1.Object`. Those interfaces' setters can't return an error, so on an immutable die they panic with `die.ErrImmutable`. A scheme registers the mutable dies, which decode, and the items of a list die are mutable dies.

### Feeding and releasing

Dies convert to and from the forms Kubernetes code uses:

Feeding takes content from elsewhere into a die, so the feeds take mutable dies, and those that decode return an error for content that isn't of the die's type. Every die releases. Feed within a stamp for an immutable die of the value: `DieStampE`, for a feed that returns an error, or `DieStamp`, for one of a Go value, which doesn't:

```go
d := dieappsv1.DeploymentDieBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
	die.Feed(m, deployment)
})
d, err := dieappsv1.DeploymentDieBlank.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
	return die.FeedJSON(m, data)
})
```

`die.Feed` takes a Go value, by pointer, where nil feeds the zero value, and `die.Release` returns one, a copy. Each other form has its own pair of functions. An object's die, such as a `DeploymentDie`, also has these two as methods, `m.DieFeed(deployment)` and `d.DieRelease()`. Neither feed returns an error, as a Go value is already of the die's type: a root die holds any, and, as a write does, a feed of a die within another panics if it can't hold the value, such as one of an element past the end of its list. Use the functions for any other die, such as an object's spec, and in generic code. The rest are only functions, so that their code is compiled once, rather than for each type of die:

| Feed                                                                | Release                                                                        |
| ------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `die.Feed(d, *T)`                                                   | `die.Release(d) *T`                                                            |
| `die.FeedJSON(d, []byte)`                                           | `die.ReleaseJSON(d) ([]byte, error)`                                           |
| `die.FeedYAML(d, []byte)`                                           | `die.ReleaseYAML(d) ([]byte, error)`                                           |
| `die.FeedRawExtension(d, runtime.RawExtension)`                     | `die.ReleaseRawExtension(d) (runtime.RawExtension, error)`                     |
| `die.FeedUnstructured(d, *unstructured.Unstructured)`, objects only | `die.ReleaseUnstructured(d) (*unstructured.Unstructured, error)`, objects only |
| `die.FeedApplyPatch(d, []byte)`, root dies only                     | `die.ReleaseApplyPatch(d) ([]byte, error)`, root dies only                     |
| `die.FeedMergePatch(d, []byte)`, root dies only                     | `die.ReleaseMergePatch(d) ([]byte, error)`, root dies only                     |

Feeds take a mutable die and return only an error. Releases take any die, and return an error for a value that doesn't encode. Each has a `Must` form that panics instead, such as `die.MustReleaseJSON(d)`. An unstructured object is an object, so only object dies feed and release one; a raw extension carries any other die's value.

When a die decodes JSON or YAML, it records which fields were present and keeps any fields its Go type doesn't have, such as fields added in a newer version of the API. Encoding it again gives back what it read: an update from a die doesn't drop fields it doesn't know about. Copies of a die, or of a die within it, have them too, as does what a jig presents.

A Go value can't have those fields, so where one is written to a die, as by `die.StampValue`, `die.Rebase` or a list's `SetValue`, the die keeps the ones it had, for each part of the value that's still there. A list map's element is the one with its key. An element of a list without keys is the one equal to it, or else the one it has the most fields in common with; an element like none of them is new.

Dies are `json.Marshaler`s. Mutable dies are also `json.Unmarshaler`s, and decoding replaces a die's value and discards its intent, so a die decoded from a server's response is exactly what the server has; `die.Rebase` replaces a root's value keeping its intent on top, as after a conflict, to write again. An immutable die's `UnmarshalJSON` fails with `die.ErrImmutable`. Dies for objects also implement `runtime.Object` and `metav1.Object`, so Kubernetes libraries and clients take them directly.

For test fixtures, `die.FeedYAMLFile(DeploymentDieBlank, "testdata/deployment.yaml")` returns an immutable die of a file, and `die.MustFeedYAMLFile` panics rather than returning an error, for fixtures in package variables.

### Errors

A die's reads can't fail. Content is checked where it enters a die: a feed or decode of content that isn't of the die's type, such as a string for a number, is refused, as is a jig of a source it can't hold. What an API server may have stored is held as it is, even [a list map that repeats a key](#repeated-keys). So `Get`, `Has`, `die.Release` and the other reads always have an answer, and return no error.

A die's writes can't fail either, so they return nothing: `Set`, `Clear`, `Empty`, `Remove` and `Replace`, `die.StampValue`, `die.Clear` and `die.Replace`, and so `DieStamp`'s function returns nothing too; `DieStampE`'s returns the error of work that can fail, such as a feed or a client's. A write the die can't hold is a mistake in the code, as an index past the end of a slice is, and panics with a `*die.Error`, as reflect's methods do:

- an element past the end of a list, written or removed: `Len` says how long it is
- a write through a list map's element that would [change the key it's found by](#changing-an-elements-key)
- a write that would give a list map more elements with a key than it had
- a change a jig's transform can't represent in its source
- in an unstructured die, a path that steps into a value of another kind, such as a field of a string; a key more than one element of a list has, as no schema tells it's a list map; and a value that can't be converted to unstructured form

None of these depends on content a die didn't check where it entered, except for an unstructured die's shape, which no schema checked. Code that writes where unstructured content it doesn't know the shape of decides checks first, with a node's `Writable`, as reflect's callers check a `Kind` (see [Unstructured dies](#unstructured-dies)).

```go
updated := current.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
	d.Spec().Replicas().Set(3)
	d.Spec().Template().Spec().Containers().At("app").Image().Set(image)
})
```

To copy a value from one location to another of the same type, such as from a desired object to the current one, a mutable handle's `Replace` and `die.Replace`, for a mutable die, take the source location: a die or handle, immutable or mutable, of any root, the same one included. The destination gets a copy of the source's value, recorded as intent, on a root die as on a child: what differs is written as writes of each change would be, so the intent is the diff, as if you'd applied it by hand. A map's keys and a list map's elements are diffed one by one, fields and keys the source doesn't have are cleared, and nothing is written where the two are the same. The [fields the Go type doesn't have](#feeding-and-releasing) are copied as well, but aren't cleared, as the source may not know of them. If the source is absent, the destination is cleared. The copy shares nothing with the source, so later writes to either aren't seen by the other:

```go
current.Metadata().Labels().Replace(desired.Metadata().Labels())
die.Replace(current.AggregationRule(), desired.AggregationRule())
```

Errors are where dies meet the world outside them. The feeds that decode, such as `die.FeedJSON`, return one for content that doesn't decode as the die's type, or that a jig's source can't hold. `die.Feed` and an object die's `DieFeed`, of a Go value, don't. `die.Rebase` returns one, and leaves the die as it was, when the intent doesn't fit an unstructured value of another shape, such as a field set in a `spec` that is now a string. In a test, `dietesting.NoError(t, errs...)` fails the test with the first error: `dietesting.NoError(t, die.FeedYAML(d, data))`.

Functions that can fail for other reasons return an error too: the release functions, such as `die.ReleaseJSON`, for a value JSON can't encode, and functions that take an expression or content from elsewhere, such as `jsonpath.Find`, `dieunstructured.GetAs`, molds' `Blank` and `Cast`, and a jig's `Clamp`, `Hold`, `HoldMut` and `HoldUnstructured`. Each has a `Must` form that panics with the error instead, for content you know, as Go's `regexp.MustCompile` does: `die.MustReleaseJSON`, `jsonpath.MustFind`, `jig.MustHold`. Defining a jig, usually in a package variable, uses `MustClamp`, as a mistake in a definition is a mistake in the code. Defining a [conversion](#conversion) has only forms that panic, for the same reason.

Mistakes in the code panic, as Go's own APIs do. They don't depend on the data, so a test catches them the first time it runs:
- **A root's operation on a die within another, or on a jig,** such as releasing or feeding a patch.
- **A scope's location within a die of another type.**
- **A jig location the jig doesn't bind for its source, written,** or an aggregate list cleared or emptied whole, or an element added where it could go to more than one list. `jigs.IsBound` says whether a jig binds a location; a location it doesn't bind reads as absent.
- **A write the die can't hold,** as listed above, `die.Feed`'s too. An unstructured read of a place a write couldn't reach reads as absent, and `Type`, `Has`, `Len` and `Writable` say what a node holds, so careful code never panics. A key that isn't unique in an unstructured list, which has no schema to tell it's a list map, panics where `Item` uses it, read or written; `Find` with a filter finds every element with a key.
- **Interface implementations,** such as `metav1.Object`'s setters, can't return an error. They panic on an immutable die. Write through a mutable die's own accessors instead.
- **A broken die definition,** whether generated or hand-written, such as an unknown die tag, or a field table that doesn't match its type. Generated dies' tests catch them.

A jig checks its source once, when it's made. A change made to the source directly, not through the jig, that leaves the jig unable to hold it, such as the same container name in two lists an aggregate binds, makes the jig's reads panic: take care when changing the same content through two dies.

Use `errors.As` with `*die.Error` to tell a die's error from another, and `errors.Is` with `die.ErrImmutable` for a write to an immutable die, such as through `metav1.Object`'s setters. A cause, such as a JSON syntax error, is wrapped.

## Patch with intent

A die is a value plus a record of what you changed: its intent. Patches are encoded from the intent, never from the whole Go value, so:

- a field you didn't touch is never sent, even when its Go type would encode it as `null`
- a zero value you set, such as `replicas: 0` or `paused: false`, is sent
- a field you cleared is sent as removed

Reads see the value with the intent applied. Feeding a root die replaces its value and discards its intent. `die.Intent(d)` describes the intent, one change per line, which helps when debugging.

Patches can be fed too. `die.FeedApplyPatch` and `die.FeedMergePatch` take a patch as the die's intent, over the value it already has, so releasing the same kind of patch sends it back. Use them to inspect a patch from elsewhere through a die's accessors, or to replay one against another value. A merge patch fed to the value it was made against reproduces the change, lists included, which a merge patch sends whole. An object in a patch adds to what the value has, so `securityContext: {}` keeps a security context the value has, and makes an empty one where it has none. Fields the die's type doesn't have aren't fed, but for those within a value that's replaced whole, such as a merge patch's list. An unstructured die follows its mold where it has one; without one, its lists are set whole.

### Server-side apply

`die.ReleaseApplyPatch(d)` encodes the intent as a server-side apply request, identified by the object's `apiVersion`, `kind`, `name` and `namespace`. The manager applying it owns exactly the fields it sent:

- `Clear` on a field sends `null` where the server accepts it: the manager owns the field, and it's absent. A server that converts objects through Go types accepts `null` for any field; that covers built-in types, and aggregated APIs such as sample-apiserver's. A custom resource's validation rejects `null` unless the field is `nullable`, so for a custom resource, `Clear` sends `null` only for fields marked `+nullable`, and otherwise leaves the field out, which removes it only if this manager owned it. Typed dies treat types from `k8s.io` as served from Go types. Unstructured dies with the server's schema tell from the schema itself.
- `Empty` sends `[]` or `{}`: the manager owns an empty list or map.
- A list map is sent by its keys, and the server refuses an apply that repeats one, so releasing an apply that would is an error: see [Repeated keys](#repeated-keys). An element whose [key was changed](#changing-an-elements-key) is sent whole.
- Removing a list-map element or a map entry leaves it out of the apply. An apply can't remove what another manager owns. The server removes what this manager owned and no longer applies. Sending `null` for a map entry would set it to `""` instead.
- A struct the server replaces whole, such as a `LabelSelector` or an `ObjectReference` (`+structType=atomic`), keeps its child die, but is sent whole.

```go
status := dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
	available := d.Status().Conditions().At(dieappsv1.DeploymentAvailable)
	d.Metadata().Namespace().Set(namespace)
	d.Metadata().Name().Set(name)
	d.Status().ObservedGeneration().Set(generation)
	available.Status().Set(diecorev1.ConditionTrue)
	available.Reason().Set("Reconciled")
})

body, err := die.ReleaseApplyPatch(status, die.Subresource("status"))
// ...
// the object as the server has it after the apply, such as its new resource
// version: decoding the response discards the apply's intent
applied, err := status.DieStampE(func(d *dieappsv1.DeploymentDieMut) error {
	return c.Status().Patch(ctx, d, client.RawPatch(types.ApplyPatchType, body), client.FieldOwner("my-controller"))
})
```

A client decodes the server's response into the object you pass it, so that object has to be mutable, and you need a reference to it to see the result: `DieStampE` passes the client a mutable copy of an immutable die, and returns the result as a new immutable die, with the client's error. Passing an immutable die to a client directly fails: it isn't the type the scheme registers, and it can't be decoded into.

Decoding replaces the die's value and discards its intent, as a feed does, so the die a client returns is exactly what the server has. This matters after an apply, because the server doesn't always do what the apply asked: a field the apply left out, for example, stays as another manager set it. To make the same change again over what the server returned, as after a conflict, use `die.Rebase`, which replaces a root's value and keeps its intent on top. It takes a Go value, so fields that the Go type doesn't have stay as the die had them, even if they've changed on the server.

An apply is all of a manager's intent. If a manager applies from server state with one change, it gives up every other field it owned, and the server removes them. Build applies from a blank, as a reconciler does above, or make the change as a different manager.

### Merge patches

`die.ReleaseMergePatch(d)` encodes the intent as a JSON merge patch (RFC 7386) against the value the die was fed. Only what you changed is sent, so concurrent changes to other fields survive. A merge patch can only replace a list whole, so a change to a list sends the whole list as the die has it, with the fields of its elements that their Go type doesn't have. A value the current state doesn't have is sent however empty it is, such as `paused: false` or `emptyDir: {}`.

```go
// the current state, read from the server
current, err := dieappsv1.DeploymentDieBlank.DieStampE(func(d *dieappsv1.DeploymentDieMut) error {
	return c.Get(ctx, key, d)
})
if err != nil {
	return err
}

// the update, a change to the current state
update := current.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
	d.Spec().Replicas().Set(0)
	d.Metadata().Labels().Remove("canary")
})

// the patch, from the update's intent against the current state
body, err := die.ReleaseMergePatch(update)
// ...

// the patched state, as the server has it after the patch
patched, err := current.DieStampE(func(d *dieappsv1.DeploymentDieMut) error {
	return c.Patch(ctx, d, client.RawPatch(types.MergePatchType, body))
})
```

The patch is sent with the current die, which has no intent, so the patched die is exactly what the server returned. Each step is a die of its own, and none of them changes another.

### Strategic merge patches

`die.ReleaseStrategicMergePatch(d, scopes...)` releases the intent as a strategic merge patch, merged by the Go type's patch strategies, as the API server merges a built-in kind: a list it merges by key, such as a pod's containers, sends only the elements written, by their keys, so a container another writer added meanwhile survives, where a merge patch would send the whole list. The dies client sends one with `client.StrategicIntent(d)`. A die without a Go type, such as an unstructured die, has no strategies, and the API server doesn't take a strategic merge patch of a custom resource either: use a merge patch or an apply.

Where a list repeats its merge key, such as a container's ports `53/UDP` and `53/TCP`, which a strategic merge patch knows only by their number, a patch that changes the list sends it whole, with `$patch: replace`, as a merge by the key would lose an element.

### Choosing what to send

A patch is released from all of a die's intent, or from the part that scopes keep. A scope is part of releasing a patch, not of the die, so the die keeps all of its intent:

- `die.Subresource("status")` keeps only the intent for a subresource.
- `die.MainResource()` drops the intent for every subresource.
- `die.Only(locations...)` and `die.Except(locations...)` keep or drop the intent at locations, such as `die.Only(d.Spec().Replicas(), d.Metadata().Labels())`, or [in every element](#every-element) of a list, such as `die.Only(podSpec.Containers().AtEach().Image())`. `Except` leaves a field out of a container that was set whole, too. What can only be sent whole, as a list is by a merge patch, has the field as the die has it.

```go
status := die.Subresource("status")
body, err := die.ReleaseApplyPatch(d, status)
ac, err := die.ReleaseApplyConfiguration(d, status)
```

`die.ReleaseApplyPatch`, `die.ReleaseMergePatch` and `die.ReleaseApplyConfiguration` take scopes, and a scope can be kept in a variable for each of them. Scopes passed together each narrow what the one before kept. Intent a scope leaves out is folded into the value the patch is made against, identity included, so only the kept intent is sent.

Two functions help too:

- `die.Tare(d)` folds the intent into the value, so the current value is what later writes are measured from, as taring a scale makes what's on it the new zero. A field that was cleared stays absent, even one that Go encodes when it's empty. Tare after a successful write, or before changes that should be intent of their own.
- `die.Fields(d)` lists the fields a die manages. Each entry is a location too, for a scope.

## Dies with Kubernetes clients

Each die package registers its object dies, and the list dies for them, in a scheme, with the `AddToScheme` of the version package, such as `dieappsv1.AddToScheme`. Register the group versions your program uses: nothing registers every group, as a binary of the dies of every group is several times the size of one of a few. `schemes.NewBuilder` combines several packages' builders into one. With the dies in a client's scheme, you read and write objects as dies:

```go
scheme := runtime.NewScheme()
_ = schemes.NewBuilder(diecorev1.SchemeBuilder.Add, dieappsv1.SchemeBuilder.Add).AddToScheme(scheme)

config := rest.CopyConfig(restConfig)
// controller-runtime sends the types client-go knows as protobuf, unless told
// otherwise; dies are JSON
config.ContentType = runtime.ContentTypeJSON
c, err := client.New(config, client.Options{Scheme: scheme})

d, err := dieappsv1.DeploymentDieBlank.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
	return c.Get(ctx, client.ObjectKey{Namespace: "default", Name: "web"}, m)
})
// ...
replicas := d.Spec().Replicas().Get()
```

A scheme maps a kind to one Go type, so a scheme can't have both a kind's upstream type and its die, or both its dies. Each die package's `SchemeBuilder` registers its kinds in three categories, from `reconciler.io/dies/v2/die/schemes`: `schemes.Types`, the Go types the dies are of; `schemes.Dies`, the immutable dies; and `schemes.DieMuts`, the mutable dies, which `AddToScheme` registers. A list die is the list's die of both categories of dies. `SchemeBuilder.AddToSchemeAs(c)` returns an `AddToScheme` for one category, for anything that takes one, and `SchemeBuilder.AddToComposite` registers every category in a `schemes.Composite`, which holds a scheme of each:

```go
cs := schemes.NewComposite()
_ = apis.SchemeBuilder.AddToComposite(cs)

gvk := dieappsv1.SchemeGroupVersion.WithKind("Deployment")
d, _ := cs.New(gvk, schemes.DieMuts)    // a *DeploymentDieMut; Types gives an *appsv1.Deployment, Dies a *DeploymentDie
kinds, _, _ := cs.ObjectKinds(dieappsv1.DeploymentDieBlank) // the kinds of an object of any category
scheme, _, _ := cs.SchemeFor(d)                          // the scheme a client of d's type takes
```

A composite scheme is a `runtime.ObjectTyper` of objects of every category. `SchemeFor` finds an object's scheme by its Go type. A type in more than one scheme, such as a list die or apimachinery's meta types, is found in the first of Types, DieMuts and Dies that has it, and an unstructured object's scheme is that of Types. A Go type that isn't a `runtime.Object`, as a cloned type isn't, isn't registered. A group's `SchemeBuilder` is made of its versions', by their `Add` methods: `schemes.NewBuilder(appsv1.SchemeBuilder.Add, appsv1beta1.SchemeBuilder.Add)`.

A client strips the type metadata of a typed object as it decodes it. Dies don't treat that as intent, and an apply patch fills in the object's `apiVersion` and `kind` from its die type.

### Apply configurations

Functions of the `die` package convert between a die's intent and an apply configuration:

- `die.ReleaseApplyConfiguration(d, scopes...)` returns the intent of any root die as an apply configuration, for controller-runtime's `client.Apply`, and `die.MustReleaseApplyConfiguration(d)` panics rather than returning an error. Once applied, its `Result()` has what the server returned.
- `die.ReleaseApplyConfigurationAs[AC](d)` returns the intent as an apply configuration of a type of client-go's, for clients and tools that take one, such as typed clientsets.
- `die.FeedApplyConfiguration(d, ac)` feeds one of any type in as intent, such as what client-go's `Extract` functions find a manager owns.

As with other client operations, the client decodes the server's response into the apply configuration you pass, so keep a reference to it:

```go
ac, err := die.ReleaseApplyConfiguration(deployment)
// ...
err = c.Apply(ctx, ac, client.FieldOwner("my-controller"))
// ...
// the object as the server has it after the apply
actual, err := dieappsv1.DeploymentDieBlank.DieStampE(func(d *dieappsv1.DeploymentDieMut) error {
	return die.FeedJSON(d, ac.Result())
})
```

### Lists

A list die, such as `dieappsv1.DeploymentListDie`, is a plain Kubernetes list whose items are mutable dies, as the scheme registers them. Clients list into it, and `meta.ExtractList` and `meta.SetList` work with it.

```go
list := diecorev1.NewConfigMapListDie()
err := c.List(ctx, list, client.InNamespace("default"))
for _, cm := range list.Items {
	_ = cm.Data().At("color")
}
```

## Unstructured dies

`reconciler.io/dies/v2/die/unstructured` has dies for objects with no Go type, such as custom resources you don't have types for. An unstructured die is a `runtime.Unstructured`, so controller-runtime's client takes it without any registration. It's immutable, `dieunstructured.Object`, or mutable, `dieunstructured.ObjectMut`, records intent and encodes patches like any other die. You traverse it through nodes: an `Object`'s `Node` reads, and an `ObjectMut`'s `NodeMut` also writes.

```go
d := dieunstructured.BlankFor("example.dev/v1", "Widget").DieStamp(func(d *dieunstructured.ObjectMut) {
	d.SetNamespace("default")
	d.SetName("web")
	ports := d.Node().Field("spec").Field("ports")
	ports.Item("name", "http").Field("port").Set(int64(80))
})
```

- `Field` steps into an object field, `Item` into a list element by its keys, and `Index` into a list element by position. A write through an `Item` can't change the fields it's found by: find the element by its `Index` to do that.
- `Find` returns the nodes that a JSONPath expression matches, each where it is in its list: by its keys if the die's [mold](#molds-unstructured-dies-with-the-servers-schema) says it's a list map, and otherwise by its index. So a condition found by its status can have its status written. `Item` finds an element by the mold's keys too, whichever fields it's given.
- `Get`, `Has`, `Lookup`, `Keys`, `Len` and `Type` read a node, and `Set`, `Clear`, `EmptyObject` and `EmptyList` write a `NodeMut`.
- A write panics where the content's shape doesn't allow it, as any die's write the die can't hold does: a path that steps into a value of another kind, such as a field of a string, an `Item` key more than one element of the list has, or an `Index` past the end of its list. A value that isn't there yet is of the kind the first write within it makes it: an object, of a `Field`, or a list, of an `Item`. Nothing checked the shape of unstructured content when it was fed, so code that writes where content it doesn't know decides checks first: `Writable` returns the error a write at a node would panic with, without writing.

```go
n := d.Node().Field("spec").Field("args").Index(2)
if err := n.Writable(); err != nil {
	return err
}
n.Set("--verbose")
```
- `dieunstructured.JigAs[*diecorev1.ContainerDie](node)` gives an immutable typed die for part of an immutable unstructured object, and `JigAsMut[*diecorev1.ContainerDieMut](node)` a mutable one for part of a mutable object, whose writes go to that object. `GetAs` gives a typed copy.
- `dieunstructured.NewList` and `ListFrom` make unstructured list dies.

### Molds: unstructured dies with the server's schema

Without a mold, an unstructured die has to guess how the server merges each part of the object in an apply:
- Every object is treated as a map, so a field it clears is left out.
- Every list is treated as atomic, so a write within one sends the whole list, and the manager applying it owns every element.
- It can't recognize atomic structs, so it sends only the fields that changed, and the server replaces the struct with them.

A mold gives material its shape. Here, a mold is a kind's OpenAPI v3 schema as the server publishes it, and it gives an unstructured blank the structure the server merges by. `dieunstructured.Molds` makes blanks in their kind's mold, so their applies merge as a typed die's do:

```go
dc, err := discovery.NewDiscoveryClientForConfig(restConfig)
// ...
molds := dieunstructured.NewMolds(client.OpenAPISpecs(dc.OpenAPIV3()))
// or, of a dies client's discovery: molds, err := client.MoldsOf(c)

blank, err := molds.Blank(schema.GroupVersionKind{Group: "example.dev", Version: "v1", Kind: "Widget"})
// ...
widget := blank.DieStamp(func(d *dieunstructured.ObjectMut) {
	d.SetNamespace("default")
	d.SetName("web")
	d.Node().Field("spec").Field("match").Field("note").Clear()
})
```

Molds read OpenAPI documents from a `dieunstructured.Specs`, so the dies' core doesn't depend on client-go: `client.OpenAPISpecs` adapts client-go's OpenAPI client, and `dieunstructured.StaticSpecs` are documents at hand, such as a server's saved for a test.

Dies make no requests of their own: `Molds` reads the schemas through the OpenAPI client you give it, such as a discovery client's `OpenAPIV3()`, or client-go's cached client in front of it. It reads each group version's schema once, when it first makes a blank of one of its kinds, and keeps it until the server changes it. `molds.Cast(d)` returns an immutable unstructured die in its kind's mold, and `molds.CastMut(d)` gives a mutable one its mold in place, such as an item of a list a client listed into. `dieunstructured.BlankFor(apiVersion, kind)` makes a blank without a mold.

Caveats:

- **A die's mold is the schema the server served when its blank was made.** Make a blank again to pick up a changed CRD.
- **A CRD's schema is published shortly after the CRD is established,** not with it, so making a blank right after installing a CRD can fail until the schema appears.
- **The die still guesses where the schema doesn't say,** such as below `x-kubernetes-preserve-unknown-fields`.
- **Only apply patches use the mold.** Merge patches don't need it: RFC 7386 merges objects and maps alike, and replaces lists.
- **Defaults aren't used,** so a list-map key left to its default, such as a port's protocol, doesn't match the element with the default set.
- **Subresources aren't known,** so `die.Subresource` and `die.MainResource` have no effect.
- **A client zeroes the object it decodes into, mold included.** `DieStampE` keeps the mold: `got, err := blank.DieStampE(func(d *dieunstructured.ObjectMut) error { return c.Get(ctx, key, d) })`. A die passed to a client directly loses it, as do the items of a list a client lists into; `For` gives them their mold back.

## Jigs

A jig holds material in place so that a tool can work on it. A jig here holds dies of different types as one type, such as anything with a pod template, so the same code works on all of them. Each binding pairs a location of the jig's type with a location of a source type. Both are navigated from blanks, so a mismatched binding doesn't compile:

```go
var PodSpecableJig = jigs.NewJig(PodSpecableDieBlank).
	MustClamp(dieappsv1.DeploymentDieBlank,
		jigs.Bind(PodSpecableDieBlank.Metadata(), dieappsv1.DeploymentDieBlank.Metadata()),
		jigs.Bind(PodSpecableDieBlank.Template(), dieappsv1.DeploymentDieBlank.Spec().Template()),
	).
	MustClampUnknownKinds(
		jigs.BindPath(PodSpecableDieBlank.Metadata(), ".metadata"),
		jigs.BindPath(PodSpecableDieBlank.Template(), ".spec.template"),
	)

ps, ok, err := PodSpecableJig.HoldMut(workload)
// ...
if ok {
	ps.Template().Spec().Containers().At("app").Image().Set("app:2")
}
```

A jig holds nothing of its own. Its writes go to the source, and the source's patches carry them. `Hold` takes a `die.ImmutableDie` and returns an immutable die of the jig's type, which reads; `HoldMut` takes a `die.MutableDie` and returns a mutable one, which also writes. A read-only jig of a mutable die would see its writes, so `Hold` doesn't take one. Either takes unstructured dies too, and `HoldUnstructured` takes an `*unstructured.Unstructured`, which the jig changes in place. `jigs.BindVia` converts between shapes that differ, and `jigs.Elements` lifts a transform of elements to lists of them, matching each element to the source element of the same key, so what the jig doesn't show of each is kept.

`jigs.BindAll` binds a jig's list map to several source locations at once, such as a pod template's containers and init containers. Each element goes back to the location it came from, and an order given to the list, as by `die.StampValue`, is that of each source's elements: it doesn't move one to another source. A source can be within [every element](#every-element) of another list: `jigs.Each(PodDieBlank.Spec().Containers().AtEach().Ports())` is the ports of all the containers, which can be changed and removed but not added to, as which list to add to is unknown. `jigs.All` finds the elements with a JSONPath expression, each match an element, with wildcards and unions. Bindings are values, so a jig can be built at run time, such as from a ServiceBinding `ClusterWorkloadResourceMapping`, which says by JSONPath where a kind keeps its containers, with an element jig presenting each container by paths within it:

```go
container := jigs.NewJig(diecorev1.ContainerDieBlank).MustClampUnknownKinds(
	jigs.BindPath(diecorev1.ContainerDieBlank.Name(), ".id"),
	jigs.BindPath(diecorev1.ContainerDieBlank.Env(), ".vars"),
)
workload := jigs.NewJig(WorkloadDieBlank).MustClampUnknownKinds(
	jigs.BindPath(WorkloadDieBlank.Metadata(), ".metadata"),
	jigs.BindPath(WorkloadDieBlank.PodAnnotations(), ".spec.podMetadata.annotations"),
	jigs.BindAll(WorkloadDieBlank.Containers(), jigs.AllVia(".spec.steps[*]", container)),
	jigs.BindPath(WorkloadDieBlank.Volumes(), ".spec.volumes"),
)
```

See [`examples/jigs/v1`](examples/jigs/v1) for complete examples.

## Conversion

A custom resource with more than one version needs a conversion webhook, which the API server calls to convert objects between versions. With dies, a conversion between two types is a jig: it binds the locations of one version to those of the other. `reconciler.io/dies/v2/die/conversion` builds the conversion from those bindings.

One version is the hub, usually the storage version, and each other version is a spoke. A spoke is converted to and from the hub, so a conversion between two spokes goes through the hub. You define a converter from the hub's blank, with a spoke for each other version:

```go
var Conversion = conversion.New(sprocketv2.SprocketDieBlank).
	AddSpoke(sprocketv1.SprocketDieBlank,
		jigs.Bind(sprocketv1.SprocketDieBlank.Spec().Size(), sprocketv2.SprocketDieBlank.Spec().Teeth()),
		jigs.BindVia(sprocketv1.SprocketDieBlank.Spec().Image(), sprocketv2.SprocketDieBlank.Spec().Image(), ImageReference),
		jigs.Bind(sprocketv1.SprocketDieBlank.Status().ObservedGeneration(), sprocketv2.SprocketDieBlank.Status().ObservedGeneration()),
	)
```

One set of bindings converts both ways. `jigs.Bind` binds a value that's the same in both versions, even if it's renamed. `jigs.BindVia` binds a value whose shape changes, through a transform that must be lossless, as a jig's are. The conversion copies a binding only where the source has a value, so a field left unset stays unset, and a field set to its zero value stays set. The metadata is bound as it is, because the API server lets a conversion change only labels and annotations.

A conversion needs every version of the resource, so define it in a central location, like the API group's package. A version's package then needn't load the other versions, and different kinds in the group can have different hub versions without an import cycle.

The bindings needn't cover every field, as a field of one version may have no place in the other. What a conversion drops, it stashes in an annotation of the converted object, named for the version it came from: `conversion.dies.reconciler.io/v1` holds what a conversion from v1 dropped. Converting back restores the stash and removes the annotation, so a round trip changes nothing. A restore fills only fields the conversion left unset, so a stale stash can't overwrite a value changed in the other version. `WithStashAnnotation` sets another prefix for the annotations. The prefix becomes part of the stored data: a stash under an old prefix isn't restored after you change it.

A list map whose elements differ between versions binds element by element, through a jig of the elements: `jigs.BindAll(v1.Spec().Gears(), jigs.EachVia(v2.Spec().Gears(), GearJig))`. Each element converts through the jig, and what an element loses is stashed with its keys and restored to the element with the same keys, wherever it is, so reordering the list in the other version loses nothing. Any other list binds whole, through a lossless transform. See [`examples/sprocket`](examples/sprocket) for a complete example, with a renamed field, a field whose shape changes, a field in each version that the other doesn't have, and gears whose fields differ between versions.

Each version's group, version and kind are those its die package records from the type's `+die:object` marker, so only object dies can be versions. A definition that can't convert panics: a spoke of another kind, a second conversion of the same version, or a binding to another type. Each of these is a mistake in the code. `AddSpoke` and `WithStashAnnotation` return a new converter, leaving the one they're called on unchanged. `Convert` returns an error for problems at run time: an object of another kind, a version the converter doesn't know, or a value a transform can't represent.

`reconciler.io/dies/client/v2/conversion/webhook` serves a converter as the webhook:

```go
mux.Handle("/convert/sprockets", webhook.Handler(sprocket.Conversion))
```

Register it in the CRD with the `Webhook` conversion strategy, `conversionReviewVersions: [v1]`, and the CA that signs the webhook's serving certificate.

## Observers

An observer is a function a die calls after each change to it. A mutable die's `DieObserve` observes the die itself, and `die.Observe` returns an observed copy of an immutable one. The function gets the die, mutable, as the change left it, so it can write in response, and a `die.Change` holding immutable dies of it before and after. They make it explicit that a change is only read. They read as dies do, so they tell an unset field from one set to zero, and each is within its root as it was then.

```go
deployment.Spec().DieObserve(func(spec *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie]) {
	replicas := c.After.Replicas()
	spec.Paused().Set(replicas.Has() && replicas.Get() == 0)
})
```

A mutable die's fields and collections have `DieObserve` too. The observer is called with the mutable handle, whose `DieRoot`, or `die.Root` of a die, is the changed die, so it can write anywhere in it. The change holds the immutable handles, such as a `die.Value` or `die.ListMap`, whose `Has` says whether it's present:

```go
deployment.Spec().MinReadySeconds().DieObserve(func(v *die.Int32ValueMut, c die.Change[*die.Int32Value]) {
	if !c.After.Has() {
		v.Set(10) // cleared, not set to zero
	}
})
```

`d.DieObserveAt(location, fn)` observes a location within a die, and says which die the observer is registered on. A copy of a die within another, such as of a pod spec, keeps the observers registered at or below it. `DieObserve` registers one at the location, so a copy of any die that has the location keeps it; `DieObserveAt` registers it at `d`, so only a copy of `d`, or of a die `d` is within, does. One registered on `AtEach` is on each element, so a copy of a container keeps the observers of `Containers().AtEach()`. It panics if the location is of another die. An editor can complete the callback of a location's `DieObserve`, but not of `DieObserveAt`, whose types depend on the location.

To observe each element of a list map, observe its `AtEach`, a location of every element, or a location within it, such as `Containers().AtEach().Image().DieObserve(fn)`. The observer is called once for each element a change added, removed or changed there, with that element's location and its own change, so elements come matched by key, and elements that didn't change aren't called. For an added element, `die.Has(c.Before)` is false, and for a removed one, `die.Has(c.After)` is false and the die it's called with reads as absent. See [Every element](#every-element) for what else takes one.

The condition sets in [`examples/conditions`](examples/conditions) keep a happy condition, such as Ready, the aggregate of the conditions it depends on, observing the whole list. `conditions.LastTransitionTime` observes each condition, and updates its `lastTransitionTime` when it changes:

```go
ready := conditions.NewConditionSet("Ready", "Configured", "Deployed")

blank := widgetv1.WidgetDieBlank.DieStamp(func(m *widgetv1.WidgetDieMut) {
	m.Status().Conditions().DieObserve(ready.Observe)
	m.Status().Conditions().AtEach().DieObserve(conditions.LastTransitionTime(metav1.Now))
})

widget := blank.DieStamp(func(d *widgetv1.WidgetDieMut) {
	// Ready becomes Unknown, waiting for Deployed
	die.StampValue(d.Status().Conditions().At("Configured"), func(c *metav1.Condition) {
		c.Status, c.Reason = metav1.ConditionTrue, "Applied"
	})
})
```

- **A change is compared, not just written.** After each write, each observer whose location the write may have reached reads it again. The observer is called only if the value differs from what it last saw. The change's `Before` is what it last saw, so writes it didn't see individually arrive together.
- **Observers cascade.** An observer's writes notify the die's other observers in turn. With condition sets where A and B make C, and C and D make E, marking B updates C and then E. Observers run in the order they're registered, and the result shouldn't depend on that order.
- **Observers settle.** An observer isn't called again for its own writes while it runs. Once it returns, it's called again if its location changed since it was called, until the location stops changing. An observer that changes its location every time, or observers that undo each other, make the write panic.
- **Derived dies keep observers.** A die's observers are copied to its stamps, its mutable and immutable copies, deep copies and tares. Observing an immutable die returns a new die, and its observers run within the dies derived from it, as in `DieStamp` above. A copy of a die within another keeps the observers registered at or below it.
- **A part of an immutable die is observed through its root.** `die.Observe` on an immutable die within another, or on an immutable jig, panics: it would observe a detached copy. Observe the part within a stamp of its root: `root.DieStamp(func(m M) { m.Status().DieObserve(fn) })`. `DieObserve` and `DieObserveAt` are only of mutable dies and handles, so they're registered for an immutable die the same way. A mutable die within another shares its root's state, so it can be observed directly.
- **A jig's observers see writes through the jig,** not writes made to its source directly.

Observers are notified as each write is made, so they see a change made in several writes part by part. Writing a condition's status and then its reason runs them twice. `die.StampValue` writes several fields as one change. An atomic stamp, `DieStampAtomic`, holds notifications until each of its functions returns, so each function's writes are one change. Within a function, what the observers would write isn't there yet.

An observer can't fail, as a write can't: an observer whose write the die can't hold panics, through the write that called it, and that write is kept, along with what the observers wrote before.

Atomic stamps are used for rollback. Nothing is undone implicitly, but within an atomic stamp, a function that returns `nil` commits its writes. A function that returns an error, such as a client's, or that panics, or whose observers panic, rolls back the whole stamp: every function's writes, what the observers wrote and saw, and any observer registered within it. It returns the error, or passes the panic on. What an observer did outside the die isn't undone. A stamp nested in another's function is held until that function returns, and if it fails, it rolls back only its own changes. A jig can't be rolled back, because its writes go to its source: stamp the source instead.

```go
updated, err := current.DieStampAtomic(func(d *widgetv1.WidgetDieMut) error {
	c := d.Status().Conditions().At("Deployed")
	c.Status().Set(metav1.ConditionFalse)
	c.Reason().Set("ImagePullBackOff")
	return nil
})
```

An atomic stamp covers every write to the die while it runs, through any reference to it, not only the die it passes to its functions. A mutable die isn't safe for concurrent use, with or without observers, so write it from one goroutine at a time.

## Every element

A list map's `AtEach` returns its element's die, located at every element rather than one, such as `.containers[*]`. Go on from it to a field of each, or to a list within each:

```go
podSpec.Containers().AtEach()                  // every container
podSpec.Containers().AtEach().Image()          // the image of each
podSpec.Containers().AtEach().Ports().AtEach() // every port of each
```

A map's `AtEach` is the same, of the value of every entry, such as `Metadata().Labels().AtEach()`.

It's a location to pass on:

| Function                                  | Uses it to                                                                     |
| ----------------------------------------- | ------------------------------------------------------------------------------ |
| `die.Values(location)`                    | Copy the values that are present, in list order, such as a `[]string` of images |
| `die.Locations(location)`                 | List the location in each element, present or not, to read or write             |
| `location.DieObserve(fn)`                 | [Observe](#observers) each element, including those added later                 |
| `die.Only(location)`, `die.Except(location)` | Keep or drop the intent in each element, when [choosing what to send](#choosing-what-to-send) |
| `diecmp.IgnoreFields(location)`           | Ignore it in each element, when comparing dies                                 |
| `jigs.One(location)`, `jigs.Each(location)` | Bind what each element has to a [jig](#jigs)'s list                            |

```go
images := die.Values(podSpec.Containers().AtEach().Image())

for _, policy := range die.Locations(podSpec.Containers().AtEach().ImagePullPolicy()) {
	policy.Set(corev1.PullAlways)
}

diff := diecmp.DiffRelease(want, got, diecmp.IgnoreFields(
	WidgetDieBlank.Status().Conditions().AtEach().LastTransitionTime()))
```

`Values` and `Locations` take any location, so a function can too: one that isn't of every element has one value, or none if it's absent, and one location, itself. A list is one value, so call its `Get` for a slice of its elements.

An element set whole, such as a new one that `Set` adds, is one piece of intent. So a scope of a field of each element leaves out that element's, and `diecmp.Diff`, which compares intent too, shows it even when `IgnoreFields` ignores a field in it. `diecmp.DiffRelease` compares only values.

Reading or writing it directly panics, as it has no one value, and `jigs.Bind` refuses it, as it binds one location. A list without keys doesn't have `AtEach`, as its elements can't be told apart when it changes.

## JSONPath

`reconciler.io/dies/v2/die/jsonpath` finds locations within a die with kubectl's JSONPath expressions. A match is a live location within the die, not a copy, so writes through a match are recorded as intent. `$` is the root die, and `.` is the die you query, so a function written for a `PodSpecDie` can also reach the object the pod spec is part of:

```go
images, err := jsonpath.FindValues[string](podSpec, ".containers[*].image")
namespace, err := jsonpath.FindValues[string](podSpec, "$.metadata.namespace")
containers, err := jsonpath.FindDies[*diecorev1.ContainerDie](podSpec, ".containers[?(@.name=='app')]")
```

`FindValues` returns handles that read, and `FindDies` immutable dies of an immutable die. For a mutable die, `FindValuesMut` returns handles that also write, and `FindDiesMut` mutable dies, such as `*diecorev1.ContainerDieMut`.

A list-map element is found by its keys, however the expression found it, so a write through it merges by key. A path with no wildcards or filters resolves even when its value isn't set, so a write through it creates it. A field the type doesn't have is an error, not a silent miss.

## Validation and defaulting

A die validates or defaults only its own fields. Implement `DieValidate` on the immutable dies, or `DieDefault` on the mutable dies, of the types that need logic of their own, and `die.ValidateCreate` or `die.Default` walks every die within the one you pass it, calling each die that has one. The dies in between need nothing, so a nested type's rules apply wherever it's used, without plumbing them through each type above it:

```go
// in the die package, beside the generated dies
func (d *WidgetPortDie) DieValidate(ctx context.Context, op die.Operation) (validation.ErrorList, error) {
	if d.Port().Get() == 22 {
		return validation.ErrorList{validation.Invalid(d.Port(), "is reserved for ssh")}, nil
	}
	return nil, nil
}

func (d *WidgetPortDieMut) DieDefault(ctx context.Context) error {
	if d.Port().Get() == 0 {
		d.Port().Set(80)
	}
	return nil
}
```

```go
errs, err := die.ValidateCreate(ctx, widget) // a field.ErrorList
// spec.ports[1].port: Invalid value: 22: is reserved for ssh

err := die.Default(ctx, mutableWidget)
```

The walk reaches each struct field held by value, or by pointer when it's present, each element of a list map, and each item of an atomic list whose type has a die. Errors are located from the root, as the die knows where it is: a list-map element is at its index, as the API server reports it. A die within another reports the paths its root has, so validating a pod spec within a deployment reports `spec.template.spec.…`. Every element is walked, those that share a key too.

`die.ValidateCreate`, `die.ValidateUpdate` and `die.ValidateDelete` each pass a `die.Operation` saying what's being validated, as an admission request does. Validation returns apimachinery's `field.ErrorList`, which a webhook or the API server reports as it is.

`DieValidate` returns the errors of the value, and an error of its own when it can't validate the value at all, such as when a lookup it needs fails. That error stops validation: the `die.Validate…` functions return it, with the location of the die that returned it, along with the value's errors found until then.

Defaulting is top down: each die is defaulted before the dies within it are walked, so what a die's defaults create is defaulted too. It stops at the first error, with the location of the die that returned it.

### Checks from markers

The markers diegen reads are checked without any code: those of Kubernetes' declarative validation, of kubebuilder, and of the OpenAPI schema. The checks are apimachinery's declarative validation, so their errors are the API server's:

- **Required fields:** `+required` and `+kubebuilder:validation:Required` need the field present; `+k8s:required` also needs it not empty, unless it's held by pointer. A list-map element's key without a default can't be empty.
- **Values:** `+k8s:format` (`k8s-short-name`, `k8s-long-name`, `k8s-label-key` and the rest), `+k8s:minimum` and `+k8s:maximum`, `+k8s:maxLength`, `+k8s:maxBytes`, `+k8s:maxItems`, and `+k8s:eachVal` for a list's items or a map's values; kubebuilder's `Minimum`, `Maximum`, `ExclusiveMinimum`, `ExclusiveMaximum`, `MultipleOf`, `MinLength`, `MaxLength`, `Pattern`, `Enum`, `Format` (OpenAPI's formats, such as `date-time`), `MinItems`, `MaxItems`, `UniqueItems`, `MinProperties`, `MaxProperties` and `items:…`.
- **Enums:** a field whose type is marked `+enum` or `+k8s:enum` may only be one of its type's constants, such as a container port's protocol.
- **Sets:** a `+listType=set` or `+k8s:unique=set` list may not have an item twice.
- **Unions:** exactly one member of a `+oneOf` or `+k8s:unionMember` union must be set, and at most one of a `+zeroOrOneOf` union, or a `+die:union` unless it's `oneOf=true`. In a discriminated union, upstream's `+union` with a `+unionDiscriminator`, the member the discriminator names must be set and no other; a discriminator value with no member, such as a `SeccompProfile`'s `RuntimeDefault`, allows none.

A marker on a type holds for every field of that type, or of a list of it.

`die.Default` sets each absent field that has a `+default` or `+kubebuilder:default` to it, as the API server does for a custom resource, before calling the die's `DieDefault`.

A package of custom resources has kubebuilder's convention: a field without `omitempty` or `omitzero` is required, unless it's `+optional`, or the package is `+kubebuilder:validation:Optional`. diegen recognizes such a package by the markers controller-gen generates CRDs from, such as `+kubebuilder:object:root` and `+kubebuilder:subresource`. Markers that only validate don't count, so the few in `k8s.io/api` and apimachinery's `meta/v1`, for the custom resources that use their types, don't make those packages custom resources.

A marker gated by a stability level, such as `+k8s:beta(since: "1.36")=+k8s:maxItems=16`, is checked and its errors marked with the level (`field.Error.IsAlpha`, `IsBeta`), as the server's generated validation marks them. The server enforces beta checks unless its `DeclarativeValidationBeta` gate is off, and alpha checks never, but an alpha check mirrors the server's hand-written validation, which is enforced, and a die has none, so every level is checked by default. A marker gated by a validation option, `+k8s:ifEnabled(Feature)=…` or `+k8s:ifDisabled(Feature)=…`, is checked only when the option is defined, as a die can't know a server's feature gates:

```go
ctx = die.WithValidationOptions(ctx, die.ValidationOptions{
	Options:   map[string]bool{"InPlacePodVerticalScalingSchedulerPreemption": false},
	SkipAlpha: true,
})
errs, err := die.ValidateCreate(ctx, d)
```

Gated markers that shape a die, such as `+k8s:alpha(…)=+k8s:listType=map`, don't change it: the server's schema, which apply merges by, doesn't have them.

#### CEL rules

kubebuilder's CEL rules, `+kubebuilder:validation:XValidation` on a field, its items or a type, are evaluated by [`reconciler.io/dies/client/v2/validation/cel`](client/validation/cel), a package of its own, as it brings CEL and much of the API server with it. Its `ValidateCreate` and `ValidateUpdate` are `die`'s with the rules' errors, and `Rules` returns those alone. Rules are evaluated by apiextensions-apiserver's own validator, against a structural schema built from the die's type as controller-gen builds a CRD's, so a rule means what it means to the server, transition rules of `oldSelf` included:

```go
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="the note may not change"
Note *string `json:"note,omitempty"`
```

```go
errs, err := cel.ValidateUpdate(ctx, widget, old)
```

### Updates

`die.ValidateUpdate(ctx, d, old)` validates a die that replaces an old one of the same type, such as in an admission webhook of the update, or before sending one. Each die it walks to is paired with the old die at the same location: a field by its name, a list-map element by its key, and an atomic list's item by its index. `die.OldOf(d, op)` returns it as the die's own type:

```go
func (d *WidgetPortDie) DieValidate(ctx context.Context, op die.Operation) (validation.ErrorList, error) {
	if old, ok := die.OldOf(d, op); ok && old.Port().Get() != d.Port().Get() {
		return validation.ErrorList{validation.Forbidden(d.Port(), "a named port's number may not change")}, nil
	}
	return nil, nil
}
```

The markers' checks ratchet, as the API server's do: a field unchanged from the old value isn't checked again, so values that were valid when they were written don't block an unrelated change. The markers of an update are checked too: `+k8s:immutable`, and `+k8s:update`'s `NoSet`, `NoUnset`, `NoModify`, `NoAddItem` and `NoRemoveItem`.

`die.ValidateDelete` calls only the dies' `DieValidate`, with `op.Type` set to `die.Delete`: a value being deleted has no schema to meet.

### Field errors

`reconciler.io/dies/v2/die/validation` makes apimachinery's field errors at a location, a die or a handle, rather than at a path you spell out: `Required`, `Forbidden`, `Invalid`, `NotSupported`, `Duplicate`, `NotFound`, `TooLong`, `TooMany`, `TooFew` and `InternalError`. Those that report a value read it at the location, so `validation.Invalid(d.Port(), "…")` reports the port's number. A map's `Entry(key)` is the handle of one value, so an error about a label's value is at the label, `metadata.labels[app]`, with its value: `validation.Invalid(d.Metadata().Labels().Entry("app"), "…")`. Mutable, the entry's handle also sets, clears and replaces the key's value.

For apimachinery's other validation helpers, `validation.Path(location)` converts a location to a `*field.Path`. A list-map element is its index in the list; one the list doesn't have, or one of a bare `die.Path`, is its keys, such as `containers[name=app]`.

## Die methods

Every die has these methods, but those that write, which only mutable dies have. `die.Die` is any die, immutable or mutable, whatever its type, for functions that take one, and `die.ImmutableDie` and `die.MutableDie` one of either kind; `die.DieTyped` is any die with type metadata, which is also a `runtime.Object`; `die.DieObject` is any object die, which is also a `metav1.Object`; and `die.DieList` is any list die. Generic code constrains them by `die.DieOf[T, D, M]` and `die.DieMutOf[T, D, M]`, `die.DieTypedOf[T, D, M]` and `die.DieTypedMutOf[T, D, M]` (with the `APIVersion()` and `Kind()` accessors), `die.DieObjectOf[T, D, M]` and `die.DieObjectMutOf[T, D, M]` (with `Metadata()`), and `die.DieListOf[D]` (with `Metadata()`, the list's own `*metav1.ListMeta`, and `DieItems()`), which carry their types: `T` the value's, `D` the immutable die's and `M` the mutable die's. An unstructured die is a `die.DieObject`, but has no typed accessors. Fields' accessors use the field names, so die methods start with `Die`, apart from `Equal` and the methods of the Kubernetes interfaces that object dies implement. Writes return only an error, and reads can't fail; see [Errors](#errors).

| Method                                                          | Does                                                                                                                                 |
| --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `DieStamp(fn)`                                                  | Passes a mutable die to a function: a copy of an immutable die, returning an immutable die of the result, or a mutable die itself  |
| `DieStampE(fn)`                                                 | `DieStamp` with a function that can fail, returning its error with the die                                                           |
| `DieStampAtomic(fns...)`                                        | `DieStamp` with each function's writes one change to observers, leaving the die as it was if one returns an error                    |
| `DieMutable()`, immutable only                                  | Return a mutable copy of an immutable die                                                                                            |
| `DieObserve(fn)`, mutable only                                  | Call a function after each change to the die                                                                                         |
| `DieObserveAt(target, fn)`, mutable only                        | Call a function after each change to a location within the die, such as a field or a list map                                        |
| `DieImmutable()`, mutable only                                  | Return an immutable copy of a mutable die                                                                                            |
| `DiePath()`                                                     | The die's location within its root                                                                                                   |
| `Equal(d)`                                                      | Compare current values, and intent                                                                                                   |

On an immutable die, the methods that return a die, such as `DieStamp`, return a new one. On a mutable die, they change it in place.

What dies do less often is functions of the `die` package rather than methods, as Go compiles every method of a die for each die type, used or not:

| Function                                    | Does                                                                                                                                                 |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `die.Feed(m, *T)` / `die.Release(d)`        | Convert from and to Go values, as an object die's `m.DieFeed(*T)` and `d.DieRelease()` do; the other `die.Feed…` and `die.Release…` functions convert from and to JSON, YAML, patches and the rest               |
| `die.Has(d)` / `die.Clear(m)`               | Report and change whether the die's value is present                                                                                                 |
| `die.StampE(d, fn)` / `die.StampMutE(m, fn)` | `DieStampE` of an immutable and of a mutable die, for generic code                                                                                 |
| `die.StampAtomic(d, fns...)` / `die.StampMutAtomic(m, fns...)` | `DieStampAtomic` of an immutable and of a mutable die, for generic code                                                           |
| `die.DeepCopy(d)`                           | Return a copy of a die, immutable or mutable as the die is                                                                                           |
| `die.Immutable(m)`                          | Return an immutable copy of a mutable die, as `m.DieImmutable()` does                                                                                |
| `die.Values(l)`                             | Copy the values present at a location: one, or with `AtEach`, one of each element that has it; see [Every element](#every-element)                   |
| `die.Locations(l)`                          | List the locations a location is of: itself, or with `AtEach`, the one in each element                                                               |
| `die.Replace(m, src)`                       | Replace the value with a copy of another die's or handle's of the same type, of any root, recording the diff as intent, or clear it if that is absent |
| `die.Rebase(m, *T)`                         | Replace a root's value, keeping its intent on top                                                                                                    |
| `die.Tare(d)`                               | Fold the intent into the value: a new die of an immutable die, or a mutable die in place                                                            |
| `die.Intent(d)`                             | Describe the intent                                                                                                                                  |
| `die.Root(d)` / `die.RootType(d)`           | The root die the die is within, as a `die.Die`, sharing its state, such as `die.Root(d).(metav1.Object)` for an object's identity, and the type of its value |
| `die.Fields(d)`                             | List the fields the die manages                                                                                                                      |
| `die.ObserveMut(m, fn)`                     | A mutable die's `DieObserve`, for generic code; see [Observers](#observers)                                                                          |
| `die.Observe(d, fn)`                        | Return a copy of an immutable root die, observed as the dies derived from it change                                                                  |
| `die.Observers(d)`                          | List the observers of the die's root: where each was registered, what it observes, how many times it was called                                      |

Object dies implement `runtime.Object` and `metav1.Object`, and have `APIVersion()`, `Kind()` and `Metadata()` accessors.

## Creating dies

Dies are generated by `diegen`, from Go types and the markers on them.

### diegen

Add diegen as a tool of your module, so it's always the same version as the dies it generates code for:

```sh
go get -tool reconciler.io/dies/v2/diegen
```

Run it with `go generate`, from a directive in a package above your die packages:

```go
//go:generate go tool diegen -header ../hack/boilerplate.go.txt ./...
```

diegen generates dies for the packages matching its arguments. It prints its progress, and only rewrites files that change. `-header` names a file of Go comments, such as a license, to put at the top of each generated file, above the `// Code generated by diegen. DO NOT EDIT.` line.

In each die package, it writes:

- `zz_generated.dies.go`: the dies, their blanks and accessors, scheme registration and list dies
- `zz_generated.dies.types.go`: the package's types, aliased or cloned from another package (if any)
- `zz_generated.dies.applyconfigurations.go`: the package's apply configuration types and `Extract` functions, aliased (if any)
- `zz_generated.dies_test.go`: [tests](#generated-tests) of the dies against their types

A die package can be one that the common deepcopy generators, controller-gen's `object` and Kubernetes' deepcopy-gen, generate deepcopies for, such as one of your own types with `+kubebuilder:object:generate=true` or `+k8s:deepcopy-gen=package`. They generate deepcopies of the package's types, but not of the dies, which copy themselves. `zz_generated.dies.go` has the build constraint `//go:build !ignore_autogenerated`, as these generators' own files do, so they don't load it, and each type diegen declares there is marked `+kubebuilder:object:generate=false` and `+k8s:deepcopy-gen=false`, for a generator that does. Types in `zz_generated.dies.types.go`, such as cloned types, are generated for as any others are.

### Dies for types from another package

A die package for another package's types needs only a `doc.go`. The `+die:types` marker says where the types come from:

```go
// +die:types:package=github.com/example/widgets/api/v1
package v1
```

- **Aliased** (`mode=alias`, the default): the die package aliases the upstream package's types and constants, so one import gives you both. Its functions are re-exported as functions of the same signature that call them, and its variables as copies, made when the die package is initialized. The scheme registration (`SchemeGroupVersion`, `SchemeBuilder`, `AddToScheme`) isn't: the die package's registers its dies. A function whose signature names something the die package can't, such as an unexported type, isn't re-exported either.
- **Cloned** (`mode=clone`): the die package copies the types, with their docs, markers and constants, so it doesn't depend on the upstream package or its dependencies. The package is resolved at a version given with it, `package=…@v1.2.3`, or in the module a `from=` path names.

Each type that needs a die is marked as the upstream package marks it. The markers that change a die's API or its patches, such as `+listType`, `+listMapKey`, `+mapType`, `+structType`, `+default`, `+nullable` and kubebuilder's `+kubebuilder:subresource:status`, are read from the upstream source, in their plain, `k8s:` and `kubebuilder:` forms, as are the markers that validate and default it (see [Checks from markers](#checks-from-markers)). What upstream doesn't say is added with metadata declared on the blank identifier, which adds markers to a type without declaring anything:

```go
// +die:field:name=selector,structType=atomic
type _ = v1.WidgetSpec
```

If the upstream package provides apply configurations, such as from applyconfiguration-gen, `+die:applyconfigurations:package=…` aliases them and adds the apply configuration methods to its dies. For the built-in APIs, client-go's apply configurations are used.

### Dies for your own types

Mark your own types directly. A type's markers can be in its doc comment, or, to keep them out of its godoc, in a comment of their own just above it, separated from the doc comment by a blank line:

```go
// +die:object:apiVersion=example.dev/v1,kind=Widget
// +kubebuilder:subresource:status

// Widget runs a pod template with named ports.
type Widget struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   WidgetSpec   `json:"spec,omitempty"`
	Status WidgetStatus `json:"status,omitempty"`
}

// +die
type WidgetSpec struct {
	// +listType=map
	// +listMapKey=name
	Ports    []WidgetPort           `json:"ports,omitempty"`
	Template corev1.PodTemplateSpec `json:"template"`
}
```

Only the comment just above the doc comment is read, as controller-gen reads it, so diegen stops with an error if a `+die` marker is in any other comment above a type.

An object without a `kind`, `+die:object` alone or with only an `apiVersion`, such as a duck type, has an object die, but isn't registered in a scheme: it's a view of other kinds, not a resource of its own.

A field whose type is from another package uses that type's die: from the built-in dies, from a die package an import marker names, or from a type marked `+die` in the field type's own package. A field whose type has no die is a value.

### Markers

| Marker                                              | On      | Does                                                                                                                                                                                                                                                                                         |
| --------------------------------------------------- | ------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `+die`                                              | type    | Generates a die for the type                                                                                                                                                                                                                                                                 |
| `+die:object:apiVersion=…,kind=…`                   | type    | Generates a die for a top-level object, with its blank's type metadata, scheme registration and a list die; without a `kind`, it isn't registered                                                                                                                                            |
| `+die:types:package=…[,mode=alias\|clone][,from=…]` | package | Brings in another package's types, aliased or cloned                                                                                                                                                                                                                                         |
| `+die:applyconfigurations:package=…`                | package | Aliases a package's apply configurations, for the dies' apply configuration methods                                                                                                                                                                                                          |
| `+die:import:package=…,as=…`                        | package | Says where the dies for another package's types are                                                                                                                                                                                                                                          |
| `+die:field:name=…,…`                               | type    | Sets a field's `listType`, `listMapKey`, `mapType`, `structType`, `default` or `nullable`, renames its accessor with `accessor=`, or sets how it's validated: `required=true` or `nonzero`, or a check such as `minimum=0`, `format=k8s-short-name`, `immutable=true` or `each.maxLength=63` |
| `+die:union:name=…,members={…}[,oneOf=true]`        | type    | Declares a union, whose members clear the others when set; at most one may be set, or with `oneOf=true` exactly one                                                                                                                                                                          |
| `+die:union:…,discriminator=…[,values={…}]`         | type    | Makes a union discriminated by a field: writing into a member sets the discriminator to the member's value, and setting the discriminator clears the members of other values. A member's value is its Go field name unless `values` says otherwise, one per member; diegen stops with an error when the discriminator's enum lacks one |
| `+die:subresource:name=…`                           | type    | Declares a subresource, for `die.Subresource` and `die.MainResource`                                                                                                                                                                                                                         |
| `+die:listMap:keys=…[,name=…]`                      | type    | Declares the list maps of the type, keyed by those fields, for a type listed by another package, as `metav1.Condition` is: `ConditionDieListMap` and `ConditionDieListMapMut`. With a `name`, [names them](#names-of-list-maps)                                                              |
| `+die:shared`                                       | method  | On a hand-written method of an immutable die, generates the same method on its mutable die, reading through `DieReadOnly`; on one of a mutable die that returns the die, generates the method on its immutable die, writing a copy in `DieStamp` and returning it immutable                  |

Unions that upstream only documents, such as `ProbeHandler`'s and `PersistentVolumeSource`'s, are declared by the built-in dies with `+die:union` on `type _ = …` metadata, as is any union whose discriminator values aren't its members' names, such as `LimitResponse`'s `Queue` for its `queuing` field.

Fields in `+die:field` and `+die:union` are named by their wire names. A type's `+structType=atomic` applies to every field of that type, unless the field says `+structType=granular`.

### Generated names

A die package has its API package's names beside those diegen generates. A generated name always has `Die` after the name of the API type it's for, so the two are never confused, and don't collide:

| Generated for a type              | Name                                           | For example                                                       |
| --------------------------------- | ---------------------------------------------- | ----------------------------------------------------------------- |
| Die                               | `<Type>Die`                                    | `PodDie`, `PodDieMut`                                             |
| Blank                             | `<Type>DieBlank`                               | `PodDieBlank`                                                     |
| Die of a list of objects          | `<Type>ListDie`                                | `PodListDie`, `PodListDieMut`                                     |
| Its constructor                   | `New<Type>ListDie`                             | `NewPodListDie`, `NewPodListDieMut`                               |
| Handle of a leaf                  | `<Type>DieValue`                               | `PullPolicyDieValue`, `PullPolicyDieValueMut`                     |
| Handle of a leaf that's a pointer | `<Type>DieOptional`                            | `ProtocolDieOptional`, `ProtocolDieOptionalMut`                   |
| Handle of a list                  | `<Type>DieItems`                               | `TolerationDieItems`, `TolerationDieItemsMut`                     |
| Handle of a map                   | `<Type>DieMap`, `<Type>DieMapBy<Key type>`     | `QuantityDieMapByResourceName`, `QuantityDieMapByResourceNameMut` |
| Handle of a list map              | `<Type>DieListMap`, `<Type>DieListMapBy<Keys>` | `ContainerDieListMap`, `ContainerDieListMapMut`                   |
| Its mutable elements              | `<Type>DieElemMut`, `<Type>DieElemBy<Keys>Mut` | `ContainerDieElemMut`                                             |
| Its key, if of several fields     | `<Type>DieKey`, `<Type>DieKeyBy<Keys>`         | `ContainerPortDieKey`                                             |

What only reads has the plain name, and its mutable form ends in `Mut`. The only other names diegen exports are those that every Kubernetes API package has: `SchemeGroupVersion`, `SchemeBuilder` and `AddToScheme`. In v0, the blank was `PodBlank`.

A die package declares the types of the handles its accessors return:

- A leaf's is named by its type with `DieValue`, such as `PullPolicyDieValue` and `PullPolicyDieValueMut`, or with `DieOptional` where the field is a pointer, such as `ContainerRestartPolicyDieOptional`. Those of common types are the die API's: `die.StringValue`, `BoolValue`, `Int32Value`, `Int64Value`, `ByteSliceValue`, `StringMapValue`, `IntOrStringValue`, `QuantityValue`, `RawExtensionValue` and `UIDValue`, and the `Optional` of each. A leaf of a type of another die package is that package's, such as `*diemetav1.TimeDieValue`, where it declares one.
- A list map's is named by its element type with `DieListMap`, such as `ContainerDieListMap` and `ContainerDieListMapMut`, whose elements are `*ContainerDie` and `*ContainerDieElemMut`, a `ContainerDieMut` whose [key only reads](#changing-an-elements-key). An accessor of another package's elements, keyed by one field, returns that package's, such as `*diemetav1.ConditionDieListMapMut`, where it declares one. An element type listed by more than one set of keys has [a list map of each](#names-of-list-maps).
- Any other list's is named by its element type with `DieItems`, such as `TolerationDieItems` and `TolerationDieItemsMut`. Lists of strings are all `die.StringItems`. Each package declares its own, so two packages' lists of one element type are different types.
- A map's is named by its value type with `DieMap`, and by its key type unless that is a string, such as `QuantityDieMapByResourceName`, of a `corev1.ResourceList`. Maps of strings to strings are all `die.StringMap`. A map whose value or key is another die package's type is that package's, such as `*diecorev1.QuantityDieMapByResourceName`, where it declares one.

A name the package already declares is prefixed with the type's package, and diegen stops with an error when that is declared too, or see [Names of list maps](#names-of-list-maps) for a list map's. To take any handle of a type, whichever package declares it, take the interface: `die.Value`, `die.Optional`, `die.List`, `die.ListMap` or `die.Map`, or its mutable form:

```go
func setDefault[V any](field die.ValueMut[V], value V)
func images(containers die.ListMap[corev1.Container, *diecorev1.ContainerDie, string]) []string
```

The interfaces don't have `DieObserve`, a generic method, so generic code calls `die.ObserveAt`, which, as `DieObserveAt`, takes the declared types, as they know their immutable forms and the interfaces don't. A map's `Entry` returns the declared handle of its value, so the interface doesn't have it: generic code calls `die.EntryOf(m, key)`, or `die.EntryMutOf` to write. Its handle, like that of a JSONPath expression's match, is a `*die.AnyValue[V]`, as only `V` is known of its type. Nor do the interfaces have `Map`, `Filter` and the like, as an interface can't have generic methods: generic code calls `fields.MapSeq(m.All(), fn)`, `fields.FilterSeq` and so on, which also take what `Filter` returns.

### Names of list maps

A list map is named by its element type where the package lists the type by one set of keys: `PortDieListMap`, whose elements are `PortDieElemMut` and whose key, of several fields, is `PortDieKey`. Where it lists the type by more than one, each is named by its keys too, in the order of their `+listMapKey` markers:

| `+listMapKey`        | List map                         | Elements                         | Key                          |
| -------------------- | -------------------------------- | -------------------------------- | ---------------------------- |
| `name`               | `PortDieListMapByName`           | `PortDieElemByNameMut`           | `string`                     |
| `number`, `protocol` | `PortDieListMapByNumberProtocol` | `PortDieElemByNumberProtocolMut` | `PortDieKeyByNumberProtocol` |

So listing a type by a second set of keys renames the first's list map. A `+die:listMap` marker on the element type names the list maps of a set of keys, whichever others there are. To keep the first's names, and name the second's:

```go
// +die
// +die:listMap:keys=name,name=Port
// +die:listMap:keys={number,protocol},name=Endpoint
type Port struct {
```

The second is `EndpointDieListMap`, its elements are `EndpointDieElemMut`, and its key is `EndpointDieKey`. diegen stops with an error when a name is taken. For another package's type, mark `type _ = portsv1.Port`, which names the list maps of this package's fields.

See [`examples/ports/v1`](examples/ports/v1) and [`examples/firewall/v1`](examples/firewall/v1), which lists the first's type by other keys.

### Generated tests

The generated `zz_generated.dies_test.go` checks that each die still matches its type. A dependency update that adds fields still compiles, but fails these tests, naming the type and its new fields. The tests also check that each version package registers the same kinds as the upstream package.

## Conformance

[`conformance`](conformance) tests dies against real Kubernetes API servers, in two suites.

**[`apiserver`](conformance/apiserver)** checks the dies themselves. It runs etcd and kube-apiserver in Docker, for the Kubernetes version the dies are generated from, with every API version enabled and no controllers, and connects envtest to them. It checks that:

- every die agrees with the server's OpenAPI schema on how each field merges
- applies own exactly what they set, and merge list maps by key
- merge patches carry only intent
- objects round-trip through dies exactly as the server has them
- unstructured dies in the server's molds apply as typed dies do
- a conversion webhook built from dies converts objects the server stores in one version and serves in another, through create, update and server-side apply. The test process serves the webhook, and the API server's container reaches it through a port testcontainers forwards from the host, over TLS with a CA made for the run

It needs only Docker, and is skipped without it, unless `CI` is set:

```sh
make conformance
```

**[`cluster`](conformance/cluster)** checks dies with a real cluster, of any Kubernetes version or distribution. It doesn't care which APIs the cluster serves. It checks that server-side apply and merge patches from dies work as they should, and that unstructured dies find the schemas of the kinds the cluster serves: built-in kinds, custom resources, and an API served through an APIService. If dies behave strangely on your distribution, this is the suite to run against it.

It changes the cluster, so it only runs against a cluster you name. It installs a CRD, which it removes afterwards, and creates a labeled namespace for each test, which it deletes afterwards. That takes a cluster admin's permissions:

```sh
DIES_CLUSTER_CONTEXT=my-cluster make conformance
```

The tests of an aggregated API need Kubernetes' sample-apiserver, which serves `wardle.example.com` behind an APIService, and are skipped without it. `./hack/conformance-cluster.sh` creates a kind cluster with sample-apiserver installed, runs the suite and deletes the cluster. It keeps the cluster's kubeconfig apart from yours, and `--keep` keeps the cluster.

## Known Limitations

- **Some validation isn't supported yet.** Dies don't make checks that depend on the subresource being written, and skip upstream's gated markers that have no die equivalent: `+k8s:subfield`, `+k8s:item`, `+k8s:dependentRequired` and `+k8s:ifMode`. The server still enforces them.
- **controller-runtime's cache doesn't hand out unstructured dies.** Its informer cache holds apimachinery's `unstructured.Unstructured` for every unstructured kind, and its fake client checks for that type, so an unstructured die can't come from either. Read the cache as `unstructured.Unstructured` and feed it to a die with `die.FeedUnstructured`, or go through reconciler.io/runtime's duck wrapper, which converts typed dies the scheme doesn't know.
- **Dies are JSON only.** Clients that send built-in types as protobuf, as controller-runtime's does by default, need their REST config's content type set to JSON (see [Dies with Kubernetes clients](#dies-with-kubernetes-clients)).
- **Molds are a snapshot of the server's schema** when the die was made, and don't apply its defaults (see [Molds](#molds-unstructured-dies-with-the-servers-schema)).

See [DESIGN.md](DESIGN.md) for why dies work the way they do, and what's deferred.

## Community

### Code of Conduct

The reconciler.io projects follow the [Contributor Covenant Code of Conduct](./CODE_OF_CONDUCT.md). In short, be kind and treat others with respect.

### Communication

General discussion and questions about the project can occur either on the Kubernetes Slack [#reconcilerio](https://kubernetes.slack.com/archives/C07J5G9NDHR) channel, or in the project's [GitHub discussions](https://github.com/orgs/reconcilerio/discussions). Use the channel you find most comfortable.

### Contributing

The reconciler.io dies project team welcomes contributions from the community. A contributor license agreement (CLA) is not required. You own full rights to your contribution and agree to license the work to the community under the Apache License v2.0, via a [Developer Certificate of Origin (DCO)](https://developercertificate.org). For more detailed information, refer to [CONTRIBUTING.md](CONTRIBUTING.md).

To regenerate the dies in this repository, tidy its modules and run its tests, run `./hack/update-codegen.sh`.

## Acknowledgements

`dies` was conceived by [Scott Andrews](https://github.com/scothis) drawing inspiration from previous work in [`reconciler.io/runtime`](https://github.com/reconcilerio/runtime/).

## License

Apache License v2.0: see [LICENSE](./LICENSE) for details.
