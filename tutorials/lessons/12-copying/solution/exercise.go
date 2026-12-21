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

package copying

import (
	appsv1 "k8s.io/api/apps/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// SyncLabels returns a copy of the current Deployment with the desired one's
// labels, changing only the labels that differ.
func SyncLabels(current, desired *dieappsv1.DeploymentDie) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(1): replace the current labels with the desired ones.
	return nil
	*/
	return current.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Metadata().Labels().Replace(desired.Metadata().Labels())
	})
	/*mentor:end*/
}

// SyncSpec returns a copy of the current Deployment with the desired one's
// spec.
func SyncSpec(current, desired *dieappsv1.DeploymentDie) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(2): replace the current spec with the desired one.
	return nil
	*/
	return current.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		die.Replace(m.Spec(), desired.Spec())
	})
	/*mentor:end*/
}

// Reconcile returns a merge patch that makes the current Deployment's labels
// and spec the desired ones.
func Reconcile(current, desired *dieappsv1.DeploymentDie) ([]byte, error) {
	/*mentor:stub
	// TODO(3): replace both, and release a merge patch.
	return nil, nil
	*/
	update := current.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Metadata().Labels().Replace(desired.Metadata().Labels())
		die.Replace(m.Spec(), desired.Spec())
	})
	return die.ReleaseMergePatch(update)
	/*mentor:end*/
}

// WithFinalizer returns a copy of a Deployment with a finalizer, using Go
// code written for an *appsv1.Deployment.
func WithFinalizer(d *dieappsv1.DeploymentDie, finalizer string) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(4): stamp the Go value, adding the finalizer with AddFinalizer.
	return nil
	*/
	return d.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		die.StampValue(m, func(d *appsv1.Deployment) {
			AddFinalizer(d, finalizer)
		})
	})
	/*mentor:end*/
}

// Update returns a merge patch that makes the current Deployment's labels
// and spec the desired ones, with a finalizer, or nil when the current
// Deployment needs no change.
func Update(current, desired *dieappsv1.DeploymentDie, finalizer string) ([]byte, error) {
	/*mentor:stub
	// TODO(5): sync the labels and the spec, add the finalizer, with your
	// functions above, and release a merge patch, unless it's {}.
	return nil, nil
	*/
	update := WithFinalizer(SyncSpec(SyncLabels(current, desired), desired), finalizer)
	patch, err := die.ReleaseMergePatch(update)
	if err != nil || string(patch) == "{}" {
		return nil, err
	}
	return patch, nil
	/*mentor:end*/
}
