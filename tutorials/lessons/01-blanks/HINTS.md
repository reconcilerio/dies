## Task 1

A blank is a die like any other: `dieappsv1.DeploymentBlank.Kind()` is the handle of its kind.

## Task 1

A handle's `Get()` reads its value: `return dieappsv1.DeploymentBlank.Kind().Get()`.

## Task 2

Follow the accessors from the Deployment down to the container, as its YAML nests: `d.Spec().Template().Spec().Containers()`.

## Task 2

`At("app")` is the container named `app`, wherever it is in the list, so the sidecar listed first doesn't matter. Its `Image()` is a handle: `Get()` reads it.

## Task 3

`d.Spec().Replicas()` is a handle. `Get()` reads the replicas, and `Has()` whether they're set at all.

## Task 3

Keep the handle in a variable, and return both: `r := d.Spec().Replicas(); return r.Get(), r.Has()`.

## Task 4

A handle is a location too: `DiePath()` returns where it is.

## Task 4

There's no Deployment to start from, so navigate from the blank: `dieappsv1.DeploymentBlank.Spec().Replicas().DiePath()`, and call `String()` on the path.

## Task 5

`Summary` reads through your functions: `AppImage(d)` for the image, and `Replicas(d)` for the replicas and whether they're set. `fmt.Sprintf` formats the line.

## Task 5

When they're set: `fmt.Sprintf("%s runs %d", image, replicas)`. When they aren't: `fmt.Sprintf("%s runs 1, as %s isn't set", image, ReplicasPath())`. Import `fmt`.
