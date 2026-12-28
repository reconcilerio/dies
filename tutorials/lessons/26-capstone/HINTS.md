## Task 1: Build the desired ConfigMap

Stamp `diecorev1.ConfigMapDieBlank`, as in lesson 14, with the gizmo's namespace and name, and its data: `strconv.Itoa` formats the diameter, and `strings.Join` the tags.

## Task 1: Owned, once it exists

The controller reference needs the ConfigMap, so make it after the first stamp: `ref, err := client.ControllerReferenceOf(c, gizmo, cm)`, then stamp `cm` again with `m.Metadata().OwnerReferences().SetValue(ref)`.

## Task 2: Apply, and take ownership

Apply as in lesson 14, with a typed client of ConfigMaps, `client.For[*diecorev1.ConfigMapDie](c)`, and the options of a manager that takes its fields.

## Task 2: Release, apply, force

```go
ac, err := die.ReleaseApplyConfiguration(desired)
if err != nil {
	return nil, err
}
return client.For[*diecorev1.ConfigMapDie](c).Apply(ctx, ac, client.FieldOwner(Manager), client.ForceOwnership)
```

## Task 3: Observe before you write

In one stamp of the gizmo, register an observer of the conditions first, as lesson 24's `TrackTransitions`, so it sees the writes after it. Then write the status.

## Task 3: Transitions, generation, Ready

`m.Status().Conditions().AtEach().DieObserve(…)`, setting `condition.LastTransitionTime()` to `now()`. Then set `m.Status().ObservedGeneration()` to `m.Metadata().Generation().Get()`, and the `Status()`, `Reason()` and `Message()` of `m.Status().Conditions().At("Ready")`, as `reconcileErr` decides.

## Task 4: Missing or paused: nothing to do

Get the gizmo with `client.For[*gizmov2.GizmoDie](c)`. One that's not found, `apierrors.IsNotFound(err)`, needs nothing: return nil. Return nil too when `gizmo.Spec().Paused().Get()`.

## Task 4: Don't take what's owned

Get the ConfigMap of `client.KeyOf(gizmo)`. If it exists and `client.ControllerOf(existing) != nil && !client.IsControlledBy(existing, gizmo)`, its error is `&client.AlreadyOwnedError{Object: client.KeyOf(existing), Owner: *client.ControllerOf(existing)}`. Otherwise `Desired`, then `Apply`, and keep their error.

## Task 4: Status always reports

Either way, `Status(gizmo, err, now)` of the ConfigMap's error, then `gizmos.SubResource("status").Apply` of `die.ReleaseApplyConfiguration(gizmo, die.Subresource("status"))`, as `client.FieldOwner(Manager)`. Return the ConfigMap's error last.
