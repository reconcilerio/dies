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
	"reconciler.io/dies/v2/die/jsonpath"
)

// Images returns the image of each of a Deployment's containers, in order.
func Images(d *dieappsv1.DeploymentDie) ([]string, error) {
	/*tutor:stub
	// TODO(1): find the values at .spec.template.spec.containers[*].image.
	return nil, nil
	*/
	found, err := jsonpath.FindValues[string](d, ".spec.template.spec.containers[*].image")
	if err != nil {
		return nil, err
	}
	images := make([]string, len(found))
	for i, v := range found {
		images[i] = v.Get()
	}
	return images, nil
	/*tutor:end*/
}

// Namespace returns the namespace of the object a pod spec is part of.
func Namespace(spec *diecorev1.PodSpecDie) (string, error) {
	/*tutor:stub
	// TODO(2): find the value at the root's .metadata.namespace.
	return "", nil
	*/
	found, err := jsonpath.FindValues[string](spec, "$.metadata.namespace")
	if err != nil || len(found) == 0 {
		return "", err
	}
	return found[0].Get(), nil
	/*tutor:end*/
}

// Sidecars returns the containers of a pod spec that aren't named app.
func Sidecars(spec *diecorev1.PodSpecDie) ([]*diecorev1.ContainerDie, error) {
	/*tutor:stub
	// TODO(3): find the container dies, with a filter.
	return nil, nil
	*/
	return jsonpath.FindDies[*diecorev1.ContainerDie](spec, ".containers[?(@.name!='app')]")
	/*tutor:end*/
}

// Pin returns a copy of a Deployment whose every container, init
// containers included, runs an image.
func Pin(d *dieappsv1.DeploymentDie, image string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(4): in a DieStampE of d, find the mutable values of every
	// container's image, and set each.
	return nil, nil
	*/
	out, err := d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		found, err := jsonpath.FindValuesMut[string](m, ".spec.template.spec['containers','initContainers'][*].image")
		if err != nil {
			return err
		}
		for _, v := range found {
			v.Set(image)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
	/*tutor:end*/
}

// Mirror returns a copy of a Deployment whose containers and init containers
// but app pull their images through its namespace's mirror, as
// <mirror>/<image>: mirrors are by namespace.
func Mirror(d *dieappsv1.DeploymentDie, mirrors map[string]string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(5): find the pod spec's namespace with your function above, and
	// write through the images of every container but app with an
	// expression.
	return nil, nil
	*/
	namespace, err := Namespace(d.Spec().Template().Spec())
	if err != nil {
		return nil, err
	}
	mirror, ok := mirrors[namespace]
	if !ok {
		return d, nil
	}
	out, err := d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		found, err := jsonpath.FindValuesMut[string](m, ".spec.template.spec['containers','initContainers'][?(@.name!='app')].image")
		if err != nil {
			return err
		}
		for _, v := range found {
			v.Set(mirror + "/" + v.Get())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
	/*tutor:end*/
}
