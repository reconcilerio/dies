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

package base_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// metadataValues are values of every field that metav1.Object has methods to
// get and set, by the methods' names.
func metadataValues() map[string]any {
	at := metav1.NewTime(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Local())
	seconds := int64(30)
	return map[string]any{
		"Namespace":                  "apps",
		"Name":                       "web",
		"GenerateName":               "web-",
		"UID":                        types.UID("a-b-c"),
		"ResourceVersion":            "12",
		"Generation":                 int64(3),
		"SelfLink":                   "/self",
		"CreationTimestamp":          at,
		"DeletionTimestamp":          &at,
		"DeletionGracePeriodSeconds": &seconds,
		"Labels":                     map[string]string{"app": "web"},
		"Annotations":                map[string]string{"note": "x"},
		"Finalizers":                 []string{"example.dev/keep"},
		"OwnerReferences":            []metav1.OwnerReference{{APIVersion: "v1", Kind: "Pod", Name: "p", UID: "u"}},
		"ManagedFields":              []metav1.ManagedFieldsEntry{{Manager: "me", Operation: metav1.ManagedFieldsOperationApply, APIVersion: "v1"}},
	}
}

func TestObjectMetadataMethods(t *testing.T) {
	values := metadataValues()
	object := reflect.TypeFor[metav1.Object]()
	if got := object.NumMethod(); got != 2*len(values) {
		t.Errorf("metav1.Object has %d methods, of which %d are tested", got, 2*len(values))
	}
	// zero dies, as a decoder allocates, and dies of blanks
	for name, m := range map[string]metav1.Object{
		"typed":             dieappsv1.DeploymentDieBlank.DieMutable(),
		"typed zero":        &dieappsv1.DeploymentDieMut{},
		"unstructured":      dieunstructured.BlankFor("apps/v1", "Deployment").DieMutable(),
		"unstructured zero": &dieunstructured.ObjectMut{},
	} {
		t.Run(name, func(t *testing.T) {
			// what a Go object of the same metadata has
			want := reflect.ValueOf(metav1.Object(&metav1.ObjectMeta{}))
			got := reflect.ValueOf(m)
			for field, v := range values {
				for _, o := range []reflect.Value{want, got} {
					o.MethodByName("Set" + field).Call([]reflect.Value{reflect.ValueOf(v)})
				}
			}
			for field := range values {
				w := want.MethodByName("Get" + field).Call(nil)[0].Interface()
				if g := got.MethodByName("Get" + field).Call(nil)[0].Interface(); !reflect.DeepEqual(g, w) {
					t.Errorf("Get%s: got %v, want %v", field, g, w)
				}
			}
			if o := m.(metav1.ObjectMetaAccessor).GetObjectMeta(); o != m {
				t.Errorf("GetObjectMeta returned a %T, not the die", o)
			}
		})
	}
}

func TestObjectMetadataMethodsOfImmutable(t *testing.T) {
	for name, d := range map[string]metav1.Object{
		"typed":        dieappsv1.DeploymentDieBlank,
		"unstructured": dieunstructured.BlankFor("apps/v1", "Deployment"),
	} {
		for field, v := range metadataValues() {
			t.Run(name+"/"+field, func(t *testing.T) {
				defer func() {
					if err, _ := recover().(error); !errors.Is(err, die.ErrImmutable) {
						t.Errorf("Set%s: got %v, want a panic with ErrImmutable", field, err)
					}
				}()
				reflect.ValueOf(d).MethodByName("Set" + field).Call([]reflect.Value{reflect.ValueOf(v)})
			})
		}
	}
}
