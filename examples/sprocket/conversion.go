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

package sprocket

import (
	"strings"

	sprocketv1 "reconciler.io/dies/examples/sprocket/v1"
	sprocketv2 "reconciler.io/dies/examples/sprocket/v2"
	"reconciler.io/dies/v2/die/conversion"
	"reconciler.io/dies/v2/die/jigs"
)

// ImageReference presents an image as one reference, repository:tag, as v1
// has it. A reference with nothing after its colon, "app:", is a repository
// of that name, so that it round trips.
var ImageReference = jigs.Transform[sprocketv2.SprocketImage, string]{
	To: func(i sprocketv2.SprocketImage) string {
		if i.Tag == "" {
			return i.Repository
		}
		return i.Repository + ":" + i.Tag
	},
	From: func(ref string, _ sprocketv2.SprocketImage) sprocketv2.SprocketImage {
		// a colon before the last slash is a registry's port
		if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") && i < len(ref)-1 {
			return sprocketv2.SprocketImage{Repository: ref[:i], Tag: ref[i+1:]}
		}
		return sprocketv2.SprocketImage{Repository: ref}
	},
}

// GearJig presents a v2 gear as a v1 gear, of the fields both have: v1's
// ratio and v2's material are stashed, by the gears' names.
var GearJig = jigs.NewJig(sprocketv1.GearDieBlank).
	MustClamp(sprocketv2.GearDieBlank,
		jigs.Bind(sprocketv1.GearDieBlank.Name(), sprocketv2.GearDieBlank.Name()),
		jigs.Bind(sprocketv1.GearDieBlank.Teeth(), sprocketv2.GearDieBlank.Teeth()),
	)

// Conversion converts a Sprocket between v1 and v2, the hub. v1's lubricant
// has no place in v2, nor v2's paused in v1: each is stashed in the other,
// as are the fields of the gears of one version that the other's haven't:
// v1's ratio and v2's material, by the gears' names.
var Conversion = conversion.New(sprocketv2.SprocketDieBlank).
	AddSpoke(sprocketv1.SprocketDieBlank,
		jigs.Bind(sprocketv1.SprocketDieBlank.Spec().Size(), sprocketv2.SprocketDieBlank.Spec().Teeth()),
		jigs.BindVia(sprocketv1.SprocketDieBlank.Spec().Image(), sprocketv2.SprocketDieBlank.Spec().Image(), ImageReference),
		jigs.BindAll(sprocketv1.SprocketDieBlank.Spec().Gears(), jigs.EachVia(sprocketv2.SprocketDieBlank.Spec().Gears(), GearJig)),
		jigs.Bind(sprocketv1.SprocketDieBlank.Status().ObservedGeneration(), sprocketv2.SprocketDieBlank.Status().ObservedGeneration()),
	)
