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

package patches

import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// MergePatch returns a JSON merge patch of a Deployment's changes.
func MergePatch(d *dieappsv1.DeploymentDie) ([]byte, error) {
	/*mentor:stub
	// TODO(1): release the die's intent as a merge patch.
	return nil, nil
	*/
	return die.ReleaseMergePatch(d)
	/*mentor:end*/
}

// ApplyPatch returns a server-side apply request of a Deployment's changes.
func ApplyPatch(d *dieappsv1.DeploymentDie) ([]byte, error) {
	/*mentor:stub
	// TODO(2): release the die's intent as an apply patch.
	return nil, nil
	*/
	return die.ReleaseApplyPatch(d)
	/*mentor:end*/
}

// StatusApply returns a server-side apply request of only the changes to a
// Deployment's status subresource.
func StatusApply(d *dieappsv1.DeploymentDie) ([]byte, error) {
	/*mentor:stub
	// TODO(3): release an apply patch, scoped to the status subresource.
	return nil, nil
	*/
	return die.ReleaseApplyPatch(d, die.Subresource("status"))
	/*mentor:end*/
}

// MainApply returns a server-side apply request of the changes to a
// Deployment, but not its status.
func MainApply(d *dieappsv1.DeploymentDie) ([]byte, error) {
	/*mentor:stub
	// TODO(4): release an apply patch, scoped to the main resource.
	return nil, nil
	*/
	return die.ReleaseApplyPatch(d, die.MainResource())
	/*mentor:end*/
}

// ScalePatch returns a merge patch of only the changes to a Deployment's
// replicas.
func ScalePatch(d *dieappsv1.DeploymentDie) ([]byte, error) {
	/*mentor:stub
	// TODO(5): release a merge patch, scoped to only the replicas.
	return nil, nil
	*/
	return die.ReleaseMergePatch(d, die.Only(d.Spec().Replicas()))
	/*mentor:end*/
}

// Request is a request of an update: a patch, to the main resource, when
// Subresource is "", or else to a subresource, such as "status".
type Request struct {
	Subresource string
	Patch       []byte
}

// Requests returns the requests of a Deployment's update: an apply of the
// main resource without the replicas, an apply of the status, and a merge
// patch of the replicas to the scale subresource.
func Requests(d *dieappsv1.DeploymentDie) ([]Request, error) {
	/*mentor:stub
	// TODO(6): release each patch, with your functions above for the status
	// and the scale, and scopes passed together for the main resource.
	return nil, nil
	*/
	main, err := die.ReleaseApplyPatch(d, die.MainResource(), die.Except(d.Spec().Replicas()))
	if err != nil {
		return nil, err
	}
	status, err := StatusApply(d)
	if err != nil {
		return nil, err
	}
	scale, err := ScalePatch(d)
	if err != nil {
		return nil, err
	}
	return []Request{{"", main}, {"status", status}, {"scale", scale}}, nil
	/*mentor:end*/
}
