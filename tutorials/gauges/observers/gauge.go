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
	"strings"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/fields"
)

// input is the Deployment input.yaml holds, embedded.
//
//go:embed input.yaml
var input []byte

// Gauge makes a Deployment of input.yaml, from a blank, and changes it. Each
// statement is a step, an observer's too: move the slider to see which
// observers each calls, and what they write. Change it, and run it again.
func Gauge() {
	// a blank is an immutable die, of the kind's empty value: nothing
	// changes it, so it's safe to share
	blank := dieappsv1.DeploymentBlank

	// a mutable copy of it, fed input.yaml: the value fed is the base,
	// without intent. Watch blank: it never changes
	m := blank.DieMutable()
	if err := die.FeedYAML(m, input); err != nil {
		panic(err)
	}

	// pause while scaled to zero: an observer of the whole spec
	die.ObserveMut(m.Spec(), func(spec *dieappsv1.DeploymentSpecDieMut, c die.Change[*dieappsv1.DeploymentSpecDie]) {
		zero := spec.Replicas().Has() && spec.Replicas().Get() == 0
		if spec.Paused().Get() != zero {
			spec.Paused().Set(zero)
		}
	})

	// label the pods with the app's image tag: an observer of one location,
	// which writes within the spec, and so calls the spec's observer
	die.ObserveAt(m, func(m *dieappsv1.DeploymentDieMut) fields.ValueMut[string] {
		return m.Spec().Template().Spec().Containers().At("app").Image()
	}, func(image fields.ValueMut[string], c die.Change[fields.Value[string]]) {
		_, tag, _ := strings.Cut(image.Get(), ":")
		m := image.DieRoot().(*dieappsv1.DeploymentDieMut)
		m.Spec().Template().Metadata().Labels().Set("version", tag)
	})

	m.Metadata().Labels().Set("hello", "world")

	// the spec's observer pauses it, and is called again for its own
	// write, until the spec settles: twice
	m.Spec().Replicas().Set(0)


	m.Metadata().Labels().Set("greeter", "hello")

	// the image is within the spec, so both observers are called; the
	// image's labels the pods, and its write calls the spec's again, which
	// writes nothing: observers cascade
	m.Spec().Template().Spec().Containers().At("app").Image().Set("nginx:1.28")

	// observed by neither: nothing is called
	m.Metadata().Labels().Set("tier", "web")

	// an atomic stamp's writes are one change, made as it returns: the
	// spec's observer never sees the 2, only 0 to 4, and unpauses it
	if _, err := die.StampMutAtomic(m, func(m *dieappsv1.DeploymentDieMut) error {
		m.Spec().Replicas().Set(2)
		m.Spec().Replicas().Set(4)
		return nil
	}); err != nil {
		panic(err)
	}
}
