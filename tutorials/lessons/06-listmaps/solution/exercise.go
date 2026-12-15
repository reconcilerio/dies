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

package listmaps

import (
	"maps"
	"slices"

	corev1 "k8s.io/api/core/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
)

// WithImage returns a copy of a Deployment whose container runs an image,
// adding the container if the pod doesn't have it.
func WithImage(d *dieappsv1.DeploymentDie, container, image string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(1): set the image of the container with the name.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Template().Spec().Containers().At(container).Image().Set(image)
	})
	/*tutor:end*/
}

// ContainerNames returns the names of a Deployment's containers, in order.
func ContainerNames(d *dieappsv1.DeploymentDie) []string {
	/*tutor:stub
	// TODO(2): return the containers' keys.
	return nil
	*/
	return d.Spec().Template().Spec().Containers().Keys()
	/*tutor:end*/
}

// Images returns each of a Deployment's containers' images, by name.
func Images(d *dieappsv1.DeploymentDie) map[string]string {
	/*tutor:stub
	// TODO(3): range over the containers.
	return nil
	*/
	images := map[string]string{}
	for name, c := range d.Spec().Template().Spec().Containers().All() {
		images[name] = c.Image().Get()
	}
	return images
	/*tutor:end*/
}

// Without returns a copy of a Deployment without a container.
func Without(d *dieappsv1.DeploymentDie, container string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(4): remove the container.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Template().Spec().Containers().Remove(container)
	})
	/*tutor:end*/
}

// Exposed returns a copy of a Deployment whose container has a named port.
func Exposed(d *dieappsv1.DeploymentDie, container, name string, port int32) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(5): set the name of the container's TCP port.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		ports := m.Spec().Template().Spec().Containers().At(container).Ports()
		return ports.At(diecorev1.ContainerPortKey{ContainerPort: port}).Name().Set(name)
	})
	/*tutor:end*/
}

// Replaced returns a copy of a Deployment with a container replaced whole,
// or added.
func Replaced(d *dieappsv1.DeploymentDie, c corev1.Container) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(6): set the container, whole.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Template().Spec().Containers().Set(c)
	})
	/*tutor:end*/
}

// Deploy returns a copy of a Deployment whose containers are a release's:
// each runs its image, new containers are added in the order of their
// names, and containers the release doesn't name are removed.
func Deploy(d *dieappsv1.DeploymentDie, release map[string]string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(7): remove the containers the release doesn't name, then set each
	// image, with your functions above.
	return nil, nil
	*/
	var err error
	for _, name := range ContainerNames(d) {
		if _, ok := release[name]; !ok {
			if d, err = Without(d, name); err != nil {
				return nil, err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(release)) {
		if d, err = WithImage(d, name, release[name]); err != nil {
			return nil, err
		}
	}
	return d, nil
	/*tutor:end*/
}
