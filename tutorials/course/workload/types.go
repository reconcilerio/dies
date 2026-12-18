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

// Package workload is the course's jig type, of lesson 25: anything that runs
// pods, as its metadata and its pod template.
package workload

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Workload is anything that runs pods: its metadata and its pod template,
// wherever its kind keeps them.
//
// +die
type Workload struct {
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Template          corev1.PodTemplateSpec `json:"template"`
}
