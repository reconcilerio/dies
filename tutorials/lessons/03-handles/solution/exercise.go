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

package handles

import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// Paused returns a copy of a Deployment that's paused.
func Paused(d *dieappsv1.DeploymentDie) (*dieappsv1.DeploymentDie, error) {
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Paused().Set(true)
	})
}

// ScaledToZero returns a copy of a Deployment scaled to no replicas at all.
func ScaledToZero(d *dieappsv1.DeploymentDie) (*dieappsv1.DeploymentDie, error) {
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Replicas().Set(0)
	})
}

// DefaultReplicas returns a copy of a Deployment without replicas, so that
// the server sets its default.
func DefaultReplicas(d *dieappsv1.DeploymentDie) (*dieappsv1.DeploymentDie, error) {
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Replicas().Clear()
	})
}

// ReplicasOr returns a Deployment's replicas, or def when they aren't set.
func ReplicasOr(d *dieappsv1.DeploymentDie, def int32) int32 {
	if r := d.Spec().Replicas(); r.Has() {
		return r.Get()
	}
	return def
}

// HasPodSecurityContext reports whether a Deployment's pods have a security
// context, set or empty.
func HasPodSecurityContext(d *dieappsv1.DeploymentDie) bool {
	return die.Has(d.Spec().Template().Spec().SecurityContext())
}

// Suspend returns a copy of a Deployment that's suspended, paused and scaled
// to 0, and the replicas it ran before: the server's default, 1, when they
// weren't set.
func Suspend(d *dieappsv1.DeploymentDie) (*dieappsv1.DeploymentDie, int32, error) {
	ran := ReplicasOr(d, 1)
	paused, err := Paused(d)
	if err != nil {
		return nil, 0, err
	}
	suspended, err := ScaledToZero(paused)
	if err != nil {
		return nil, 0, err
	}
	return suspended, ran, nil
}
