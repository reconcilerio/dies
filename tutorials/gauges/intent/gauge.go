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
	"fmt"

	"k8s.io/utils/ptr"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
)

// Gauge makes a Deployment of input.yaml, from a blank, and changes it. Each
// statement is a step: move the slider to see how the die's intent and base
// change, and what each patch of it would send. Change it, and run it again.
func Gauge() {
	// a blank is an immutable die, of the kind's empty value: nothing
	// changes it, so it's safe to share
	blank := dieappsv1.DeploymentBlank

	// an immutable die of input.yaml, read by its path, relative to
	// gauge.go: the blank is unchanged; fed is a new die, as each of an
	// immutable die's changes is
	fed, err := die.FeedYAMLFile(blank, "input.yaml")
	if err != nil {
		panic(err)
	}

	// a mutable copy, to write: the value fed is its base, without intent
	m := fed.DieMutable()

	// writes record intent over the base, the value as it was fed
	m.Spec().Replicas().Set(5)
	m.Metadata().Labels().Set("tier", "web")

	// an immutable copy keeps the intent, and is what's sent: watch it as
	// m changes, and it doesn't
	sent := m.DieImmutable()
	patch, err := die.ReleaseMergePatch(sent)
	if err != nil {
		panic(err)
	}
	fmt.Printf("sent %s\n", patch)

	// the write succeeded: taring makes the value the new base
	die.Tare(m)
	m.Spec().Paused().Set(true)

	// the server's Deployment changed meanwhile, from the value m was
	// tared to: rebasing moves the intent onto it
	latest := die.Base(m).DieRelease()
	latest.Spec.Replicas = ptr.To[int32](8)
	if err := die.Rebase(m, latest); err != nil {
		panic(err)
	}

	// feeding starts over: the value is what's fed, without intent
	if err := die.Feed(m, latest); err != nil {
		panic(err)
	}
}
