## Task 1

`DieStampE` takes a function that returns an error, and each of the three writes returns one. Run all three, and return any of their errors.

## Task 1

`return errors.Join(write1, write2, write3)`: each write runs, and `errors.Join` returns nil when all of them succeed. Import `errors`.

## Task 2

Feeding a die a Deployment is a write, and returns an error like any other: `m.DieFeed(deployment)`.

## Task 2

Stamp the blank and feed it: `return dieappsv1.DeploymentBlank.DieStampE(func(m *dieappsv1.DeploymentDieMut) error { return m.DieFeed(deployment) })`.

## Task 3

A die's errors are of the type `*die.Error`, and `errors.As` finds one, even wrapped in another error.

## Task 3

```go
var de *die.Error
return errors.As(err, &de)
```

Import `errors` and `reconciler.io/dies/v2/die`.

## Task 4

A write to an immutable die returns an error that wraps the sentinel `die.ErrImmutable`, and `errors.Is` finds it.

## Task 4

`return errors.Is(err, die.ErrImmutable)`

## Task 5

For each Deployment, `Load` it, of task 2, then stamp what it returns with the namespace. Keep the dies that succeed, and collect the errors of those that don't, rather than returning at the first.

## Task 5

Wrap each error with its Deployment's name, `fmt.Errorf("%s: %w", deployment.Name, err)`, and return `loaded, errors.Join(errs...)`: it's nil when there are none.
