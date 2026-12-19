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

package client

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/reference"

	"reconciler.io/dies/v2/die/schemes"
)

// GetReference returns a reference to an object, of its kind by a scheme,
// a composite scheme's of the object's category, as client-go's
// reference.GetReference makes it, such as of an event's involved object.
func GetReference(scheme schemes.Scheme, obj runtime.Object) (*corev1.ObjectReference, error) {
	s, err := schemes.SchemeFor(scheme, obj)
	if err != nil {
		return nil, err
	}
	return reference.GetReference(s, obj)
}
