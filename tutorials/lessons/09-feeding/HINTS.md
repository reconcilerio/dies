## Task 1: Feeds can fail

Feeds are functions of the `die` package, which take a mutable die. A feed can fail, so it goes in a `die.StampE` of the blank, whose function passes you a mutable die and returns an error.

## Task 1: Feed from inside the stamp

`return die.StampE(dieappsv1.DeploymentDieBlank, func(m *dieappsv1.DeploymentDieMut) error { return die.FeedYAML(m, data) })`. Import `reconciler.io/dies/v2/die`.

## Task 2: Files feed copies

`die.FeedYAMLFile` takes an immutable die, and returns a copy fed from the file, so it needs no stamp.

## Task 2: Immutable in, copy out

`return die.FeedYAMLFile(dieappsv1.DeploymentDieBlank, name)`.

## Task 3: Out of the die is a release

Taking a value out of a die is releasing it, and a die has a method that does.

## Task 3: One method out

`return die.Release(d)`.

## Task 4: Formats release too

The `die` package releases as it feeds: there's a function for each format.

## Task 4: A release per format

`return die.ReleaseJSON(d)`.

## Task 5: Dies keep what they don't know

A die keeps fields it doesn't know, so a die fed the JSON and released again keeps them all. Feed a mutable copy of the blank, then set its replicas.

## Task 5: Feed, set, release

In a `die.StampE` of the blank, return the error of `die.FeedJSON(m, data)`, then `m.Spec().Replicas().Set(replicas)`. Check the stamp's error, and `return ToJSON(d)`, of task 4.
