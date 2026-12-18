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

package fake

import (
	"errors"
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/managedfields"
	"sigs.k8s.io/structured-merge-diff/v7/typed"
)

// The field manager converts the objects it's given to its hub version, the
// object's own here, and makes new objects of a kind, by a scheme. A scheme
// can't do either for unstructured objects of more than one kind: it finds
// an unstructured object's kind by its Go type, which every kind shares.
// These do it for unstructured objects, whose kind is their own.

// unstructuredConverter converts unstructured objects, keeping their kind,
// to another version by the conversion of their kind, if it has one.
type unstructuredConverter struct{ t *managedTracker }

var _ runtime.ObjectConvertor = unstructuredConverter{}

func (unstructuredConverter) Convert(in, out, _ any) error {
	src, ok := in.(runtime.Unstructured)
	dst, ok2 := out.(runtime.Unstructured)
	if !ok || !ok2 {
		return fmt.Errorf("fake: converting %T to %T: only unstructured objects are held", in, out)
	}
	dst.SetUnstructuredContent(runtime.DeepCopyJSON(src.UnstructuredContent()))
	return nil
}

func (c unstructuredConverter) ConvertToVersion(in runtime.Object, gv runtime.GroupVersioner) (runtime.Object, error) {
	u, ok := in.(runtime.Unstructured)
	if !ok {
		return nil, fmt.Errorf("fake: converting %T: only unstructured objects are held", in)
	}
	gvk := in.GetObjectKind().GroupVersionKind()
	target, ok := gv.KindForGroupVersionKinds([]schema.GroupVersionKind{gvk})
	if ok && target != gvk && target.GroupKind() == gvk.GroupKind() && c.t != nil {
		if conv, _, ok := c.t.converterOf(gvk); ok {
			uu, isU := in.(*unstructured.Unstructured)
			if !isU {
				uu = &unstructured.Unstructured{Object: u.UnstructuredContent()}
			}
			return conv(uu, target.GroupVersion())
		}
	}
	if !ok || target != gvk {
		return nil, fmt.Errorf("fake: converting %s to %v: objects are held only as their own version", gvk, gv)
	}
	out := u.NewEmptyInstance()
	out.SetUnstructuredContent(runtime.DeepCopyJSON(u.UnstructuredContent()))
	return out, nil
}

func (unstructuredConverter) ConvertFieldLabel(_ schema.GroupVersionKind, label, value string) (string, string, error) {
	return label, value, nil
}

// unstructuredCreater makes new unstructured objects of a kind.
type unstructuredCreater struct{}

func (unstructuredCreater) New(gvk schema.GroupVersionKind) (runtime.Object, error) {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(gvk)
	return u, nil
}

// defaulter doesn't default: a fake doesn't.
type defaulter struct{}

func (defaulter) Default(runtime.Object) {}

// typeConverter converts objects to and from their structured types for the
// field manager: by the first converter that converts them, such as the
// schemas of the built-in kinds, and then the schema deduced from the
// object, as of a custom resource without one.
type typeConverter []managedfields.TypeConverter

func (c typeConverter) ObjectToTyped(obj runtime.Object, opts ...typed.ValidationOptions) (*typed.TypedValue, error) {
	var errs []error
	for _, tc := range c {
		tv, err := tc.ObjectToTyped(obj, opts...)
		if err == nil {
			return tv, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

func (c typeConverter) TypedToObject(tv *typed.TypedValue) (runtime.Object, error) {
	var errs []error
	for _, tc := range c {
		obj, err := tc.TypedToObject(tv)
		if err == nil {
			return obj, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

// optional returns the options of a request, which are at most one.
func optional[T any](opts []T) T {
	var o T
	if len(opts) > 0 {
		o = opts[0]
	}
	return o
}
