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

package intent

import (
	"errors"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// Describe returns a description of what's been changed in a Deployment, one
// change per line.
func Describe(d *dieappsv1.DeploymentDie) string {
	/*mentor:stub
	// TODO(1): describe the die's intent.
	return ""
	*/
	return die.Intent(d)
	/*mentor:end*/
}

// Update returns a die of a Deployment as the server sent it, with its
// replicas changed: its only intent.
func Update(server *appsv1.Deployment, replicas int32) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(2): feed the server's Deployment, then set the replicas.
	return nil, nil
	*/
	d, err := die.StampE(dieappsv1.DeploymentBlank, func(m *dieappsv1.DeploymentDieMut) error {
		if err := die.Feed(m, server); err != nil {
			return err
		}
		m.Spec().Replicas().Set(replicas)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d, nil
	/*mentor:end*/
}

// Settled returns a copy of a die whose value is what later changes are
// measured from, without intent.
func Settled(d *dieappsv1.DeploymentDie) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(3): tare the die.
	return nil
	*/
	return die.Tare(d)
	/*mentor:end*/
}

// Retry returns a copy of an update moved onto the server's latest
// Deployment, keeping the update's intent.
func Retry(update *dieappsv1.DeploymentDie, latest *appsv1.Deployment) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(4): rebase the update onto latest.
	return nil, nil
	*/
	d, err := die.StampE(update, func(m *dieappsv1.DeploymentDieMut) error {
		return die.Rebase(m, latest)
	})
	if err != nil {
		return nil, err
	}
	return d, nil
	/*mentor:end*/
}

// ErrConflict is Send's error when the Deployment changed on the server
// since the update was read.
var ErrConflict = errors.New("conflict")

// Send sends an update to the server. When it conflicts, it returns
// ErrConflict, and the server's latest Deployment.
type Send func(update *dieappsv1.DeploymentDie) (latest *appsv1.Deployment, err error)

// Scale scales a Deployment from the server, sending the update at most 3
// times, retrying it on the latest Deployment after each conflict, and
// returns it settled.
func Scale(server *appsv1.Deployment, replicas int32, send Send) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(5): make the update, send it, retry it on a conflict, and settle
	// it when it succeeds, with your functions above. After 3 conflicts,
	// return an error that wraps ErrConflict and describes the update.
	return nil, nil
	*/
	update, err := Update(server, replicas)
	if err != nil {
		return nil, err
	}
	for range 3 {
		latest, err := send(update)
		if err == nil {
			return Settled(update), nil
		}
		if !errors.Is(err, ErrConflict) {
			return nil, err
		}
		if update, err = Retry(update, latest); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("gave up after 3 conflicts: %s: %w", Describe(update), ErrConflict)
	/*mentor:end*/
}
