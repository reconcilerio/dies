## Task 1

A patch is a release of a die's intent, and the releases are functions of the `die` package.

## Task 1

`return die.ReleaseMergePatch(d)`.

## Task 2

Server-side apply has a release of its own in the `die` package, as a merge patch does.

## Task 2

`return die.ReleaseApplyPatch(d)`.

## Task 3

A release takes scopes after the die, which limit what it releases. The status is a subresource, named `status`.

## Task 3

`return die.ReleaseApplyPatch(d, die.Subresource("status"))`.

## Task 4

A release takes scopes after the die, as in task 3. There's a scope of the main resource: everything but its subresources.

## Task 4

`return die.ReleaseApplyPatch(d, die.MainResource())`.

## Task 5

A release takes scopes after the die, as in task 3. `die.Only` scopes it to the locations you give it, and a location is a die or a handle.

## Task 5

`return die.ReleaseMergePatch(d, die.Only(d.Spec().Replicas()))`.

## Task 6

The status's request is `StatusApply(d)`, of task 3, and the scale's is `ScalePatch(d)`, of task 5. The main resource's is an apply with two scopes: the main resource, and then everything except the replicas.

## Task 6

`main, err := die.ReleaseApplyPatch(d, die.MainResource(), die.Except(d.Spec().Replicas()))`. Then `return []Request{{"", main}, {"status", status}, {"scale", scale}}, nil`, after checking each error.
