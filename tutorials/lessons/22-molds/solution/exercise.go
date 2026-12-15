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

package molds

import (
	"os"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"reconciler.io/dies/v2/die"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// WidgetKind is the kind of the widgets the molds give a shape.
var WidgetKind = schema.GroupVersionKind{Group: "example.dev", Version: "v1", Kind: "Widget"}

// Load returns the molds of an OpenAPI v3 document of example.dev/v1, saved
// in a file, as a server publishes it.
func Load(file string) (*dieunstructured.Molds, error) {
	/*tutor:stub
	// TODO(1): read the file, and make molds of it, as static specs.
	return nil, nil
	*/
	doc, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return dieunstructured.NewMolds(dieunstructured.StaticSpecs{WidgetKind.GroupVersion(): doc}), nil
	/*tutor:end*/
}

// Blank returns a widget's blank, in its mold.
func Blank(molds *dieunstructured.Molds) (*dieunstructured.Object, error) {
	/*tutor:stub
	// TODO(2): a blank of WidgetKind.
	return nil, nil
	*/
	return molds.Blank(WidgetKind)
	/*tutor:end*/
}

// Shape returns a widget read without its mold, such as from a file, in its
// mold.
func Shape(molds *dieunstructured.Molds, d *dieunstructured.Object) (*dieunstructured.Object, error) {
	/*tutor:stub
	// TODO(3): cast the die.
	return nil, nil
	*/
	return molds.Cast(d)
	/*tutor:end*/
}

// Reweigh returns a server-side apply of a change to the weight of one of
// a widget's hosts, which the server keeps as one atomic list.
func Reweigh(molds *dieunstructured.Molds, d *dieunstructured.Object, host string, weight int64) ([]byte, error) {
	/*tutor:stub
	// TODO(4): shape the widget, with your function above, set the host's
	// weight, and release an apply patch.
	return nil, nil
	*/
	shaped, err := Shape(molds, d)
	if err != nil {
		return nil, err
	}
	update, err := shaped.DieStampE(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("spec").Field("hosts").Item("name", host).Field("weight").Set(weight)
	})
	if err != nil {
		return nil, err
	}
	return die.ReleaseApplyPatch(update)
	/*tutor:end*/
}
