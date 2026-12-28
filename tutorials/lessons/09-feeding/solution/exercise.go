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

package feeding

import (
	appsv1 "k8s.io/api/apps/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// FromYAML returns a die of a Deployment's YAML.
func FromYAML(data []byte) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(1): feed the YAML to the blank in a die.StampE, and return its
	// error.
	return nil, nil
	*/
	return die.StampE(dieappsv1.DeploymentDieBlank, func(m *dieappsv1.DeploymentDieMut) error {
		return die.FeedYAML(m, data)
	})
	/*mentor:end*/
}

// FromFile returns a die of a Deployment in a YAML file.
func FromFile(name string) (*dieappsv1.DeploymentDie, error) {
	/*mentor:stub
	// TODO(2): feed the file to the blank.
	return nil, nil
	*/
	return die.FeedYAMLFile(dieappsv1.DeploymentDieBlank, name)
	/*mentor:end*/
}

// Value returns a die's Deployment, as a Go value of its own.
func Value(d *dieappsv1.DeploymentDie) *appsv1.Deployment {
	/*mentor:stub
	// TODO(3): release the die's value.
	return nil
	*/
	return die.Release(d)
	/*mentor:end*/
}

// ToJSON returns a Deployment's JSON.
func ToJSON(d *dieappsv1.DeploymentDie) ([]byte, error) {
	/*mentor:stub
	// TODO(4): release the die as JSON.
	return nil, nil
	*/
	return die.ReleaseJSON(d)
	/*mentor:end*/
}

// Rescale reads a Deployment's JSON, sets its replicas, and returns its JSON
// again, keeping every field, even those this version of Kubernetes doesn't
// know.
func Rescale(data []byte, replicas int32) ([]byte, error) {
	/*mentor:stub
	// TODO(5): feed the JSON to the blank in a die.StampE, and set the
	// replicas, then release its JSON with your function above.
	return nil, nil
	*/
	d, err := die.StampE(dieappsv1.DeploymentDieBlank, func(m *dieappsv1.DeploymentDieMut) error {
		if err := die.FeedJSON(m, data); err != nil {
			return err
		}
		m.Spec().Replicas().Set(replicas)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ToJSON(d)
	/*mentor:end*/
}
