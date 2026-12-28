## Task 1: A blank is a die too

A blank is a die like any other: `dieappsv1.DeploymentDieBlank.Kind()` is the handle of its kind.

## Task 1: A handle's value is one call away

A handle's `Get()` reads its value: `return dieappsv1.DeploymentDieBlank.Kind().Get()`.

## Task 2: Accessors nest as the YAML does

Follow the accessors from the Deployment down to the container, as its YAML nests: `d.Spec().Template().Spec().Containers()`.

## Task 2: Lists find items by name

`At("app")` is the container named `app`, wherever it is in the list, so the sidecar listed first doesn't matter. Its `Image()` is a handle: `Get()` reads it.

## Task 3: Set and present aren't the same

`d.Spec().Replicas()` is a handle. `Get()` reads the replicas, and `Has()` whether they're set at all.

## Task 3: One handle, two answers

Keep the handle in a variable, and return both: `r := d.Spec().Replicas(); return r.Get(), r.Has()`.

## Task 4: A handle knows where it is

A handle is a location too: `DiePath()` returns where it is.

## Task 4: Blanks can be navigated too

There's no Deployment to start from, so navigate from the blank: `dieappsv1.DeploymentDieBlank.Spec().Replicas().DiePath()`, and call `String()` on the path.

## Task 5: Build on what you've written

`Summary` reads through your functions: `AppImage(d)` for the image, and `Replicas(d)` for the replicas and whether they're set. `fmt.Sprintf` formats the line.

## Task 5: Unset has its own wording

When they're set: `fmt.Sprintf("%s runs %d", image, replicas)`. When they aren't: `fmt.Sprintf("%s runs 1, as %s isn't set", image, ReplicasPath())`. Import `fmt`.
