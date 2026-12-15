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

package listmaps_test

import (
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diefields "reconciler.io/dies/v2/die/fields"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	listmaps "reconciler.io/dies/tutorials/lessons/06-listmaps"
)

func TestListMaps(t *testing.T) {
	web, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		containers := m.Spec().Template().Spec().Containers()
		return errors.Join(
			containers.At("app").Image().Set("app:1"),
			containers.At("app").Args().SetValue("--port=8080"),
			containers.At("proxy").Image().Set("envoy:1"),
		)
	})
	dietesting.NoError(t, err)

	t.Run("task 1: an element by its key", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return listmaps.WithImage(web, "app", "app:2") })
		check.NoError(t, "WithImage should succeed.", err)
		check.Todo(t, 1, d != nil)
		containers := d.Spec().Template().Spec().Containers()
		check.Equal(t, "The app container should run app:2.", containers.At("app").Image().Get(), "app:2",
			"Containers().At(name) is the container with that name: set its Image().")
		check.Equal(t, "The Deployment should still have 2 containers.", containers.Len(), 2,
			"stamp the Deployment you're given: At finds the container that's there, rather than adding another.")

		d, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return listmaps.WithImage(web, "sidecar", "log:1") })
		check.NoError(t, "WithImage of a new container should succeed.", err)
		containers = d.Spec().Template().Spec().Containers()
		check.Equal(t, "WithImage of a container the pod doesn't have should add it.", containers.Len(), 3,
			"writing to At of a key that isn't there adds the element, with its key set.")
		check.Equal(t, "The sidecar container should run log:1.", containers.At("sidecar").Image().Get(), "log:1")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return listmaps.WithImage(check.Failing(web), "app", "app:2")
		})
		check.Propagated(t, "When its write fails, WithImage should return the error.", err,
			"return what DieStamp returns: the stamped die, or the error your function returned.")
	})

	t.Run("task 2: the keys", func(t *testing.T) {
		got := check.Call(t, func() []string { return listmaps.ContainerNames(web) })
		check.Todo(t, 2, got != nil)
		check.DeepEqual(t, "ContainerNames should return the names of the containers, in order.", got, []string{"app", "proxy"},
			"a list map's Keys() returns its elements' keys, in the list's order.")
	})

	t.Run("task 3: every element", func(t *testing.T) {
		got := check.Call(t, func() map[string]string { return listmaps.Images(web) })
		check.Todo(t, 3, got != nil)
		check.DeepEqual(t, "Images should return each container's image, by its name.", got, map[string]string{"app": "app:1", "proxy": "envoy:1"},
			"for name, c := range ….Containers().All() ranges over each key and its element's die.")
	})

	t.Run("task 4: removing an element", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return listmaps.Without(web, "proxy") })
		check.NoError(t, "Without should succeed.", err)
		check.Todo(t, 4, d != nil)
		containers := d.Spec().Template().Spec().Containers()
		check.Equal(t, "The Deployment Without returns should have no proxy container.", containers.Has("proxy"), false,
			"a mutable list map's Remove(key) removes the element.")
		check.Equal(t, "The Deployment Without returns should keep its app container.", containers.Has("app"), true)

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return listmaps.Without(check.Failing(web), "proxy") })
		check.Propagated(t, "When its write fails, Without should return the error.", err,
			"Remove is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 5: a list map of two keys", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return listmaps.Exposed(web, "app", "http", 8080) })
		check.NoError(t, "Exposed should succeed.", err)
		check.Todo(t, 5, d != nil)
		ports := d.Spec().Template().Spec().Containers().At("app").Ports()
		check.Equal(t, "The app container should have 1 port.", ports.Len(), 1)
		check.Equal(t, "The app container's port 8080 should be named \"http\".",
			ports.At(diecorev1.ContainerPortKey{ContainerPort: 8080, Protocol: corev1.ProtocolTCP}).Name().Get(), "http",
			"ports are keyed by port and protocol: At(diecorev1.ContainerPortKey{ContainerPort: port}), as TCP is the protocol's default.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return listmaps.Exposed(check.Failing(web), "app", "http", 8080)
		})
		check.Propagated(t, "When its write fails, Exposed should return the error.", err,
			"return the error of the port's write, from the function you give DieStamp.")
	})

	t.Run("task 6: replacing an element whole", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return listmaps.Replaced(web, corev1.Container{Name: "app", Image: "app:3"})
		})
		check.NoError(t, "Replaced should succeed.", err)
		check.Todo(t, 6, d != nil)
		app := d.Spec().Template().Spec().Containers().At("app")
		check.Equal(t, "The app container should run app:3.", app.Image().Get(), "app:3")
		check.Equal(t, "The app container should have no args, as the container it was replaced with has none.", app.Args().Has(), false,
			"a list map's Set(element) replaces the element with its key whole: fields it doesn't have are cleared.")
		check.Equal(t, "The Deployment should still have 2 containers.", d.Spec().Template().Spec().Containers().Len(), 2)

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return listmaps.Replaced(check.Failing(web), corev1.Container{Name: "app", Image: "app:3"})
		})
		check.Propagated(t, "When its write fails, Replaced should return the error.", err,
			"the list map's Set is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 7: deploying a release", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return listmaps.Deploy(web, map[string]string{"app": "app:2", "logs": "fluent:1", "cache": "redis:7"})
		})
		check.NoError(t, "Deploy should succeed.", err)
		check.Todo(t, 7, d != nil)
		check.DeepEqual(t, "The Deployment Deploy returns should have the release's containers: app, then the new ones by name.", listmaps.ContainerNames(d), []string{"app", "cache", "logs"},
			"Without, of task 4, removes each container ContainerNames, of task 2, lists that the release doesn't name.",
			"WithImage, of task 1, adds a container that isn't there to the end: add them in the order of their names, as slices.Sorted(maps.Keys(release)) has them.")
		check.DeepEqual(t, "Each container should run the release's image.", listmaps.Images(d), map[string]string{"app": "app:2", "logs": "fluent:1", "cache": "redis:7"})
		check.DeepEqual(t, "The app container should keep its args.", d.Spec().Template().Spec().Containers().At("app").Args().Get(), []string{"--port=8080"},
			"set each container's image with WithImage, which writes through At, rather than replacing it whole.")
		check.DeepEqual(t, "The Deployment given to Deploy should keep its containers.", listmaps.ContainerNames(web), []string{"app", "proxy"},
			"each of your functions returns a copy: carry on from what it returns.")

		release := map[string]string{"app": "app:2", "logs": "fluent:1", "cache": "redis:7"}
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return listmaps.Deploy(check.Failing(web), release) })
		check.Propagated(t, "When removing a container fails, Deploy should return the error.", err,
			"return the error Without returns, before going on.")
		imaging := check.FailingAt(t, web, func(m *dieappsv1.DeploymentDieMut) diefields.ValueMut[string] {
			return m.Spec().Template().Spec().Containers().At("app").Image()
		})
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return listmaps.Deploy(imaging, release) })
		check.Propagated(t, "When setting an image fails, Deploy should return the error.", err,
			"return the error WithImage returns, before going on.")
	})
}
