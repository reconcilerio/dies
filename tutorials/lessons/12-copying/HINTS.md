## Task 1

A handle's `Replace` takes another handle of the same type, from any die, and changes only what differs. Call it in a stamp of `current`.

## Task 1

`return m.Metadata().Labels().Replace(desired.Metadata().Labels())`.

## Task 2

A spec is a die, not a handle, so its replace is a function of the `die` package, in a stamp of `current`.

## Task 2

`return die.Replace(m.Spec(), desired.Spec())`.

## Task 3

`Reconcile` is tasks 1 and 2 in one stamp of `current`, then a merge patch, as in lesson 11, of the die it returns.

## Task 3

Join both replaces with `errors.Join`, check the stamp's error, then `return die.ReleaseMergePatch(update)`.

## Task 4

`die.StampValue` runs Go code over a mutable die's value, as a `*appsv1.Deployment`, and records what it changes.

## Task 4

```go
return d.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
	return die.StampValue(m, func(d *appsv1.Deployment) error {
		AddFinalizer(d, finalizer)
		return nil
	})
})
```

## Task 5

Chain your functions, each on what the one before returned: `SyncLabels(current, desired)`, then `SyncSpec(update, desired)`, then `WithFinalizer(update, finalizer)`. Then release a merge patch of the result, as `Reconcile` does.

## Task 5

`patch, err := die.ReleaseMergePatch(update)`. When `string(patch) == "{}"`, there's nothing to send: return `nil, nil`.
