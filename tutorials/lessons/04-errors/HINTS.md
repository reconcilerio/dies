## Task 1: Feeding can fail

Feeding is work that can fail, so it goes in a `die.StampE` of the blank, whose function returns the error of `die.FeedJSON(m, data)`.

## Task 1: Stamps can return errors

```go
d, err := die.StampE(dieappsv1.DeploymentDieBlank, func(m *dieappsv1.DeploymentDieMut) error {
	return die.FeedJSON(m, data)
})
if err != nil {
	return nil, err
}
return d, nil
```

## Task 2: Errors have a type

A die's errors are of the type `*die.Error`, and `errors.As` finds one, even wrapped in another error.

## Task 2: `errors.As` looks through wrapping

```go
var de *die.Error
return errors.As(err, &de)
```

Import `errors` and `reconciler.io/dies/v2/die`.

## Task 3: Immutable has a sentinel

Decoding into an immutable die returns an error that wraps the sentinel `die.ErrImmutable`, and `errors.Is` finds it.

## Task 3: `errors.Is` finds sentinels

`return errors.Is(err, die.ErrImmutable)`

## Task 4: Collect, don't stop

For each export, `Load` its JSON, with task 1's function, then stamp what it returns with the namespace. Keep the dies that succeed, and collect the errors of those that don't, rather than returning at the first.

## Task 4: Wrap, then join

Wrap each error with its export's name, `fmt.Errorf("%s: %w", export.Name, err)`, and return `loaded, errors.Join(errs...)`: it's nil when there are none.
