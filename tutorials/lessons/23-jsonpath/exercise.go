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

package paths

import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
)

// Images returns the image of each of a Deployment's containers, in order.
func Images(d *dieappsv1.DeploymentDie) ([]string, error) {
	// TODO(1): find the values at .spec.template.spec.containers[*].image.
	return nil, nil
}

// Namespace returns the namespace of the object a pod spec is part of.
func Namespace(spec *diecorev1.PodSpecDie) (string, error) {
	// TODO(2): find the value at the root's .metadata.namespace.
	return "", nil
}

// Sidecars returns the containers of a pod spec that aren't named app.
func Sidecars(spec *diecorev1.PodSpecDie) ([]*diecorev1.ContainerDie, error) {
	// TODO(3): find the container dies, with a filter.
	return nil, nil
}

// Pin returns a copy of a Deployment whose every container, init
// containers included, runs an image.
func Pin(d *dieappsv1.DeploymentDie, image string) (*dieappsv1.DeploymentDie, error) {
	// TODO(4): in a die.StampE of d, find the mutable values of every
	// container's image, and set each.
	return nil, nil
}

// Mirror returns a copy of a Deployment whose containers and init containers
// but app pull their images through its namespace's mirror, as
// <mirror>/<image>: mirrors are by namespace.
func Mirror(d *dieappsv1.DeploymentDie, mirrors map[string]string) (*dieappsv1.DeploymentDie, error) {
	// TODO(5): find the pod spec's namespace with your function above, and
	// write through the images of every container but app with an
	// expression.
	return nil, nil
}
