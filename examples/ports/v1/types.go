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

// Package v1 is an example of a type that's listed by several sets of keys. The
// list maps of each are named by their keys, such as PortDieListMapByName, unless a
// +die:listMap marker names them.
package v1

// +die
// +die:listMap:keys={number,protocol},name=Endpoint

// Port is a port of a service. Its Endpoints are found by what they listen on.
type Port struct {
	Name   string `json:"name"`
	Number int32  `json:"number,omitempty"`
	// +default="TCP"
	Protocol string `json:"protocol,omitempty"`
	Zone     string `json:"zone,omitempty"`
}

// +die

// ServiceSpec has a list of ports for each way to find one.
type ServiceSpec struct {
	// Named are the ports by name.
	//
	// +listType=map
	// +listMapKey=name
	Named []Port `json:"named,omitempty"`

	// Numbered are the ports by number.
	//
	// +listType=map
	// +listMapKey=number
	Numbered []Port `json:"numbered,omitempty"`

	// Endpoints are the ports by number and protocol.
	//
	// +listType=map
	// +listMapKey=number
	// +listMapKey=protocol
	Endpoints []Port `json:"endpoints,omitempty"`

	// Zoned are the ports by name and zone.
	//
	// +listType=map
	// +listMapKey=name
	// +listMapKey=zone
	Zoned []Port `json:"zoned,omitempty"`
}
