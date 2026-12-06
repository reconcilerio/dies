## Task 1

`m.Spec().Template().Spec().Containers()` is the containers' list map, keyed by name. `At(container)` is the container of that name, as a die, and adds it when it isn't there.

## Task 1

In a stamp of `d`: `return m.Spec().Template().Spec().Containers().At(container).Image().Set(image)`.

## Task 2

Reads are on the immutable die, without a stamp. The list map has a method that returns its keys, in order.

## Task 2

`return d.Spec().Template().Spec().Containers().Keys()`.

## Task 3

`All()` ranges over a list map's elements: each key, and its element as a die.

## Task 3

```go
images := map[string]string{}
for name, c := range d.Spec().Template().Spec().Containers().All() {
	images[name] = c.Image().Get()
}
return images
```

## Task 4

Removing is a write, so it goes in a stamp of `d`, on the mutable list map.

## Task 4

`return m.Spec().Template().Spec().Containers().Remove(container)`.

## Task 5

A container's ports are a list map too, keyed by a `diecorev1.ContainerPortKey`, a struct of the port and its protocol. TCP is the default protocol, so leave it out.

## Task 5

`….Containers().At(container).Ports().At(diecorev1.ContainerPortKey{ContainerPort: port}).Name().Set(name)`.

## Task 6

`At` writes into what's there. To replace an element whole, give the list map the element itself: it finds its key from it.

## Task 6

`return m.Spec().Template().Spec().Containers().Set(c)`.

## Task 7

`Deploy` is two passes over your functions: remove the containers `ContainerNames(d)` lists that the release doesn't name, with `Without`, then set each of the release's images with `WithImage`, which adds a container that isn't there. Each returns a copy: carry on from it.

## Task 7

A map's order is random, so range over its keys sorted: `for _, name := range slices.Sorted(maps.Keys(release)) { d, err = WithImage(d, name, release[name]) … }`. Import `maps` and `slices`.
