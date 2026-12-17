## Task 1

Feeds are functions of the `die` package, which take a mutable die. A feed can fail, so it goes in a `DieStampE` of the blank, whose function passes you a mutable die and returns an error.

## Task 1

`return dieappsv1.DeploymentBlank.DieStampE(func(m *dieappsv1.DeploymentDieMut) error { return die.FeedYAML(m, data) })`. Import `reconciler.io/dies/v2/die`.

## Task 2

`die.FeedYAMLFile` takes an immutable die, and returns a copy fed from the file, so it needs no stamp.

## Task 2

`return die.FeedYAMLFile(dieappsv1.DeploymentBlank, name)`.

## Task 3

Taking a value out of a die is releasing it, and a die has a method that does.

## Task 3

`return d.DieRelease()`.

## Task 4

The `die` package releases as it feeds: there's a function for each format.

## Task 4

`return die.ReleaseJSON(d)`.

## Task 5

A die keeps fields it doesn't know, so a die fed the JSON and released again keeps them all. Feed a mutable copy of the blank, then set its replicas.

## Task 5

In a `DieStampE` of the blank, return the error of `die.FeedJSON(m, data)`, then `m.Spec().Replicas().Set(replicas)`. Check the stamp's error, and `return ToJSON(d)`, of task 4.
