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
	"reconciler.io/dies/v2/die"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Widget returns a new example.dev/v1 Widget, a kind without Go types, with
// replicas.
func Widget(namespace, name string, replicas int64) *dieunstructured.Object {
	/*mentor:stub
	// TODO(1): stamp a blank for the kind: its namespace, name, and
	// .spec.replicas.
	return nil
	*/
	return dieunstructured.BlankFor("example.dev/v1", "Widget").DieStamp(func(m *dieunstructured.ObjectMut) {
		m.SetNamespace(namespace)
		m.SetName(name)
		m.Node().Field("spec").Field("replicas").Set(replicas)
	})
	/*mentor:end*/
}

// Replicas returns a widget's replicas, and whether it has any.
func Replicas(d *dieunstructured.Object) (int64, bool) {
	/*mentor:stub
	// TODO(2): read the .spec.replicas node.
	return 0, false
	*/
	n := d.Node().Field("spec").Field("replicas")
	replicas, ok := n.Get().(int64)
	return replicas, ok && n.Has()
	/*mentor:end*/
}

// WithPort returns a copy of a widget with a named port, in .spec.ports, a
// list keyed by name.
func WithPort(d *dieunstructured.Object, name string, port int64) *dieunstructured.Object {
	/*mentor:stub
	// TODO(3): set the port of the item named name.
	return nil
	*/
	return d.DieStamp(func(m *dieunstructured.ObjectMut) {
		m.Node().Field("spec").Field("ports").Item("name", name).Field("port").Set(port)
	})
	/*mentor:end*/
}

// Rescaled returns a copy of a widget with replicas, or an error when the
// widget's content can't hold them, such as a .spec that isn't an object.
func Rescaled(d *dieunstructured.Object, replicas int64) (*dieunstructured.Object, error) {
	/*mentor:stub
	// TODO(4): check .spec.replicas is writable, then set it, in a
	// die.StampE of d.
	return nil, nil
	*/
	out, err := die.StampE(d, func(m *dieunstructured.ObjectMut) error {
		n := m.Node().Field("spec").Field("replicas")
		if err := n.Writable(); err != nil {
			return err
		}
		n.Set(replicas)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
	/*mentor:end*/
}

// AppImage returns the image of the app container of a widget's pod
// template, at .spec.template.
func AppImage(d *dieunstructured.Object) string {
	/*mentor:stub
	// TODO(5): read the template's spec through a typed die of a pod spec.
	return ""
	*/
	spec := dieunstructured.JigAs[*diecorev1.PodSpecDie](d.Node().Field("spec").Field("template").Field("spec"))
	return spec.Containers().At("app").Image().Get()
	/*mentor:end*/
}

// WithAppImage returns a copy of a widget whose app container runs an
// image.
func WithAppImage(d *dieunstructured.Object, image string) *dieunstructured.Object {
	/*mentor:stub
	// TODO(6): write through a mutable typed die of the template's spec.
	return nil
	*/
	return d.DieStamp(func(m *dieunstructured.ObjectMut) {
		spec := dieunstructured.JigAsMut[*diecorev1.PodSpecDieMut](m.Node().Field("spec").Field("template").Field("spec"))
		spec.Containers().At("app").Image().Set(image)
	})
	/*mentor:end*/
}

// Canary returns a new widget beside a widget, named <name>-canary, with 1
// replica, the widget's ports, and its app container running an image, or
// nil when the widget's app runs the image already.
func Canary(d *dieunstructured.Object, image string) *dieunstructured.Object {
	/*mentor:stub
	// TODO(7): make a new widget, copy each port, and set the app's image,
	// with your functions above.
	return nil
	*/
	if AppImage(d) == image {
		return nil
	}
	canary := Widget(d.GetNamespace(), d.GetName()+"-canary", 1)
	ports := d.Node().Field("spec").Field("ports")
	for i := range ports.Len() {
		port := ports.Index(i)
		name, _ := port.Field("name").Get().(string)
		number, _ := port.Field("port").Get().(int64)
		canary = WithPort(canary, name, number)
	}
	return WithAppImage(canary, image)
	/*mentor:end*/
}
