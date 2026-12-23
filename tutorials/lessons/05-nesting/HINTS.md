## Task 1: Follow the YAML down

Stamp `d`, as in lesson 2, and chain the accessors down to the field, as the YAML nests: `.spec.template.spec.serviceAccountName`.

## Task 1: Every level has an accessor

Inside the stamp: `return m.Spec().Template().Spec().ServiceAccountName().Set(name)`.

## Task 2: A die knows its root

Every die knows the root it's within: `die.Root(spec)` returns it, as a `die.Die`.

## Task 2: Assert your way back

A type assertion gets the Deployment: `d, _ := die.Root(spec).(*dieappsv1.DeploymentDie)`.

## Task 3: Children stamp too

A child die stamps too: `m.Spec().Template().Spec().SecurityContext().DieStamp(func(sc *diecorev1.PodSecurityContextDieMut) { … })`. On a mutable die, the function writes to the die itself.

## Task 3: Mutable stamps write in place

Inside it, set `sc.RunAsNonRoot()` and `sc.RunAsUser()`. `DieStamp` returns the child, which `Harden` has no need of.

## Task 4: Immutable stamps copy the root

On an immutable die, `DieStamp` copies the child into a new root of its own, so the Deployment doesn't change.

## Task 4: Stamp from the middle

`return d.Spec().Template().Spec().DieStamp(func(m *diecorev1.PodSpecDieMut) { m.ServiceAccountName().Set(serviceAccount) })`.

## Task 5: A probe does one thing

A probe checks one thing at a time: `exec`, `httpGet`, `tcpSocket` or `grpc`. Writing one of them clears the others for you.

## Task 5: One write clears its siblings

Stamp the probe you're given, and set only `m.HTTPGet().Path().Set(path)`.

## Task 6: Compose inside one stamp

`WithServiceAccount(d, serviceAccount)`, of task 1, sets the service account. Stamp what it returns, and within that stamp call `Harden(m, user)`, of task 3, which takes a mutable Deployment.

## Task 6: Writing a probe picks it

In the same stamp, set the probe: `m.Spec().Template().Spec().Containers().At("app").LivenessProbe().HTTPGet().Path().Set("/healthz")`, which clears its `exec`, as in task 5.
