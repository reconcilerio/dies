## Task 1

`jsonpath.FindValues[string]` finds the handles of the values a path matches, from a die. `[*]` matches every element of a list.

## Task 1

`found, err := jsonpath.FindValues[string](d, ".spec.template.spec.containers[*].image")`, then `Get()` each handle, in order.

## Task 2

A path that starts with `$` starts at the root of the object the die is part of, not the die itself.

## Task 2

`found, err := jsonpath.FindValues[string](spec, "$.metadata.namespace")` finds one value, if the root has it: return `found[0].Get()`, or `""` when there's none.

## Task 3

`jsonpath.FindDies` finds dies, where `FindValues` finds handles. A filter, `[?(…)]`, matches the elements it's true of, and `@` is the element.

## Task 3

`return jsonpath.FindDies[*diecorev1.ContainerDie](spec, ".containers[?(@.name!='app')]")`.

## Task 4

Writing through matches needs a mutable die, the `m` of `d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error { … })`, and `jsonpath.FindValuesMut`, whose error, of the expression, the stamp's function returns. A union, `['a','b']`, matches each field it names.

## Task 4

`found, err := jsonpath.FindValuesMut[string](m, ".spec.template.spec['containers','initContainers'][*].image")`: return its error, or `Set(image)` each and return `nil`. Check the stamp's error, and return its die.

## Task 5

`Namespace(d.Spec().Template().Spec())`, of task 2, finds the namespace through `$`, from the pod spec. Look its mirror up in the map, and return `d` as it is when there's none.

## Task 5

In a `DieStampE` of `d`, combine the union of task 4 with the filter of task 3: `jsonpath.FindValuesMut[string](m, ".spec.template.spec['containers','initContainers'][?(@.name!='app')].image")`, then `v.Set(mirror + "/" + v.Get())` each.
