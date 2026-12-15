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

package paths_test

import (
	"errors"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	paths "reconciler.io/dies/tutorials/lessons/23-jsonpath"
)

func TestJSONPath(t *testing.T) {
	web, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		spec := m.Spec().Template().Spec()
		return errors.Join(
			m.Metadata().Namespace().Set("prod"),
			spec.Containers().At("app").Image().Set("app:1"),
			spec.Containers().At("proxy").Image().Set("envoy:1"),
			spec.Containers().At("logs").Image().Set("fluent:1"),
			spec.InitContainers().At("migrate").Image().Set("migrate:1"),
		)
	})
	dietesting.NoError(t, err)

	t.Run("task 1: finding values", func(t *testing.T) {
		images, err := check.Call2(t, func() ([]string, error) { return paths.Images(web) })
		check.NoError(t, "Images should succeed.", err)
		check.Todo(t, 1, images != nil)
		check.DeepEqual(t, "Images should return each container's image, in order.", images, []string{"app:1", "envoy:1", "fluent:1"},
			"jsonpath.FindValues[string](d, \".spec.template.spec.containers[*].image\") finds a handle of each.")
	})

	t.Run("task 2: from the root", func(t *testing.T) {
		ns, err := check.Call2(t, func() (string, error) { return paths.Namespace(web.Spec().Template().Spec()) })
		check.NoError(t, "Namespace should succeed.", err)
		check.Todo(t, 2, ns != "")
		check.Equal(t, "Namespace of the Deployment's pod spec should return the Deployment's namespace.", ns, "prod",
			"$ is the root, the Deployment, where . is the die you query: \"$.metadata.namespace\".")
	})

	t.Run("task 3: a filter", func(t *testing.T) {
		sidecars, err := check.Call2(t, func() ([]*diecorev1.ContainerDie, error) { return paths.Sidecars(web.Spec().Template().Spec()) })
		check.NoError(t, "Sidecars should succeed.", err)
		check.Todo(t, 3, sidecars != nil)
		var names []string
		for _, c := range sidecars {
			names = append(names, c.Name().Get())
		}
		check.DeepEqual(t, "Sidecars should return the proxy and logs containers.", names, []string{"proxy", "logs"},
			"jsonpath.FindDies[*diecorev1.ContainerDie](spec, \".containers[?(@.name!='app')]\") finds the dies a filter matches.")
	})

	t.Run("task 4: writing through matches", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return paths.Pin(web, "pinned:1") })
		check.NoError(t, "Pin should succeed.", err)
		check.Todo(t, 4, d != nil)
		spec := d.Spec().Template().Spec()
		for name, c := range spec.Containers().All() {
			check.Equal(t, "The "+name+" container should run pinned:1.", c.Image().Get(), "pinned:1",
				"jsonpath.FindValuesMut[string](m, …) finds handles that write, within a stamp.")
		}
		check.Equal(t, "The migrate init container should run pinned:1.", spec.InitContainers().At("migrate").Image().Get(), "pinned:1",
			"a union of fields, ['containers','initContainers'], finds both lists' containers.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return paths.Pin(check.Failing(web), "pinned:1") })
		check.Propagated(t, "When its writes fail, Pin should return the error.", err,
			"collect each match's Set error, and return errors.Join of them from the function you give DieStamp.")
	})

	t.Run("task 5: a mirror", func(t *testing.T) {
		mirrors := map[string]string{"prod": "mirror.prod", "staging": "mirror.staging"}
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return paths.Mirror(web, mirrors) })
		check.NoError(t, "Mirror should succeed.", err)
		check.Todo(t, 5, d != nil)
		images, _ := paths.Images(d)
		check.DeepEqual(t, "The Deployment Mirror returns should pull every container's image but app's through mirror.prod.", images,
			[]string{"app:1", "mirror.prod/envoy:1", "mirror.prod/fluent:1"},
			"Namespace, of task 2, of d.Spec().Template().Spec(), finds the namespace, prod, whose mirror is mirror.prod.",
			"write through the images of the containers that aren't app, with a filter, as Sidecars, of task 3, finds them, and a union, as Pin, of task 4, writes them.")
		check.Equal(t, "Its init container should pull through mirror.prod too.", d.Spec().Template().Spec().InitContainers().At("migrate").Image().Get(), "mirror.prod/migrate:1",
			"a union, ['containers','initContainers'], finds both lists' elements.")
		images, _ = paths.Images(web)
		check.DeepEqual(t, "The Deployment given to Mirror should keep its images.", images, []string{"app:1", "envoy:1", "fluent:1"})
		d, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return paths.Mirror(web, map[string]string{"staging": "mirror.staging"})
		})
		check.NoError(t, "Mirror of a namespace without a mirror should succeed.", err)
		if d != nil {
			images, _ = paths.Images(d)
			check.DeepEqual(t, "Mirror of a namespace without a mirror should leave the images as they are.", images, []string{"app:1", "envoy:1", "fluent:1"})
		}

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return paths.Mirror(check.Failing(web), mirrors) })
		check.Propagated(t, "When its writes fail, Mirror should return the error.", err,
			"collect each match's Set error, and return errors.Join of them from the function you give DieStamp.")
	})
}
