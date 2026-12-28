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

package conversions

import (
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"reconciler.io/dies/v2/die/conversion"
	"reconciler.io/dies/v2/die/jigs"

	gizmov1 "reconciler.io/dies/tutorials/course/gizmo/v1"
	gizmov2 "reconciler.io/dies/tutorials/course/gizmo/v2"
)

// Tags presents v2's list of tags as v1's one string of them, separated by
// commas: ["red", "round"] is "red,round", and no tags are "".
var Tags = jigs.Transform[[]string, string]{
	To: func(tags []string) string {
		/*mentor:stub
		// TODO(2): join the tags with commas.
		return ""
		*/
		return strings.Join(tags, ",")
		/*mentor:end*/
	},
	From: func(tags string, _ []string) []string {
		/*mentor:stub
		// TODO(2): split the tags at commas: "" is no tags at all, nil.
		return nil
		*/
		if tags == "" {
			return nil
		}
		return strings.Split(tags, ",")
		/*mentor:end*/
	},
}

// Conversion converts a Gizmo between v1 and v2, its hub.
var Conversion = conversion.New(gizmov2.GizmoDieBlank).
	AddSpoke(gizmov1.GizmoDieBlank, bindings...)

// bindings bind each location of v1 to its place in v2, from the blanks.
var bindings = []jigs.Binding{
	/*mentor:stub
	// TODO(1): bind v1's size to v2's diameter.
	// TODO(3): bind v1's tags to v2's, via Tags.
	// TODO(4): bind the status: its observed generation and conditions.
	*/
	jigs.Bind(gizmov1.GizmoDieBlank.Spec().Size(), gizmov2.GizmoDieBlank.Spec().Diameter()),
	jigs.BindVia(gizmov1.GizmoDieBlank.Spec().Tags(), gizmov2.GizmoDieBlank.Spec().Tags(), Tags),
	jigs.Bind(gizmov1.GizmoDieBlank.Status().ObservedGeneration(), gizmov2.GizmoDieBlank.Status().ObservedGeneration()),
	jigs.Bind(gizmov1.GizmoDieBlank.Status().Conditions(), gizmov2.GizmoDieBlank.Status().Conditions()),
	/*mentor:end*/
}

// Convert converts a Gizmo's JSON to a version.
func Convert(gizmo []byte, to schema.GroupVersion) ([]byte, error) {
	/*mentor:stub
	// TODO(5): convert it with Conversion.
	return nil, nil
	*/
	return Conversion.Convert(gizmo, to)
	/*mentor:end*/
}
