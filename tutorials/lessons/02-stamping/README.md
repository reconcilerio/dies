# 2. Stamping: immutable and mutable dies

**What you'll learn**

- why a die comes in two kinds, immutable and mutable
- stamping: changing an immutable die by writing to a mutable copy of it
- why every write returns an error
- converting between the two kinds

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `tutor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Two kinds of die

Every type has an immutable die, such as `*DeploymentDie`, and a mutable one, `*DeploymentDieMut`:

- An **immutable die** never changes. It has no methods that write, so you can share one, keep it in a variable such as a blank, or pass it anywhere, and know it stays as it is.
- A **mutable die** has the same reads, plus the writes, and it changes in place.

Most code keeps immutable dies, and writes only briefly, to a mutable copy.

## Stamping

`DieStampE` is how you change an immutable die. It copies the die into a mutable die, passes that to your function to write, and returns an immutable die of the result. The die you called it on doesn't change:

```go
web, err := dieappsv1.DeploymentBlank.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
	return m.Metadata().Name().Set("web")
})
// web is a new, immutable Deployment named "web"; the blank is still blank
```

A stamp starts from the die it's called on, so stamping `web` again keeps its name:

```go
scaled, err := web.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
	return m.Spec().Replicas().Set(3)
})
// scaled is named "web" and has 3 replicas; web still has none
```

**Task 1.** `Named` returns a new Deployment with the name it's given.

**Task 2.** `Scaled` returns a copy of a Deployment with the replicas it's given. The copy keeps the rest of the Deployment, and the Deployment it was given stays as it was.

## Writes return errors

A mutable handle writes with `Set`, and every write returns an error. Most writes can't fail, but some can: a value a field can't hold, or a list with two items of the same key. So you check them, and `DieStampE` returns the error your function returns, alongside the die as your function left it.

With more than one write, `errors.Join` checks them all at once:

```go
d, err := web.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
	return errors.Join(
		m.Spec().Replicas().Set(3),
		m.Spec().Paused().Set(true),
	)
})
```

Lesson 4 is about errors in depth. `DieStamp`, without the E, is the same for a function that returns nothing. It's handy in tests, where `dietesting.NoError(t, …)` checks each write.

## Converting between the two

- `DieMutable()` returns a mutable copy of an immutable die.
- `DieImmutable()` returns an immutable copy of a mutable die.

Both always copy, so neither copy sees the other's later writes. A mutable die's writes change it directly:

```go
m := web.DieMutable()
err := m.Spec().Replicas().Set(5) // m has 5 replicas; web is unchanged
frozen := m.DieImmutable()        // 5 replicas, whatever m does next
```

**Task 3.** `ScaleInPlace` sets the replicas of a mutable Deployment.

**Task 4.** `Snapshot` returns an immutable copy of a mutable Deployment, which keeps its replicas when the mutable Deployment is scaled later.

## Put it together

A rollout scales a new Deployment up one replica at a time, and a log keeps the Deployment as it was at each step. Writing each step to one mutable die is quick, and a snapshot of each keeps the step as it was, whatever the steps after it write.

**Task 5.** `Rollout` returns a new Deployment with a name, at each step of scaling it from 1 replica up to a number: `Rollout("web", 3)` returns it with 1, 2 and 3 replicas, in order. Build it from your functions of the tasks above, with one mutable die for every step.

## Check it

```sh
tutor test
```

## Going further

- [Immutable and mutable dies](../../../README.md#immutable-and-mutable-dies) in the README.
- `DieReadOnly()` is a third way: an immutable die that shares a mutable die's state rather than copying it, so it reads the mutable die's later writes. It lets a method written for immutable dies serve mutable ones too.
