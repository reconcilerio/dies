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

package apply

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die"
)

// Manager is the field manager this lesson's applies are made as.
const Manager = "tutorial"

// Desired returns the Deployment a controller wants: built from a blank,
// with only what it cares about.
func Desired(namespace, name, image string) *dieappsv1.DeploymentDie {
	/*mentor:stub
	// TODO(1): stamp the blank: its namespace and name, a selector and pod
	// labels of app: name, and an app container running the image.
	return nil
	*/
	return dieappsv1.DeploymentDieBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Metadata().Namespace().Set(namespace)
		m.Metadata().Name().Set(name)
		m.Spec().Selector().MatchLabels().Set("app", name)
		m.Spec().Template().Metadata().Labels().Set("app", name)
		m.Spec().Template().Spec().Containers().At("app").Image().Set(image)
	})
	/*mentor:end*/
}

// Apply applies a Deployment as Manager, and returns it as the server has
// it.
func Apply(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], d *dieappsv1.DeploymentDie) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(2): release the die's apply configuration, and apply it.
	return nil, nil
	*/
	ac, err := die.ReleaseApplyConfiguration(d)
	if err != nil {
		return nil, err
	}
	return deployments.Apply(ctx, ac, client.FieldOwner(Manager))
	/*mentor:end*/
}

// Scale applies only a Deployment's replicas, as another manager, and
// returns the server's error if another manager owns them.
func Scale(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, name, manager string, replicas int32) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(3): apply a Deployment of only its identity and replicas.
	return nil, nil
	*/
	d := dieappsv1.DeploymentDieBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Metadata().Namespace().Set(namespace)
		m.Metadata().Name().Set(name)
		m.Spec().Replicas().Set(replicas)
	})
	ac, err := die.ReleaseApplyConfiguration(d)
	if err != nil {
		return nil, err
	}
	return deployments.Apply(ctx, ac, client.FieldOwner(manager))
	/*mentor:end*/
}

// ForceScale is Scale, taking the replicas from any other manager that owns
// them.
func ForceScale(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, name, manager string, replicas int32) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(4): as Scale, forcing ownership.
	return nil, nil
	*/
	d := dieappsv1.DeploymentDieBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Metadata().Namespace().Set(namespace)
		m.Metadata().Name().Set(name)
		m.Spec().Replicas().Set(replicas)
	})
	ac, err := die.ReleaseApplyConfiguration(d)
	if err != nil {
		return nil, err
	}
	return deployments.Apply(ctx, ac, client.FieldOwner(manager), client.ForceOwnership)
	/*mentor:end*/
}

// ScaleManager is the field manager Deploy applies the replicas as.
const ScaleManager = "tutorial-scale"

// Deploy applies a Deployment running an image as Manager, then its
// replicas as ScaleManager, forcing them if it's told to, and returns it as
// the server has it. Without force, it leaves replicas another manager owns.
func Deploy(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, name, image string, replicas int32, force bool) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(5): apply the desired Deployment, then scale it, with your
	// functions above, leaving the replicas on a conflict unless forced.
	return nil, nil
	*/
	applied, err := Apply(ctx, deployments, Desired(namespace, name, image))
	if err != nil {
		return nil, err
	}
	if force {
		return ForceScale(ctx, deployments, namespace, name, ScaleManager, replicas)
	}
	scaled, err := Scale(ctx, deployments, namespace, name, ScaleManager, replicas)
	if apierrors.IsConflict(err) {
		return applied, nil
	}
	return scaled, err
	/*mentor:end*/
}
