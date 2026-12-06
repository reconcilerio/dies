## Task 1

Feeds are functions of the `die` package, which take a mutable die. Stamp the blank to get one: `dieappsv1.DeploymentBlank.DieStampE(…)`.

## Task 1

Inside the stamp: `return die.FeedYAML(m, data)`. Import `reconciler.io/dies/v2/die`.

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

A die keeps fields it doesn't know, so a die fed the JSON and released again keeps them all. Feed it and set the replicas in one stamp of the blank, feeding first.

## Task 5

`d, err := dieappsv1.DeploymentBlank.DieStampE(…)` with `return errors.Join(die.FeedJSON(m, data), m.Spec().Replicas().Set(replicas))`. Check `err`, then `return ToJSON(d)`, of task 4.
