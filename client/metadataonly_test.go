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

package client_test

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diemetav1 "reconciler.io/dies/apis/v2/meta/v1"
	"reconciler.io/dies/client/v2"
)

// An object of metadata only is a PartialObjectMetadata, or its die, blank or
// nil, immutable or mutable.
func TestIsMetadataOnly(t *testing.T) {
	for name, tt := range map[string]struct {
		obj  any
		want bool
	}{
		"a PartialObjectMetadata": {&metav1.PartialObjectMetadata{}, true},
		"its die":                 {diemetav1.PartialObjectMetadataDieBlank, true},
		"its mutable die":         {diemetav1.PartialObjectMetadataDieBlank.DieMutable(), true},
		"its nil die":             {(*diemetav1.PartialObjectMetadataDie)(nil), true},
		"its nil mutable die":     {(*diemetav1.PartialObjectMetadataDieMut)(nil), true},
		"another type's die":      {diecorev1.PodDieBlank, false},
		"another type's nil die":  {(*diecorev1.PodDie)(nil), false},
		"another type":            {&metav1.ObjectMeta{}, false},
		"nil":                     {nil, false},
	} {
		if got := client.IsMetadataOnly(tt.obj); got != tt.want {
			t.Errorf("%s: %t, want %t", name, got, tt.want)
		}
	}
}
