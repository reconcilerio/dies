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

package feeding_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	feeding "reconciler.io/dies/tutorials/lessons/09-feeding"
)

func TestFeeding(t *testing.T) {
	t.Run("task 1: feeding YAML", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return feeding.FromYAML([]byte("metadata:\n  name: web\nspec:\n  replicas: 2\n"))
		})
		check.NoError(t, "FromYAML should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.Equal(t, "The Deployment FromYAML returns should be named \"web\".", d.Metadata().Name().Get(), "web",
			"die.FeedYAML(m, data) feeds YAML to a mutable die, within a stamp of the blank.")
		check.Equal(t, "The Deployment FromYAML returns should have 2 replicas.", d.Spec().Replicas().Get(), int32(2))

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return feeding.FromYAML([]byte("spec: [")) })
		check.True(t, "FromYAML of YAML that doesn't parse should return an error.", err != nil,
			"return the feed's error from your stamp's function.")
	})

	t.Run("task 2: a fixture from a file", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return feeding.FromFile("testdata/deployment.yaml") })
		check.NoError(t, "FromFile of testdata/deployment.yaml should succeed.", err)
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The Deployment FromFile returns should be the file's, named \"web\".", d.Metadata().Name().Get(), "web",
			"die.FeedYAMLFile(dieappsv1.DeploymentBlank, name) reads a file, and returns an immutable die of it.")
		check.Equal(t, "Its app container should run app:1.", d.Spec().Template().Spec().Containers().At("app").Image().Get(), "app:1")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return feeding.FromFile("testdata/missing.yaml") })
		check.True(t, "FromFile of a file that isn't there should return an error that it isn't.", errors.Is(err, fs.ErrNotExist),
			"return the error die.FeedYAMLFile returns.")
	})

	web, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(m.Metadata().Name().Set("web"), m.Spec().Replicas().Set(2))
	})
	dietesting.NoError(t, err)

	t.Run("task 3: releasing a Go value", func(t *testing.T) {
		v := check.Call(t, func() *appsv1.Deployment { return feeding.Value(web) })
		check.Todo(t, 3, v != nil)
		check.Equal(t, "The Deployment Value returns should be named \"web\".", v.Name, "web",
			"d.DieRelease() returns a copy of the die's value.")
		v.Name = "changed"
		check.Equal(t, "Changing the Deployment Value returns should leave the die as it was.", web.Metadata().Name().Get(), "web",
			"DieRelease returns a copy, so nothing you do to it changes the die.")
	})

	t.Run("task 4: releasing JSON", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return feeding.ToJSON(web) })
		check.NoError(t, "ToJSON should succeed.", err)
		check.Todo(t, 4, b != nil)
		var got map[string]any
		check.NoError(t, "ToJSON should return JSON.", json.Unmarshal(b, &got))
		check.Equal(t, "The JSON should be a Deployment's.", got["kind"], any("Deployment"),
			"die.ReleaseJSON(d) returns a die's JSON.")
	})

	t.Run("task 5: a round trip keeps unknown fields", func(t *testing.T) {
		in := `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web"},"spec":{"replicas":1,"futureField":"keep me"}}`
		b, err := check.Call2(t, func() ([]byte, error) { return feeding.Rescale([]byte(in), 4) })
		check.NoError(t, "Rescale should succeed.", err)
		check.Todo(t, 5, b != nil)
		var got struct {
			Spec map[string]any `json:"spec"`
		}
		check.NoError(t, "Rescale should return JSON.", json.Unmarshal(b, &got))
		check.Equal(t, "The JSON Rescale returns should have 4 replicas.", got.Spec["replicas"], any(float64(4)))
		check.Equal(t, "The JSON Rescale returns should keep spec.futureField, which Deployments don't have yet.", got.Spec["futureField"], any("keep me"),
			"feed the JSON to a die with die.FeedJSON, which keeps fields its type doesn't have, and release it with ToJSON, of task 4: Value, of task 3, returns a Go value, which would drop them.")

		_, err = check.Call2(t, func() ([]byte, error) { return feeding.Rescale([]byte(`{"spec":`), 4) })
		check.True(t, "Rescale of JSON that doesn't parse should return an error.", err != nil,
			"return the feed's error from your stamp's function, and the stamp's error from Rescale.")
	})
}
