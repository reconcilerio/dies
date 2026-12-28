# 6. List maps

Much of what you handle comes in labeled bins: lists whose elements have keys, such as a pod's containers by name. You learn to find, add and remove them by key.

**What you'll learn**

- list maps: lists whose elements have keys, such as containers by name
- finding, adding, ranging over and removing elements
- elements of more than one key, such as ports
- replacing an element whole

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Lists with keys

Many Kubernetes lists are really maps: a pod's containers are found by name, and two containers can't share one. Such a list is a **list map**, and its key is the field or fields that tell its elements apart. (A server may still hold a list that repeats a key. A die keeps it, and the key is the last element with it.) The server merges a list map element by element, so two controllers can each own a container of the same pod.

A die's list map is a `die.ListMap`, and its elements are dies:

| Read                           | Write (mutable dies only)                              |
| ------------------------------ | ------------------------------------------------------ |
| `At(key)`: the element's die   | write through `At(key)`, adding it if it's not there   |
| `Has(key)`: whether it's there | `SetValue(element)`: add or replace an element, whole  |
| `Keys()`: the keys, in order   | `Set(die)`: the same, of an element's die              |
| `Len()`, `All()`, `Get()`      | `Remove(key)`: remove an element, returning its die    |
|                                | `Clear()`, `Empty()`, as other handles                 |

## At

`At` finds an element by its key. Reading an element that isn't there reads zero values, like any absent field. Writing to one adds it to the end of the list, with its key already set:

```go
m.Spec().Template().Spec().Containers().At("app").Image().Set("app:2")
// the app container now runs app:2, whether it was there or not
```

There's no index to keep track of, and no way to add a second `app`.

**Task 1.** `WithImage` returns a copy of a Deployment whose container runs an image, adding the container if it isn't there.

## Ranging

`All()` is an iterator of each key and its element's die, in the list's order:

```go
for name, c := range d.Spec().Template().Spec().Containers().All() {
	fmt.Println(name, c.Image().Get())
}
```

`Map`, `Reduce`, `Filter`, `Find`, `Any` and `Every` take a function of an element's die, which has its key, in place of a loop:

```go
containers := d.Spec().Template().Spec().Containers()
latest := containers.Any(func(c *diecorev1.ContainerDie) bool {
	return strings.HasSuffix(c.Image().Get(), ":latest")
})
```

**Task 2.** `ContainerNames` returns the names of the containers, in order.

**Task 3.** `Images` returns each container's image, by its name.

`Remove(key)` removes an element by its key. It returns the element as a die of its own, or nil if there was none.

**Task 4.** `Without` returns a copy of a Deployment without a container.

## Keys of more than one field

A container's ports are keyed by both the port and its protocol, as port 53 may be both TCP and UDP. A list map of more than one key takes a generated key type, such as `diecorev1.ContainerPortDieKey`:

```go
ports.At(diecorev1.ContainerPortDieKey{ContainerPort: 8080})
```

A key field with a default, such as the protocol, which defaults to TCP, matches whether it's set or not: `ContainerPortDieKey{ContainerPort: 8080}` finds the TCP port 8080.

**Task 5.** `Exposed` returns a copy whose container has a named TCP port.

## Replacing an element whole

`SetValue(element)` takes a Go value of an element, such as a `corev1.Container`. It adds the element if there's none with its key, or replaces the one that's there whole, clearing the fields the new element doesn't have. `Set` does the same with an element's die.

An element's key can't be written through its die, as the die is found by it: `At("web").Name()` has no `Set`. To change a key, remove the element, change it, and set it:

```go
c := containers.Remove("web")
c.Name().Set("app")
containers.Set(c)
```

**Task 6.** `Replaced` returns a copy with a container replaced whole, or added.

## Put it together

A release names the image of each container a Deployment should run. Deploying it makes the Deployment's containers those of the release: each runs its image, keeping the rest of what it has, such as its args, a container the release adds is added, and one it doesn't name is removed.

**Task 7.** `Deploy` returns a copy of a Deployment with a release's images, a map of each container's image by its name. It adds new containers in the order of their names. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Fields](../../../README.md#fields) in the README, on list maps.
- Lesson 24 watches a list map's elements change, with observers.
