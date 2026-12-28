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

package v1_test

import (
	"encoding/json"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// An empty object fed through a jig is there in its source: one where the
// source has none, and what the source has otherwise.
func TestFeedEmptyObjectThroughAJig(t *testing.T) {
	for source, want := range map[string]string{
		`{}`:                                  `{"securityContext":{}}`,
		`{"securityContext":{}}`:              `{"securityContext":{}}`,
		`{"securityContext":{"runAsUser":1}}`: `{"securityContext":{"runAsUser":1}}`,
	} {
		d := dieappsv1.DeploymentDieBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(`{"spec":{"template":{"spec":`+source+`}}}`)))
		p, _, err := jigsv1.PodSpecableJig.HoldMut(d)
		dietesting.NoError(t, err, die.FeedApplyConfiguration(p.Template().Spec(), json.RawMessage(`{"securityContext":{}}`)))
		if got := string(die.MustReleaseJSON(d.Spec().Template().Spec())); got != want {
			t.Errorf("fed over %s, the source has %s, want %s", source, got, want)
		}
	}
}
