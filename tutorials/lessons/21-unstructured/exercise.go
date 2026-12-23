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
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Widget returns a new example.dev/v1 Widget, a kind without Go types, with
// replicas.
func Widget(namespace, name string, replicas int64) *dieunstructured.Object {
	// TODO(1): stamp a blank for the kind: its namespace, name, and
	// .spec.replicas.
	return nil
}

// Replicas returns a widget's replicas, and whether it has any.
func Replicas(d *dieunstructured.Object) (int64, bool) {
	// TODO(2): read the .spec.replicas node.
	return 0, false
}

// WithPort returns a copy of a widget with a named port, in .spec.ports, a
// list keyed by name.
func WithPort(d *dieunstructured.Object, name string, port int64) *dieunstructured.Object {
	// TODO(3): set the port of the item named name.
	return nil
}

// Rescaled returns a copy of a widget with replicas, or an error when the
// widget's content can't hold them, such as a .spec that isn't an object.
func Rescaled(d *dieunstructured.Object, replicas int64) (*dieunstructured.Object, error) {
	// TODO(4): check .spec.replicas is writable, then set it, in a
	// die.StampE of d.
	return nil, nil
}

// AppImage returns the image of the app container of a widget's pod
// template, at .spec.template.
func AppImage(d *dieunstructured.Object) string {
	// TODO(5): read the template's spec through a typed die of a pod spec.
	return ""
}

// WithAppImage returns a copy of a widget whose app container runs an
// image.
func WithAppImage(d *dieunstructured.Object, image string) *dieunstructured.Object {
	// TODO(6): write through a mutable typed die of the template's spec.
	return nil
}

// Canary returns a new widget beside a widget, named <name>-canary, with 1
// replica, the widget's ports, and its app container running an image, or
// nil when the widget's app runs the image already.
func Canary(d *dieunstructured.Object, image string) *dieunstructured.Object {
	// TODO(7): make a new widget, copy each port, and set the app's image,
	// with your functions above.
	return nil
}
