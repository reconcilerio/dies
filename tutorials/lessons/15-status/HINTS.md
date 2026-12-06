## Task 1

Stamp a blank with the namespace, the name and `m.Status().ReadyReplicas()`. Status is a subresource: release and apply it as one.

## Task 1

```go
ac, err := die.ReleaseApplyConfiguration(d, die.Subresource("status"))
// …
return deployments.SubResource("status").Apply(ctx, ac, client.FieldOwner(Manager))
```

## Task 2

`MarkAvailable` applies status as `ReportReady` does: a helper that takes the status write as a function serves both.

## Task 2

`m.Status().Conditions().At(dieappsv1.DeploymentAvailable)` is the condition's die: set its `Status()` to `diecorev1.ConditionTrue`, and its `Reason()`.

## Task 3

A typed client's `List` takes list options, such as `client.InNamespace(namespace)`.

## Task 3

`list, err := deployments.List(ctx, client.InNamespace(namespace))`, then range over `list.Items`, each a `*dieappsv1.DeploymentDie`, collecting `Metadata().Name().Get()`.

## Task 4

`Tier` is `Names` with one more list option, which selects by label: `client.MatchingLabels`.

## Task 4

List options are a list: `deployments.List(ctx, client.InNamespace(namespace), client.MatchingLabels{"tier": tier})`. A helper that takes `opts ...client.ListOption` serves both `Names` and `Tier`.

## Task 5

`Tier(ctx, deployments, namespace, tier)`, of task 4, lists the names of the tier's Deployments. Mark each with `MarkAvailable`, of task 2.

## Task 5

```go
for _, name := range names {
	if _, err := MarkAvailable(ctx, deployments, namespace, name, reason); err != nil {
		return nil, err
	}
}
return names, nil
```
