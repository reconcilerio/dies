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

package stamping

import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// Named returns a new Deployment, with only a name.
func Named(name string) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(1): stamp the Deployment blank, setting the name.
	return nil
	*/
	return dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Metadata().Name().Set(name)
	})
	/*mentor:end*/
}

// Scaled returns a copy of a Deployment with its replicas set, leaving the
// Deployment it's given as it was.
func Scaled(d *dieappsv1.DeploymentDie, replicas int32) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(2): stamp d, setting the replicas.
	return nil
	*/
	return d.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Spec().Replicas().Set(replicas)
	})
	/*mentor:end*/
}

// ScaleInPlace sets the replicas of a mutable Deployment, changing it.
func ScaleInPlace(m *dieappsv1.DeploymentDieMut, replicas int32) {
	/*mentor:stub
	// TODO(3): set the replicas of m itself.
	*/
	m.Spec().Replicas().Set(replicas)
	/*mentor:end*/
}

// Snapshot returns an immutable copy of a mutable Deployment, as it is now:
// later writes to m don't change it.
func Snapshot(m *dieappsv1.DeploymentDieMut) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(4): copy m into an immutable die.
	return nil
	*/
	return die.Immutable(m)
	/*mentor:end*/
}

// Rollout returns a new Deployment with a name, at each step of scaling it
// from 1 replica up to a number, in order.
func Rollout(name string, replicas int32) []*dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(5): make the named Deployment, then scale a mutable copy of it a
	// replica at a time, keeping a snapshot of each step, with your
	// functions above.
	return nil
	*/
	m := Named(name).DieMutable()
	var steps []*dieappsv1.DeploymentDie
	for r := int32(1); r <= replicas; r++ {
		ScaleInPlace(m, r)
		steps = append(steps, Snapshot(m))
	}
	return steps
	/*mentor:end*/
}
