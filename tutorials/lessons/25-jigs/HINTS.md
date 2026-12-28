## Task 1: Bind the jig to the kind

A binding pairs a location of the jig's type, a Workload, with the Deployment's, both from blanks. A Deployment's pod template is at `.spec.template`.

## Task 1: Metadata and template

`jigs.Bind(workload.WorkloadDieBlank.Metadata(), dieappsv1.DeploymentDieBlank.Metadata())`, and `jigs.Bind(workload.WorkloadDieBlank.Template(), dieappsv1.DeploymentDieBlank.Spec().Template())`.

## Task 2: Same jig, deeper template

A CronJob binds as a Deployment does, in task 1: only its template is deeper.

## Task 2: The CronJob's template

A CronJob's template: `diebatchv1.CronJobDieBlank.Spec().JobTemplate().Spec().Template()`.

## Task 3: A workload is a die

`InjectSidecar` writes to the workload as to any mutable die: its pods are `w.Template()`.

## Task 3: A sidecar and an annotation

`w.Template().Spec().Containers().At("sidecar").Image().Set("proxy:1")` and `w.Template().Metadata().Annotations().Set("sidecar.example.dev/injected", "true")`.

## Task 4: A jig holds what it knows

A jig holds a mutable die of a kind it knows as a mutable Workload, `Jig.HoldMut(d)`, which writes through to the die. It reports whether it knows the kind.

## Task 4: Hold, then inject

```go
w, ok, err := Jig.HoldMut(d)
if err != nil || !ok {
	return false, err
}
InjectSidecar(w)
return true, nil
```

## Task 5: Bind by path

An unstructured die has no blank to navigate, so bind the Workload's locations by path.

## Task 5: Paths for unstructured

`jigs.BindPath(workload.WorkloadDieBlank.Metadata(), ".metadata")`, and `jigs.BindPath(workload.WorkloadDieBlank.Template(), ".spec.template")`.

## Task 6: Skip the injected

For each die, `w, ok, err := Jig.HoldMut(d)`, as `Inject` does. Skip a die the jig doesn't hold, and a workload whose `w.Template().Metadata().Annotations().At("sidecar.example.dev/injected")` is `"true"` already.

## Task 6: Inject, and collect names

Inject the rest with `InjectSidecar(w)`, of task 3, and collect `w.Metadata().Name().Get()` of each: the jig binds a Workload's metadata to the object's.
