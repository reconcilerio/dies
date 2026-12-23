## Task 1: Paths find handles

`jsonpath.FindValues[string]` finds the handles of the values a path matches, from a die. `[*]` matches every element of a list.

## Task 1: Get each match

`found, err := jsonpath.FindValues[string](d, ".spec.template.spec.containers[*].image")`, then `Get()` each handle, in order.

## Task 2: `$` is the root

A path that starts with `$` starts at the root of the object the die is part of, not the die itself.

## Task 2: Zero or one match

`found, err := jsonpath.FindValues[string](spec, "$.metadata.namespace")` finds one value, if the root has it: return `found[0].Get()`, or `""` when there's none.

## Task 3: Filters find dies

`jsonpath.FindDies` finds dies, where `FindValues` finds handles. A filter, `[?(…)]`, matches the elements it's true of, and `@` is the element.

## Task 3: Everything but the app

`return jsonpath.FindDies[*diecorev1.ContainerDie](spec, ".containers[?(@.name!='app')]")`.

## Task 4: Unions match several fields

Writing through matches needs a mutable die, the `m` of `die.StampE(d, func(m *dieappsv1.DeploymentDieMut) error { … })`, and `jsonpath.FindValuesMut`, whose error, of the expression, the stamp's function returns. A union, `['a','b']`, matches each field it names. Import `reconciler.io/dies/v2/die`.

## Task 4: Find mutably, set each

`found, err := jsonpath.FindValuesMut[string](m, ".spec.template.spec['containers','initContainers'][*].image")`: return its error, or `Set(image)` each and return `nil`. Check the stamp's error, and return its die.

## Task 5: Find the namespace from anywhere

`Namespace(d.Spec().Template().Spec())`, of task 2, finds the namespace through `$`, from the pod spec. Look its mirror up in the map, and return `d` as it is when there's none.

## Task 5: A union and a filter

In a `die.StampE` of `d`, combine the union of task 4 with the filter of task 3: `jsonpath.FindValuesMut[string](m, ".spec.template.spec['containers','initContainers'][?(@.name!='app')].image")`, then `v.Set(mirror + "/" + v.Get())` each.
