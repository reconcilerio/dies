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

package nodes

import (
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Widget returns a new example.dev/v1 Widget, a kind without Go types, with
// replicas.
func Widget(namespace, name string, replicas int64) (*dieunstructured.Object, error) {
	/*tutor:stub
	// TODO(1): stamp a blank for the kind: its namespace, name, and
	// .spec.replicas.
	return nil, nil
	*/
	return dieunstructured.BlankFor("example.dev/v1", "Widget").DieStampE(func(m *dieunstructured.ObjectMut) error {
		m.SetNamespace(namespace)
		m.SetName(name)
		return m.Node().Field("spec").Field("replicas").Set(replicas)
	})
	/*tutor:end*/
}

// Replicas returns a widget's replicas, and whether it has any.
func Replicas(d *dieunstructured.Object) (int64, bool) {
	/*tutor:stub
	// TODO(2): read the .spec.replicas node.
	return 0, false
	*/
	n := d.Node().Field("spec").Field("replicas")
	replicas, ok := n.Get().(int64)
	return replicas, ok && n.Has()
	/*tutor:end*/
}

// WithPort returns a copy of a widget with a named port, in .spec.ports, a
// list keyed by name.
func WithPort(d *dieunstructured.Object, name string, port int64) (*dieunstructured.Object, error) {
	/*tutor:stub
	// TODO(3): set the port of the item named name.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("spec").Field("ports").Item("name", name).Field("port").Set(port)
	})
	/*tutor:end*/
}

// AppImage returns the image of the app container of a widget's pod
// template, at .spec.template.
func AppImage(d *dieunstructured.Object) string {
	/*tutor:stub
	// TODO(4): read the template's spec through a typed die of a pod spec.
	return ""
	*/
	spec := dieunstructured.JigAs[*diecorev1.PodSpecDie](d.Node().Field("spec").Field("template").Field("spec"))
	return spec.Containers().At("app").Image().Get()
	/*tutor:end*/
}

// WithAppImage returns a copy of a widget whose app container runs an
// image.
func WithAppImage(d *dieunstructured.Object, image string) (*dieunstructured.Object, error) {
	/*tutor:stub
	// TODO(5): write through a mutable typed die of the template's spec.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieunstructured.ObjectMut) error {
		spec := dieunstructured.JigAsMut[*diecorev1.PodSpecDieMut](m.Node().Field("spec").Field("template").Field("spec"))
		return spec.Containers().At("app").Image().Set(image)
	})
	/*tutor:end*/
}

// Canary returns a new widget beside a widget, named <name>-canary, with 1
// replica, the widget's ports, and its app container running an image, or
// nil when the widget's app runs the image already.
func Canary(d *dieunstructured.Object, image string) (*dieunstructured.Object, error) {
	/*tutor:stub
	// TODO(6): make a new widget, copy each port, and set the app's image,
	// with your functions above.
	return nil, nil
	*/
	if AppImage(d) == image {
		return nil, nil
	}
	canary, err := Widget(d.GetNamespace(), d.GetName()+"-canary", 1)
	if err != nil {
		return nil, err
	}
	ports := d.Node().Field("spec").Field("ports")
	for i := range ports.Len() {
		port := ports.Index(i)
		name, _ := port.Field("name").Get().(string)
		number, _ := port.Field("port").Get().(int64)
		if canary, err = WithPort(canary, name, number); err != nil {
			return nil, err
		}
	}
	return WithAppImage(canary, image)
	/*tutor:end*/
}
