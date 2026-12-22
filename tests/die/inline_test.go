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

package die_test

import (
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A struct another inlines, as a volume inlines its source, is a die at the
// other's location, of its fields: written as a whole, only they change.
func TestInlinedStruct(t *testing.T) {
	vol := diecorev1.VolumeBlank.DieStamp(func(m *diecorev1.VolumeDieMut) {
		m.Name().Set("data")
		m.Secret().SecretName().Set("creds")
	})
	src := vol.VolumeSource()
	if !die.Has(src) || src.Secret().SecretName().Get() != "creds" {
		t.Errorf("source %v", src.DieRelease())
	}
	if got := src.DieRelease(); got.Secret == nil || got.Secret.SecretName != "creds" || got.EmptyDir != nil {
		t.Errorf("released %+v", got)
	}
	if path := src.DiePath().String(); path != vol.DiePath().String() {
		t.Errorf("path %q, want the volume's %q", path, vol.DiePath().String())
	}
	b, err := json.Marshal(src)
	dietesting.NoError(t, err)
	if string(b) != `{"secret":{"secretName":"creds"}}` {
		t.Errorf("JSON %s", b)
	}
	if die.Has(diecorev1.VolumeBlank.VolumeSource()) {
		t.Error("a blank volume has a source")
	}

	// a write within is the volume's
	changed := vol.DieStamp(func(m *diecorev1.VolumeDieMut) {
		m.VolumeSource().Secret().Optional().Set(true)
	})
	if !changed.Secret().Optional().Get() || !strings.Contains(die.Intent(changed), ".secret.optional") {
		t.Errorf("intent %s", die.Intent(changed))
	}

	// a feed of it whole replaces its fields, not the volume's own
	fed := vol.DieStamp(func(m *diecorev1.VolumeDieMut) {
		dietesting.NoError(t, die.Feed(m.VolumeSource(), &corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}))
	})
	if r := fed.DieRelease(); r.Name != "data" || r.Secret != nil || r.EmptyDir == nil {
		t.Errorf("fed %+v", r)
	}
	// a clear clears them
	cleared := vol.DieStamp(func(m *diecorev1.VolumeDieMut) {
		die.Clear(m.VolumeSource())
	})
	if r := cleared.DieRelease(); r.Name != "data" || r.Secret != nil {
		t.Errorf("cleared %+v", r)
	}
	// a replace from another volume's source records what differs
	other := diecorev1.VolumeBlank.DieStamp(func(m *diecorev1.VolumeDieMut) {
		m.Name().Set("other")
		m.ConfigMap().Name().Set("settings")
	})
	replaced := vol.DieStamp(func(m *diecorev1.VolumeDieMut) {
		die.Replace(m.VolumeSource(), other.VolumeSource())
	})
	if r := replaced.DieRelease(); r.Name != "data" || r.Secret != nil || r.ConfigMap == nil || r.ConfigMap.Name != "settings" {
		t.Errorf("replaced %+v", r)
	}
	// and a stamp of it, of the source's value
	stamped := vol.DieStamp(func(m *diecorev1.VolumeDieMut) {
		die.StampValue(m.VolumeSource(), func(s *corev1.VolumeSource) {
			s.Secret.SecretName = "rotated"
		})
	})
	if r := stamped.DieRelease(); r.Name != "data" || r.Secret.SecretName != "rotated" {
		t.Errorf("stamped %+v", r)
	}
	// the probe's handler, as another inlined struct
	probe := diecorev1.ProbeBlank.DieStamp(func(m *diecorev1.ProbeDieMut) {
		m.PeriodSeconds().Set(10)
		m.ProbeHandler().HTTPGet().Path().Set("/healthz")
	})
	if probe.HTTPGet().Path().Get() != "/healthz" || probe.PeriodSeconds().Get() != 10 {
		t.Errorf("probe %+v", probe.DieRelease())
	}
}
