## Task 1

Feeding is work that can fail, so it goes in a `DieStampE` of the blank, whose function returns the error of `m.DieFeed(deployment)`.

## Task 1

```go
d, err := dieappsv1.DeploymentBlank.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
	return m.DieFeed(deployment)
})
if err != nil {
	return nil, err
}
return d, nil
```

## Task 2

A die's errors are of the type `*die.Error`, and `errors.As` finds one, even wrapped in another error.

## Task 2

```go
var de *die.Error
return errors.As(err, &de)
```

Import `errors` and `reconciler.io/dies/v2/die`.

## Task 3

Decoding into an immutable die returns an error that wraps the sentinel `die.ErrImmutable`, and `errors.Is` finds it.

## Task 3

`return errors.Is(err, die.ErrImmutable)`

## Task 4

For each Deployment, `Load` it, of task 1, then stamp what it returns with the namespace. Keep the dies that succeed, and collect the errors of those that don't, rather than returning at the first.

## Task 4

Wrap each error with its Deployment's name, `fmt.Errorf("%s: %w", deployment.Name, err)`, and return `loaded, errors.Join(errs...)`: it's nil when there are none.
