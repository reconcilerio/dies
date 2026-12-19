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

package schemes_test

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die/schemes"
)

// The default composite scheme has the kinds of the die packages imported,
// of each category, without registering them.
func TestDefault(t *testing.T) {
	cs := schemes.Default()
	if cs != schemes.Default() {
		t.Error("the default composite scheme isn't one")
	}
	for _, gvk := range []schema.GroupVersionKind{
		diecorev1.SchemeGroupVersion.WithKind("Pod"),
		dieappsv1.SchemeGroupVersion.WithKind("Deployment"),
	} {
		for _, c := range []schemes.Category{schemes.Types, schemes.Dies, schemes.DieMuts} {
			if _, err := cs.NewFor(gvk, c); err != nil {
				t.Errorf("%s, %s: %v", gvk, c, err)
			}
		}
		if r, ok := cs.Resource(gvk); !ok || !r.Namespaced {
			t.Errorf("%s: resource %+v, %v", gvk, r, ok)
		}
		if _, err := cs.RESTMapper().RESTMapping(gvk.GroupKind(), gvk.Version); err != nil {
			t.Errorf("%s: %v", gvk, err)
		}
	}
	if _, err := schemes.DefaultE(); err != nil {
		t.Error(err)
	}
}

// A builder registered after the default is built is added to it.
func TestRegisterLate(t *testing.T) {
	cs := schemes.Default()
	gvk := schema.GroupVersionKind{Group: "late.example.dev", Version: "v1", Kind: "Late"}
	schemes.Register(schemes.NewBuilder(func(s *runtime.Scheme, c schemes.Category) error {
		s.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})
		return nil
	}))
	if !cs.Recognizes(gvk) {
		t.Error("a builder registered late isn't in the default")
	}
}
