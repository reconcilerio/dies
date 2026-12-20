## Task 1: Status applies on its own

Stamp a blank with the namespace, the name and `m.Status().ReadyReplicas()`. Status is a subresource: release and apply it as one.

## Task 1: Scope it to the subresource

```go
ac, err := die.ReleaseApplyConfiguration(d, die.Subresource("status"))
// …
return deployments.SubResource("status").Apply(ctx, ac, client.FieldOwner(Manager))
```

## Task 2: Same shape, other fields

`MarkAvailable` applies status as `ReportReady` does: the same stamp, release and apply, with the condition's writes in place of the ready replicas.

## Task 2: Conditions are keyed by type

`m.Status().Conditions().At(dieappsv1.DeploymentAvailable)` is the condition's die: set its `Status()` to `diecorev1.ConditionTrue`, and its `Reason()`.

## Task 3: Lists filter by namespace

A typed client's `List` takes list options, such as `client.InNamespace(namespace)`.

## Task 3: Each item is a die

`list, err := deployments.List(ctx, client.InNamespace(namespace))`, then range over `list.Items`, each a `*dieappsv1.DeploymentDie`, collecting `Metadata().Name().Get()`.

## Task 4: Labels select too

`Tier` is `Names` with one more list option, which selects by label: `client.MatchingLabels`.

## Task 4: Stack the options

List options are a list: do as `Names` does, with `deployments.List(ctx, client.InNamespace(namespace), client.MatchingLabels{"tier": tier})`.

## Task 5: List, then mark each

`Tier(ctx, deployments, namespace, tier)`, of task 4, lists the names of the tier's Deployments. Mark each with `MarkAvailable`, of task 2.

## Task 5: Stop at the first failure

```go
for _, name := range names {
	if _, err := MarkAvailable(ctx, deployments, namespace, name, reason); err != nil {
		return nil, err
	}
}
return names, nil
```
