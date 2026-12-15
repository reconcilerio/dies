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

package status

import (
	"context"
	"errors"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die"
)

// Manager is the field manager this lesson's applies are made as.
const Manager = "tutorial"

// ReportReady applies a Deployment's ready replicas to its status, and
// returns it as the server has it.
func ReportReady(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, name string, ready int32) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(1): apply .status.readyReplicas through the status subresource.
	return nil, nil
	*/
	return applyStatus(ctx, deployments, namespace, name, func(m *dieappsv1.DeploymentDieMut) error {
		return m.Status().ReadyReplicas().Set(ready)
	})
	/*tutor:end*/
}

// MarkAvailable applies a Deployment's Available condition, true, with a
// reason, and returns it as the server has it.
func MarkAvailable(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, name, reason string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(2): apply the Available condition through the status subresource.
	return nil, nil
	*/
	return applyStatus(ctx, deployments, namespace, name, func(m *dieappsv1.DeploymentDieMut) error {
		available := m.Status().Conditions().At(dieappsv1.DeploymentAvailable)
		return errors.Join(
			available.Status().Set(diecorev1.ConditionTrue),
			available.Reason().Set(reason),
		)
	})
}

// applyStatus applies the status a function writes to a blank of a
// Deployment's identity.
func applyStatus(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, name string, fn func(m *dieappsv1.DeploymentDieMut) error) (*dieappsv1.DeploymentDie, error) {
	d, err := dieappsv1.DeploymentBlank.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set(namespace),
			m.Metadata().Name().Set(name),
			fn(m),
		)
	})
	if err != nil {
		return nil, err
	}
	ac, err := die.ReleaseApplyConfiguration(d, die.Subresource("status"))
	if err != nil {
		return nil, err
	}
	return deployments.SubResource("status").Apply(ctx, ac, client.FieldOwner(Manager))
	/*tutor:end*/
}

// Names returns the names of the Deployments in a namespace.
func Names(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace string) ([]string, error) {
	/*tutor:stub
	// TODO(3): list the namespace's Deployments.
	return nil, nil
	*/
	return names(ctx, deployments, client.InNamespace(namespace))
	/*tutor:end*/
}

// Tier returns the names of the Deployments in a namespace with a tier
// label.
func Tier(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, tier string) ([]string, error) {
	/*tutor:stub
	// TODO(4): list the namespace's Deployments labeled tier: tier.
	return nil, nil
	*/
	return names(ctx, deployments, client.InNamespace(namespace), client.MatchingLabels{"tier": tier})
}

func names(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], opts ...client.ListOption) ([]string, error) {
	list, err := deployments.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, d := range list.Items {
		names = append(names, d.Metadata().Name().Get())
	}
	return names, nil
	/*tutor:end*/
}

// MarkTierAvailable marks each Deployment of a namespace's tier available,
// with a reason, and returns their names.
func MarkTierAvailable(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, tier, reason string) ([]string, error) {
	/*tutor:stub
	// TODO(5): list the tier's Deployments, and mark each available, with
	// your functions above.
	return nil, nil
	*/
	names, err := Tier(ctx, deployments, namespace, tier)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if _, err := MarkAvailable(ctx, deployments, namespace, name, reason); err != nil {
			return nil, err
		}
	}
	return names, nil
	/*tutor:end*/
}
