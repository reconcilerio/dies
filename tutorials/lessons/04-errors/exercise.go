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

package errs

import (
	appsv1 "k8s.io/api/apps/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
)

// Release returns a new Deployment with a name, a namespace and replicas.
func Release(name, namespace string, replicas int32) (*dieappsv1.DeploymentDie, error) {
	// TODO(1): write all three, and return the first error of any of them.
	return nil, nil
}

// Load returns a die of a Deployment, or an error when the die can't hold
// it.
func Load(deployment *appsv1.Deployment) (*dieappsv1.DeploymentDie, error) {
	// TODO(2): feed the Deployment to a mutable copy of the blank.
	return nil, nil
}

// IsDieError reports whether an error is, or wraps, a die's error.
func IsDieError(err error) bool {
	// TODO(3): use errors.As with a *die.Error.
	return false
}

// IsImmutable reports whether an error is from a write to an immutable die.
func IsImmutable(err error) bool {
	// TODO(4): use errors.Is with die.ErrImmutable.
	return false
}

// Import loads Deployments into a namespace, returning those it loaded and,
// joined, an error of each it couldn't, naming it.
func Import(namespace string, deployments []*appsv1.Deployment) ([]*dieappsv1.DeploymentDie, error) {
	// TODO(5): load each with your function above and set its namespace,
	// skipping those that fail, and join their errors, each wrapped with its
	// name.
	return nil, nil
}
