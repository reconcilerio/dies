/*
Copyright 2026 the original author or authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package nesting

import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
)

// WithServiceAccount returns a copy of a Deployment whose pods run as a
// service account.
func WithServiceAccount(d *dieappsv1.DeploymentDie, name string) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(1): set .spec.template.spec.serviceAccountName.
	return nil
	*/
	return d.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Spec().Template().Spec().ServiceAccountName().Set(name)
	})
	/*mentor:end*/
}

// Owner returns the Deployment a pod spec is within.
func Owner(spec *diecorev1.PodSpecDie) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(2): return the pod spec's root, as a *dieappsv1.DeploymentDie.
	return nil
	*/
	d, _ := die.Root(spec).(*dieappsv1.DeploymentDie)
	return d
	/*mentor:end*/
}

// Harden sets a Deployment's pods to run as a user who isn't root.
func Harden(m *dieappsv1.DeploymentDieMut, user int64) {
	/*mentor:stub
	// TODO(3): stamp the pod's security context, setting runAsNonRoot to true
	// and runAsUser to user.
	*/
	m.Spec().Template().Spec().SecurityContext().DieStamp(func(sc *diecorev1.PodSecurityContextDieMut) {
		sc.RunAsNonRoot().Set(true)
		sc.RunAsUser().Set(user)
	})
	/*mentor:end*/
}

// PodSpecOf returns a copy of a Deployment's pod spec, as a die of its own,
// with its service account set.
func PodSpecOf(d *dieappsv1.DeploymentDie, serviceAccount string) *diecorev1.PodSpecDie {
	/*mentor:stub
	// TODO(4): stamp the Deployment's pod spec, setting serviceAccountName.
	return nil
	*/
	return d.Spec().Template().Spec().DieStamp(func(m *diecorev1.PodSpecDieMut) {
		m.ServiceAccountName().Set(serviceAccount)
	})
	/*mentor:end*/
}

// HTTPProbe returns a copy of a probe that checks an HTTP path, whatever it
// checked before.
func HTTPProbe(p *diecorev1.ProbeDie, path string) *diecorev1.ProbeDie {
	/*mentor:stub
	// TODO(5): set the path of the probe's httpGet.
	return nil
	*/
	return p.DieStamp(func(m *diecorev1.ProbeDieMut) {
		m.HTTPGet().Path().Set(path)
	})
	/*mentor:end*/
}

// Secure returns a copy of a Deployment whose pods run as a service account,
// as a user who isn't root, and whose app container's liveness probe checks
// /healthz over HTTP.
func Secure(d *dieappsv1.DeploymentDie, serviceAccount string, user int64) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(6): set the service account, then, in a stamp of what that
	// returns, harden the pods and set the app container's liveness probe,
	// with your functions above.
	return nil
	*/
	return WithServiceAccount(d, serviceAccount).DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		Harden(m, user)
		m.Spec().Template().Spec().Containers().At("app").LivenessProbe().HTTPGet().Path().Set("/healthz")
	})
	/*mentor:end*/
}
