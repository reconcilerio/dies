## Task 1

`m.Spec().Template().Spec().Containers().At("app").Args()` is the args list. A list of values has a method that sets it whole, from values.

## Task 1

`return ….At("app").Args().SetValue(args...)`.

## Task 2

The same list as task 1 has a method that adds values to its end, keeping the ones it has.

## Task 2

`return ….At("app").Args().AppendValue("--verbose")`.

## Task 3

`role.Rules().All()` ranges over the rules: each index, and its rule as a die.

## Task 3

```go
var resources []string
for _, rule := range role.Rules().All() {
	resources = append(resources, rule.Resources().Get()...)
}
return resources
```

## Task 4

`At(i)` of a list of dies is the element at an index, as a die you can write through. Its verbs are a list of values.

## Task 4

In a stamp of the role: `return m.Rules().At(i).Verbs().AppendValue("watch")`.

## Task 5

Removing is a write: stamp the role, and remove from its rules by index.

## Task 5

`return m.Rules().Remove(i)`.

## Task 6

`Set` takes dies, where `SetValue` takes values.

## Task 6

In a stamp of the role: `return m.Rules().Set(read, write)`.

## Task 7

Range over the rules' indexes from the last to the first: `for i := role.Rules().Len() - 1; i >= 0; i-- { … }`. Read each rule's resources with `role.Rules().At(i).Resources().Get()`, and skip a rule without the resource.

## Task 7

A rule whose only resource it is goes: `role, err = WithoutRule(role, i)`, of task 5. Otherwise stamp the role, and write the rest of its resources: `m.Rules().At(i).Resources().SetValue(rest...)`, where `rest` is them without the resource, as `slices.DeleteFunc` of a `slices.Clone` makes.
