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
	"errors"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// Load returns a die of a Deployment, or an error when the die can't hold
// it.
func Load(deployment *appsv1.Deployment) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(1): feed the Deployment to the blank in a die.StampE, and return
	// its error.
	return nil, nil
	*/
	d, err := die.StampE(dieappsv1.DeploymentBlank, func(m *dieappsv1.DeploymentDieMut) error {
		return die.Feed(m, deployment)
	})
	if err != nil {
		return nil, err
	}
	return d, nil
	/*mentor:end*/
}

// IsDieError reports whether an error is, or wraps, a die's error.
func IsDieError(err error) bool {
	/*mentor:stub
	// TODO(2): use errors.As with a *die.Error.
	return false
	*/
	var de *die.Error
	return errors.As(err, &de)
	/*mentor:end*/
}

// IsImmutable reports whether an error is from a write to an immutable die.
func IsImmutable(err error) bool {
	/*mentor:stub
	// TODO(3): use errors.Is with die.ErrImmutable.
	return false
	*/
	return errors.Is(err, die.ErrImmutable)
	/*mentor:end*/
}

// Import loads Deployments into a namespace, returning those it loaded and,
// joined, an error of each it couldn't, naming it.
func Import(namespace string, deployments []*appsv1.Deployment) ([]*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(4): load each with your function above and set its namespace,
	// skipping those that fail, and join their errors, each wrapped with its
	// name.
	return nil, nil
	*/
	var loaded []*dieappsv1.DeploymentDie
	var errs []error
	for _, deployment := range deployments {
		d, err := Load(deployment)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", deployment.Name, err))
			continue
		}
		loaded = append(loaded, d.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
			m.Metadata().Namespace().Set(namespace)
		}))
	}
	return loaded, errors.Join(errs...)
	/*mentor:end*/
}
