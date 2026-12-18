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

package schemes

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var conflicted = schema.GroupVersionKind{Group: "conflict.example.dev", Version: "v1", Kind: "Thing"}

func registering(obj runtime.Object) Builder {
	return NewBuilder(func(s *runtime.Scheme, _ Category) error {
		s.AddKnownTypeWithName(conflicted, obj)
		return nil
	})
}

// Two packages that register a kind as different types conflict when the
// composite is built, not as they register, and say so.
func TestRegistryConflict(t *testing.T) {
	r := &registry{}
	r.register(registering(&unstructured.Unstructured{}))
	r.register(registering(&metav1.Status{}))
	cs, err := r.composite()
	if err == nil || cs != nil {
		t.Fatalf("composite %v, error %v; want a conflict", cs, err)
	}
	for _, want := range []string{"conflict.example.dev/v1, Kind=Thing", "NewComposite"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q, want it to contain %q", err, want)
		}
	}
	// and again, without building it again
	if _, again := r.composite(); again == nil || again.Error() != err.Error() {
		t.Errorf("error %v, then %v", err, again)
	}
}

// A builder registered after the composite is built that conflicts makes
// the composite an error.
func TestRegistryConflictLate(t *testing.T) {
	r := &registry{}
	r.register(registering(&unstructured.Unstructured{}))
	if _, err := r.composite(); err != nil {
		t.Fatal(err)
	}
	r.register(registering(&metav1.Status{}))
	if _, err := r.composite(); err == nil {
		t.Error("a late conflicting builder isn't an error")
	}
}

// The same type registered by two builders doesn't conflict.
func TestRegistrySameType(t *testing.T) {
	r := &registry{}
	r.register(registering(&unstructured.Unstructured{}))
	r.register(registering(&unstructured.Unstructured{}))
	if cs, err := r.composite(); err != nil || !cs.Recognizes(conflicted) {
		t.Errorf("composite %v, error %v", cs, err)
	}
}
