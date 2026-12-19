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

// Package kitchen is a library of Go types without dies, as another team's
// package would be, for lesson 17 to make dies of.
package kitchen

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// SchemeGroupVersion is the kitchen's group and version.
var SchemeGroupVersion = schema.GroupVersion{Group: "kitchen.example.dev", Version: "v1"}

// Oven bakes at a temperature, on racks.
type Oven struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec OvenSpec `json:"spec,omitempty"`
}

// OvenSpec is an oven's settings.
type OvenSpec struct {
	// Temperature in Celsius.
	Temperature int32 `json:"temperature,omitempty"`
	// Racks, each at a level, which tells them apart: the library doesn't
	// say so with a marker.
	Racks []Rack `json:"racks,omitempty"`
}

// Rack is a level of an oven, and what's on it.
type Rack struct {
	Level int32  `json:"level"`
	Dish  string `json:"dish,omitempty"`
}
