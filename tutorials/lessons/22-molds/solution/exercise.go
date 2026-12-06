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
	doc, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return dieunstructured.NewMolds(dieunstructured.StaticSpecs{WidgetKind.GroupVersion(): doc}), nil
}

// Blank returns a widget's blank, in its mold.
func Blank(molds *dieunstructured.Molds) (*dieunstructured.Object, error) {
	return molds.Blank(WidgetKind)
}

// Shape returns a widget read without its mold, such as from a file, in its
// mold.
func Shape(molds *dieunstructured.Molds, d *dieunstructured.Object) (*dieunstructured.Object, error) {
	return molds.Cast(d)
}

// Reweigh returns a server-side apply of a change to the weight of one of
// a widget's hosts, which the server keeps as one atomic list.
func Reweigh(molds *dieunstructured.Molds, d *dieunstructured.Object, host string, weight int64) ([]byte, error) {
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
}
