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
	"errors"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
)

// WithServiceAccount returns a copy of a Deployment whose pods run as a
// service account.
func WithServiceAccount(d *dieappsv1.DeploymentDie, name string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(1): set .spec.template.spec.serviceAccountName.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Template().Spec().ServiceAccountName().Set(name)
	})
	/*tutor:end*/
}

// Owner returns the Deployment a pod spec is within.
func Owner(spec *diecorev1.PodSpecDie) *dieappsv1.DeploymentDie {
	/*tutor:stub
	// TODO(2): return the pod spec's root, as a *dieappsv1.DeploymentDie.
	return nil
	*/
	d, _ := spec.DieRoot().(*dieappsv1.DeploymentDie)
	return d
	/*tutor:end*/
}

// Harden sets a Deployment's pods to run as a user who isn't root.
func Harden(m *dieappsv1.DeploymentDieMut, user int64) error {
	/*tutor:stub
	// TODO(3): stamp the pod's security context, setting runAsNonRoot to true
	// and runAsUser to user.
	return nil
	*/
	_, err := m.Spec().Template().Spec().SecurityContext().DieStampE(func(sc *diecorev1.PodSecurityContextDieMut) error {
		return errors.Join(
			sc.RunAsNonRoot().Set(true),
			sc.RunAsUser().Set(user),
		)
	})
	return err
	/*tutor:end*/
}

// PodSpecOf returns a copy of a Deployment's pod spec, as a die of its own,
// with its service account set.
func PodSpecOf(d *dieappsv1.DeploymentDie, serviceAccount string) (*diecorev1.PodSpecDie, error) {
	/*tutor:stub
	// TODO(4): stamp the Deployment's pod spec, setting serviceAccountName.
	return nil, nil
	*/
	return d.Spec().Template().Spec().DieStampE(func(m *diecorev1.PodSpecDieMut) error {
		return m.ServiceAccountName().Set(serviceAccount)
	})
	/*tutor:end*/
}

// HTTPProbe returns a copy of a probe that checks an HTTP path, whatever it
// checked before.
func HTTPProbe(p *diecorev1.ProbeDie, path string) (*diecorev1.ProbeDie, error) {
	/*tutor:stub
	// TODO(5): set the path of the probe's httpGet.
	return nil, nil
	*/
	return p.DieStampE(func(m *diecorev1.ProbeDieMut) error {
		return m.HTTPGet().Path().Set(path)
	})
	/*tutor:end*/
}

// Secure returns a copy of a Deployment whose pods run as a service account,
// as a user who isn't root, and whose app container's liveness probe checks
// /healthz over HTTP.
func Secure(d *dieappsv1.DeploymentDie, serviceAccount string, user int64) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(6): set the service account, then, in a stamp of what that
	// returns, harden the pods and set the app container's liveness probe,
	// with your functions above.
	return nil, nil
	*/
	d, err := WithServiceAccount(d, serviceAccount)
	if err != nil {
		return nil, err
	}
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			Harden(m, user),
			m.Spec().Template().Spec().Containers().At("app").LivenessProbe().HTTPGet().Path().Set("/healthz"),
		)
	})
	/*tutor:end*/
}
