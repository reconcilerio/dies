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

// Package v1 is the older version of the course's Gizmo kind, which lesson
// 20 converts to and from the hub, [reconciler.io/dies/tutorials/course/gizmo/v2].
package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +die:object:apiVersion=course.dies.reconciler.io/v1,kind=Gizmo
// +kubebuilder:subresource:status

// Gizmo is a round widget of the course.
type Gizmo struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   GizmoSpec   `json:"spec,omitempty"`
	Status GizmoStatus `json:"status,omitempty"`
}

// +die
type GizmoSpec struct {
	// Size is the gizmo's diameter: v2 calls it diameter.
	Size int32 `json:"size,omitempty"`
	// Tags are comma separated, such as "red,round": v2 lists them.
	Tags string `json:"tags,omitempty"`
	// Mode has no place in v2.
	Mode string `json:"mode,omitempty"`
}

// +die
type GizmoStatus struct {
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
