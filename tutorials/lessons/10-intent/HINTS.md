## Task 1: Intent can be described

The `die` package has a function that describes a die's intent.

## Task 1: The package describes it

`return die.Intent(d)`. Import `reconciler.io/dies/v2/die`.

## Task 2: A feed resets intent

In a `die.StampE` of the blank, feed the server's Deployment, then set the replicas. The order matters: a feed discards the intent before it.

## Task 2: Feed first, then change

In `die.StampE(dieappsv1.DeploymentBlank, func(m *dieappsv1.DeploymentDieMut) error { … })`, return the error of `die.Feed(m, server)` if there is one, then `m.Spec().Replicas().Set(replicas)` and `return nil`. Check the stamp's error, and return its die.

## Task 3: Fold intent, as a scale is tared

Folding intent into a die's value is taring it, as a scale is tared: the `die` package has a function of it.

## Task 3: Taring makes a new die

`return die.Tare(d)`. It returns a new immutable die.

## Task 4: Move intent onto a newer value

Rebasing moves intent onto another value. It takes the value in, as a feed does, so it can fail: it goes in a `die.StampE` of the update.

## Task 4: Rebase inside a stamp

`die.StampE(update, func(m *dieappsv1.DeploymentDieMut) error { return die.Rebase(m, latest) })`: check its error, and return its die.

## Task 5: Conflicts are retried

Make the update with `Update(server, replicas)`, of task 2. Then send it, at most 3 times: `for range 3 { … }`. A send that succeeds ends it, and one that returns `ErrConflict` goes round again with `Retry(update, latest)`, of task 4.

## Task 5: Only conflicts loop

When a send succeeds, `return Settled(update), nil`, of task 3. Another error than a conflict, `!errors.Is(err, ErrConflict)`, returns as it is. After the loop: `return nil, fmt.Errorf("gave up after 3 conflicts: %s: %w", Describe(update), ErrConflict)`.
