## Task 1

A binding pairs a location of the jig's type, a Workload, with the Deployment's, both from blanks. A Deployment's pod template is at `.spec.template`.

## Task 1

`jigs.Bind(workload.WorkloadBlank.Metadata(), dieappsv1.DeploymentBlank.Metadata())`, and `jigs.Bind(workload.WorkloadBlank.Template(), dieappsv1.DeploymentBlank.Spec().Template())`.

## Task 2

A CronJob binds as a Deployment does, in task 1: only its template is deeper.

## Task 2

A CronJob's template: `diebatchv1.CronJobBlank.Spec().JobTemplate().Spec().Template()`.

## Task 3

`InjectSidecar` writes to the workload as to any mutable die: its pods are `w.Template()`.

## Task 3

`w.Template().Spec().Containers().At("sidecar").Image().Set("proxy:1")` and `w.Template().Metadata().Annotations().Set("sidecar.example.dev/injected", "true")`, joined with `errors.Join`.

## Task 4

A jig holds a mutable die of a kind it knows as a mutable Workload, `Jig.HoldMut(d)`, which writes through to the die. It reports whether it knows the kind.

## Task 4

```go
w, ok, err := Jig.HoldMut(d)
if err != nil || !ok {
	return false, err
}
return true, InjectSidecar(w)
```

## Task 5

An unstructured die has no blank to navigate, so bind the Workload's locations by path.

## Task 5

`jigs.BindPath(workload.WorkloadBlank.Metadata(), ".metadata")`, and `jigs.BindPath(workload.WorkloadBlank.Template(), ".spec.template")`.

## Task 6

For each die, `w, ok, err := Jig.HoldMut(d)`, as `Inject` does. Skip a die the jig doesn't hold, and a workload whose `w.Template().Metadata().Annotations().At("sidecar.example.dev/injected")` is `"true"` already.

## Task 6

Inject the rest with `InjectSidecar(w)`, of task 3, and collect `w.Metadata().Name().Get()` of each: the jig binds a Workload's metadata to the object's.
