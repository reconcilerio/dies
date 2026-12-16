# 4. Errors

**What you'll learn**

- why reads never fail, and writes always return an error
- checking many writes at once
- the errors a die returns, and how to tell them apart

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `tutor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Reads can't fail; writes can

A die checks content where it comes in: a write, a feed or a decode that would leave the die holding something it can't, such as a Pod with two containers of the same name, is refused. So the die always holds something valid, and `Get`, `Has` and the other reads always have an answer.

Every write returns an error, even `Set`, which rarely fails. Go's design makes it easy to accidentally ignore a real error. Linters such as [`errcheck`](https://github.com/kisielk/errcheck) can make sure each returned error is handled.

## Many writes, one error

`DieStamp` returns the error your function returns. Within it, `errors.Join` checks a block of writes at once:

```go
d, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
	return errors.Join(
		m.Metadata().Name().Set("web"),
		m.Spec().Replicas().Set(3),
	)
})
```

Every write runs, as each is an argument, and `errors.Join` returns nil when all of them succeed, or else all of their errors.

**Task 1.** `Release` returns a new Deployment with a name, a namespace and replicas, returning the error of any of the writes.

In a test, `dietesting.NoError(t, …)` fails the test with the stamp's error:

```go
d, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
	return m.Spec().Replicas().Set(3)
})
dietesting.NoError(t, err)
```

## Feeding a value

`DieFeed` replaces a mutable die's value with a Go value. It's a write, so it returns an error:

```go
d, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
	return m.DieFeed(deployment) // a *appsv1.Deployment
})
```

A Deployment whose pod has two containers of the same name can't be fed: containers are a list keyed by name (lesson 6), and a key can't be there twice.

**Task 2.** `Load` returns a die of a Deployment, or the error when the die can't hold it.

## Which error?

A die's errors are `*die.Error`s, and some wrap a cause, such as a JSON syntax error. Use the `errors` package to ask about them:

- `errors.As(err, &target)`, with `var target *die.Error`, asks whether an error is any die's error.
- `errors.Is(err, die.ErrImmutable)` asks whether it's a write to an immutable die, such as decoding JSON into one.

Both look through wrapping, such as `fmt.Errorf("saving: %w", err)`.

**Task 3.** `IsDieError` reports whether an error is, or wraps, a die's error.

**Task 4.** `IsImmutable` reports whether an error is from a write to an immutable die.

## Mistakes panic

Some mistakes don't depend on the data, such as a die definition that doesn't match its type. Those panic, as Go's own APIs do, so a test catches them the first time it runs. Lessons later on point them out as they come.

## Put it together

A tool imports Deployments from one cluster into a namespace of another. One Deployment the die can't hold shouldn't stop the rest: the tool imports what it can, and reports each it couldn't, by name. Its caller can still ask what went wrong, as `errors.Join` and `fmt.Errorf`'s `%w` wrap the errors, and `errors.As` looks through both.

**Task 5.** `Import` loads Deployments, each moved into a namespace, and returns those it loaded, in order. It skips each it can't load, and returns their errors joined, each as `<name>: <error>`, so `IsDieError` still reports true of it. Build it from your functions of the tasks above.

## Check it

```sh
tutor test
```

## Going further

- [Errors](../../../README.md#errors) in the README, including which mistakes panic.
