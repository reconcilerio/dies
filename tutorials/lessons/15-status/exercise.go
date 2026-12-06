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

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/client/v2"
)

// Manager is the field manager this lesson's applies are made as.
const Manager = "tutorial"

// ReportReady applies a Deployment's ready replicas to its status, and
// returns it as the server has it.
func ReportReady(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, name string, ready int32) (*dieappsv1.DeploymentDie, error) {
	// TODO(1): apply .status.readyReplicas through the status subresource.
	return nil, nil
}

// MarkAvailable applies a Deployment's Available condition, true, with a
// reason, and returns it as the server has it.
func MarkAvailable(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, name, reason string) (*dieappsv1.DeploymentDie, error) {
	// TODO(2): apply the Available condition through the status subresource.
	return nil, nil
}

// Names returns the names of the Deployments in a namespace.
func Names(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace string) ([]string, error) {
	// TODO(3): list the namespace's Deployments.
	return nil, nil
}

// Tier returns the names of the Deployments in a namespace with a tier
// label.
func Tier(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, tier string) ([]string, error) {
	// TODO(4): list the namespace's Deployments labeled tier: tier.
	return nil, nil
}

// MarkTierAvailable marks each Deployment of a namespace's tier available,
// with a reason, and returns their names.
func MarkTierAvailable(ctx context.Context, deployments client.TypedClient[*dieappsv1.DeploymentDie], namespace, tier, reason string) ([]string, error) {
	// TODO(5): list the tier's Deployments, and mark each available, with
	// your functions above.
	return nil, nil
}
