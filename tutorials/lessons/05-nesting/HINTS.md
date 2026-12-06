## Task 1

Stamp `d`, as in lesson 2, and chain the accessors down to the field, as the YAML nests: `.spec.template.spec.serviceAccountName`.

## Task 1

Inside the stamp: `return m.Spec().Template().Spec().ServiceAccountName().Set(name)`.

## Task 2

Every die knows the root it's within: `spec.DieRoot()` returns it, as a `die.Die`.

## Task 2

A type assertion gets the Deployment: `d, _ := spec.DieRoot().(*dieappsv1.DeploymentDie)`.

## Task 3

A child die stamps too: `m.Spec().Template().Spec().SecurityContext().DieStampE(func(sc *diecorev1.PodSecurityContextDieMut) error { … })`. On a mutable die, the function writes to the die itself.

## Task 3

Inside it, set `sc.RunAsNonRoot()` and `sc.RunAsUser()`, joined with `errors.Join`. `DieStampE` returns the die and an error: return just the error, `_, err := …`.

## Task 4

On an immutable die, `DieStampE` copies the child into a new root of its own, so the Deployment doesn't change.

## Task 4

`return d.Spec().Template().Spec().DieStampE(func(m *diecorev1.PodSpecDieMut) error { return m.ServiceAccountName().Set(serviceAccount) })`.

## Task 5

A probe checks one thing at a time: `exec`, `httpGet`, `tcpSocket` or `grpc`. Writing one of them clears the others for you.

## Task 5

Stamp the probe you're given, and set only `m.HTTPGet().Path().Set(path)`.

## Task 6

`WithServiceAccount(d, serviceAccount)`, of task 1, sets the service account. Stamp what it returns, and within that stamp call `Harden(m, user)`, of task 3, which takes a mutable Deployment.

## Task 6

In the same stamp, set the probe: `m.Spec().Template().Spec().Containers().At("app").LivenessProbe().HTTPGet().Path().Set("/healthz")`, which clears its `exec`, as in task 5. Join it and `Harden`'s error with `errors.Join`.
