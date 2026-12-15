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

package nodes_test

import (
	"testing"

	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"

	"reconciler.io/dies/tutorials/internal/check"
	nodes "reconciler.io/dies/tutorials/lessons/21-unstructured"
)

func TestUnstructured(t *testing.T) {
	widget := func(t *testing.T) *dieunstructured.Object {
		m := dieunstructured.BlankFor("example.dev/v1", "Widget").DieMutable()
		dietesting.NoError(t, die.FeedJSON(m, []byte(`{
			"apiVersion": "example.dev/v1", "kind": "Widget",
			"metadata": {"namespace": "default", "name": "web"},
			"spec": {
				"replicas": 2,
				"ports": [{"name": "http", "port": 80}],
				"template": {"spec": {"containers": [{"name": "app", "image": "app:1"}, {"name": "proxy", "image": "envoy:1"}]}}
			}
		}`)))
		return m.DieImmutable()
	}
	node := func(d *dieunstructured.Object, fields ...string) *dieunstructured.Node {
		n := d.Node()
		for _, f := range fields {
			n = n.Field(f)
		}
		return n
	}

	t.Run("task 1: a blank of a kind", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieunstructured.Object, error) { return nodes.Widget("default", "web", 3) })
		check.NoError(t, "Widget should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.Equal(t, "The widget should be a Widget.", node(d, "kind").Get(), any("Widget"),
			"dieunstructured.BlankFor(\"example.dev/v1\", \"Widget\") is a blank of the kind.")
		check.Equal(t, "The widget should be named web.", d.GetName(), "web", "an unstructured die is a metav1.Object: m.SetName(name).")
		check.Equal(t, "The widget should be in the default namespace.", d.GetNamespace(), "default")
		check.Equal(t, "The widget should have 3 replicas.", node(d, "spec", "replicas").Get(), any(int64(3)),
			"m.Node().Field(\"spec\").Field(\"replicas\").Set(replicas): a node's integers are int64s, as JSON decodes them.")
	})

	t.Run("task 2: reading a node", func(t *testing.T) {
		replicas, ok := check.Call2(t, func() (int64, bool) { return nodes.Replicas(widget(t)) })
		check.Todo(t, 2, ok || replicas != 0)
		check.Equal(t, "Replicas of a widget with 2 should return 2.", replicas, int64(2),
			"d.Node().Field(\"spec\").Field(\"replicas\").Get() returns an any: assert it's an int64.")
		check.Equal(t, "Replicas of a widget with 2 should report it has them.", ok, true)
		_, ok = check.Call2(t, func() (int64, bool) {
			return nodes.Replicas(dieunstructured.BlankFor("example.dev/v1", "Widget"))
		})
		check.Equal(t, "Replicas of a widget without them should report it hasn't.", ok, false, "a node's Has() reports whether it's there.")
	})

	t.Run("task 3: an item by its keys", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieunstructured.Object, error) { return nodes.WithPort(widget(t), "metrics", 9090) })
		check.NoError(t, "WithPort should succeed.", err)
		check.Todo(t, 3, d != nil)
		ports := node(d, "spec", "ports")
		check.Equal(t, "The widget should have 2 ports.", ports.Len(), 2,
			"Item(\"name\", name) is the list's item with that name: writing to it adds it, if it isn't there.")
		check.Equal(t, "Its metrics port should be 9090.", ports.Item("name", "metrics").Field("port").Get(), any(int64(9090)))

		_, err = check.Call2(t, func() (*dieunstructured.Object, error) {
			return nodes.WithPort(check.Failing(widget(t)), "metrics", 9090)
		})
		check.Propagated(t, "When its write fails, WithPort should return the error.", err,
			"return what DieStampE returns: the stamped die, or the error your function returned.")
	})

	t.Run("task 4: a typed die of a part", func(t *testing.T) {
		got := check.Call(t, func() string { return nodes.AppImage(widget(t)) })
		check.Todo(t, 4, got != "")
		check.Equal(t, "AppImage should return the app container's image.", got, "app:1",
			"dieunstructured.JigAs[*diecorev1.PodSpecDie](node) reads a node through a typed die, with its accessors.")
	})

	t.Run("task 5: writing through a typed die", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieunstructured.Object, error) { return nodes.WithAppImage(widget(t), "app:2") })
		check.NoError(t, "WithAppImage should succeed.", err)
		check.Todo(t, 5, d != nil)
		containers := node(d, "spec", "template", "spec", "containers")
		check.Equal(t, "The app container should run app:2.", containers.Item("name", "app").Field("image").Get(), any("app:2"),
			"within a stamp, dieunstructured.JigAsMut[*diecorev1.PodSpecDieMut](node) writes to the unstructured die.")
		check.Equal(t, "The proxy container should still run envoy:1.", containers.Item("name", "proxy").Field("image").Get(), any("envoy:1"))
		check.Equal(t, "Its intent should be only the image.", die.Intent(d),
			`set .spec.template.spec.containers[name=app].image = "app:2"`)

		_, err = check.Call2(t, func() (*dieunstructured.Object, error) { return nodes.WithAppImage(check.Failing(widget(t)), "app:2") })
		check.Propagated(t, "When its write fails, WithAppImage should return the error.", err,
			"return the error of the image's write through the typed die, from the function you give DieStampE.")
	})

	t.Run("task 6: a canary", func(t *testing.T) {
		web := widget(t)
		d, err := check.Call2(t, func() (*dieunstructured.Object, error) { return nodes.Canary(web, "app:2") })
		check.NoError(t, "Canary should succeed.", err)
		check.Todo(t, 6, d != nil)
		check.Equal(t, "The canary should be in the widget's namespace.", d.GetNamespace(), "default",
			"Widget, of task 1, makes it: d.GetNamespace() and d.GetName() read the widget's.")
		check.Equal(t, "The canary should be named web-canary.", d.GetName(), "web-canary")
		replicas, _ := nodes.Replicas(d)
		check.Equal(t, "The canary should have 1 replica.", replicas, int64(1))
		check.Equal(t, "The canary should have the widget's http port, 80.", node(d, "spec", "ports").Item("name", "http").Field("port").Get(), any(int64(80)),
			"range over the widget's .spec.ports, for i := range ports.Len(), reading each ports.Index(i)'s name and port, and add each with WithPort, of task 3.")
		check.Equal(t, "The canary should run app:2.", nodes.AppImage(d), "app:2",
			"WithAppImage, of task 5, sets it.")
		check.Equal(t, "The widget should still run app:1.", nodes.AppImage(web), "app:1")
		d, err = check.Call2(t, func() (*dieunstructured.Object, error) { return nodes.Canary(web, "app:1") })
		check.NoError(t, "Canary of the image the widget runs should succeed.", err)
		check.True(t, "Canary of the image the widget runs should return nil.", d == nil,
			"AppImage, of task 4, reads what the widget runs.")
	})
}
