# 4. Errors

Work goes wrong in every shop. You learn which mistakes a die tells you about, and which stop the press.

**What you'll learn**

- where a die returns errors, and where it panics instead
- doing work that can fail in a stamp
- the errors a die returns, and how to tell them apart

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Errors at the boundaries

A die checks content where it comes in from outside: a feed or a decode that would leave the die holding something it can't, such as a Pod with two containers of the same name, is refused with an error. So the die always holds something valid: its reads always have an answer, and its writes, which you wrote and the die checked when it took the content in, return nothing.

Errors are where a die meets the world outside your code:

- feeding it content: a Go value, JSON or YAML;
- releasing it as JSON or YAML;
- a client's calls to the API server (lesson 13).

Those return an error, and your code handles it, as any Go code does.

## Feeding a value

`die.Feed` replaces a mutable die's value with a Go value, and returns an error when the die can't hold it.

`DieStamp`'s function returns nothing, so work that can fail goes in a `die.StampE`, whose function returns an error. It stamps as `DieStamp` does, and returns the die with the function's error:

```go
d, err := die.StampE(dieappsv1.DeploymentBlank, func(m *dieappsv1.DeploymentDieMut) error {
	return die.Feed(m, deployment) // a *appsv1.Deployment
})
if err != nil {
	return nil, err
}
return d, nil
```

Both are also methods: every die has `DieStampE`, as in `dieappsv1.DeploymentBlank.DieStampE(func(…) error { … })`, and the die of an object, such as a Deployment, has `m.DieFeed(deployment)`.

A Deployment whose pod has two containers of the same name can't be fed: containers are a list keyed by name (lesson 6), and a key can't be there twice.

**Task 1.** `Load` returns a die of a Deployment, or the error when the die can't hold it.

## Which error?

A die's errors are `*die.Error`s, and some wrap a cause, such as a JSON syntax error. Use the `errors` package to ask about them:

- `errors.As(err, &target)`, with `var target *die.Error`, asks whether an error is any die's error.
- `errors.Is(err, die.ErrImmutable)` asks whether it's an attempt to change an immutable die, such as decoding JSON into one.

Both look through wrapping, such as `fmt.Errorf("saving: %w", err)`.

**Task 2.** `IsDieError` reports whether an error is, or wraps, a die's error.

**Task 3.** `IsImmutable` reports whether an error is from decoding into an immutable die.

## Mistakes panic

A write that can't be made is a mistake in the code, not in the data, as the die already checked its content: writing past the end of a list, say, or adding a second element with a key the list already has. Those panic, with a `*die.Error` that says what went wrong, as indexing past the end of a Go slice does. A test catches them the first time it runs.

Where the code can't know in advance, it checks first: a list's `Len()` before writing at an index (lesson 7), or an unstructured node's `Writable()` before writing to content of any shape (lesson 21).

Some other mistakes panic too, such as a die definition that doesn't match its type. Lessons later on point them out as they come.

## Put it together

A tool imports Deployments from one cluster into a namespace of another. One Deployment the die can't hold shouldn't stop the rest: the tool imports what it can, and reports each it couldn't, by name. Its caller can still ask what went wrong, as `errors.Join` and `fmt.Errorf`'s `%w` wrap the errors, and `errors.As` looks through both.

**Task 4.** `Import` loads Deployments, each moved into a namespace, and returns those it loaded, in order. It skips each it can't load, and returns their errors joined, each as `<name>: <error>`, so `IsDieError` still reports true of it. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Errors](../../../README.md#errors) in the README: where errors are, and which mistakes panic.
