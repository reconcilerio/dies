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

package base_test

import (
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Feeding nil feeds the zero value: a root discards its intent, and a die
// within another sets it as intent.
func TestFeedNil(t *testing.T) {
	d := dieappsv1.DeploymentBlank.DieMutable()
	d.Metadata().Name().Set("web")
	d.Spec().Replicas().Set(3)

	dietesting.NoError(t, die.Feed(d.Spec(), nil))
	if d.Spec().Replicas().Has() || d.GetName() != "web" {
		t.Errorf("feeding the spec nil left %d replicas, of %q", d.Spec().Replicas().Get(), d.GetName())
	}
	if die.Intent(d) == "" {
		t.Error("feeding a die within another recorded no intent")
	}

	dietesting.NoError(t, die.Feed(d, nil))
	if d.GetName() != "" {
		t.Errorf("feeding the root nil left the name %q", d.GetName())
	}
	if intent := die.Intent(d); intent != "" {
		t.Errorf("feeding a root kept its intent: %s", intent)
	}
}
