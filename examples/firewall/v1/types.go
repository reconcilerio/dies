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

// Package v1 is an example of a package that lists another's type by other keys
// than that one does. It has the list maps of those keys, and uses the other
// package's of the rest.
package v1

import (
	portsv1 "reconciler.io/dies/examples/ports/v1"
)

// The ports of a zone are found by it, so their list maps are named for it, not
// for the keys, as they would be.
//
// +die:listMap:keys=zone,name=Zone
type _ = portsv1.Port

// +die

// RuleSpec opens ports.
type RuleSpec struct {
	// Zones are the ports open in each zone, one for each.
	//
	// +listType=map
	// +listMapKey=zone
	Zones []portsv1.Port `json:"zones,omitempty"`

	// Open are the ports open everywhere, by name.
	//
	// +listType=map
	// +listMapKey=name
	Open []portsv1.Port `json:"open,omitempty"`

	// Limited are the ports with a limited rate, by protocol and number.
	//
	// +listType=map
	// +listMapKey=protocol
	// +listMapKey=number
	Limited []portsv1.Port `json:"limited,omitempty"`
}
