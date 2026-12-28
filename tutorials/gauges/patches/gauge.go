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
package main

import (
	_ "embed"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// input is the Deployment input.yaml holds, embedded.
//
//go:embed input.yaml
var input []byte

// Gauge makes a Deployment of input.yaml, from a blank, and changes it. Each
// statement is a step: move the slider to see what it did to the die, in
// each form the die releases as. Change it, and run it again.
func Gauge() {
	// a blank is an immutable die, of the kind's empty value: nothing
	// changes it, so it's safe to share
	blank := dieappsv1.DeploymentDieBlank

	// a mutable copy of it, fed input.yaml: the value fed is the base,
	// without intent. Watch blank: it never changes
	m := blank.DieMutable()
	if err := die.FeedYAML(m, input); err != nil {
		panic(err)
	}

	// the value it has already: what does each patch send?
	m.Spec().Replicas().Set(3)

	m.Spec().Replicas().Set(5)

	// a removal: a merge patch sends null, an apply leaves it out
	m.Metadata().Labels().Remove("canary")

	// one element of a list map: compare the merge patch, the strategic
	// merge patch and the apply
	m.Spec().Template().Spec().Containers().At("app").Image().Set("nginx:1.28")

	// the status: choose the status scope to see it apart
	m.Status().ObservedGeneration().Set(4)
}
