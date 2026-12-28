## Task 1: Say only what you care about

Stamp `dieappsv1.DeploymentDieBlank`, and write only what the controller cares about: the namespace and name, the labels, and the container's image.

## Task 1: Selector and pod labels match

The selector and the pod labels are two maps: `m.Spec().Selector().MatchLabels().Set("app", name)` and `m.Spec().Template().Metadata().Labels().Set("app", name)`. The container is `m.Spec().Template().Spec().Containers().At("app")`.

## Task 2: Applies take configurations

A typed client's `Apply` takes an apply configuration, which `die.ReleaseApplyConfiguration(d)` releases, and the manager as `client.FieldOwner(Manager)`.

## Task 2: Release, then apply as yourself

```go
ac, err := die.ReleaseApplyConfiguration(d)
if err != nil {
	return nil, err
}
return deployments.Apply(ctx, ac, client.FieldOwner(Manager))
```

## Task 3: An apply claims every field it sends

An apply sends every field it has, and claims them for its manager. So `Scale` stamps a blank of only the namespace, the name and the replicas.

## Task 3: A blank of just what you own

Release it with `die.ReleaseApplyConfiguration`, as in task 2, and apply it as `client.FieldOwner(manager)`, the manager it's given. Return the server's error as it is.

## Task 4: Force takes ownership

`ForceScale` is `Scale` with one more apply option: `client.ForceOwnership`.

## Task 4: Options stack

Apply options are a list: do as `Scale` does, then `deployments.Apply(ctx, ac, client.FieldOwner(manager), client.ForceOwnership)`.

## Task 5: Apply, then scale

First `Desired(namespace, name, image)`, of task 1, and `Apply` it, of task 2. Then scale it as `ScaleManager`: with `ForceScale`, of task 4, when forced, and otherwise with `Scale`, of task 3.

## Task 5: A conflict is an answer

`Scale`'s conflict, `apierrors.IsConflict(err)`, means the autoscaler keeps the replicas: return the Deployment `Apply` returned, and no error. Otherwise return what `Scale` returns. Import `apierrors "k8s.io/apimachinery/pkg/api/errors"`.
