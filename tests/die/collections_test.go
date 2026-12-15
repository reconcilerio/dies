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
	"errors"
	"testing"

	"k8s.io/apimachinery/pkg/api/resource"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A map's and a list map's whole value is a copy, of the field's value, which
// a named map's type converts, for its methods.
func TestCollectionValues(t *testing.T) {
	pod, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		app := m.Spec().Containers().At("app")
		return errors.Join(
			app.Image().Set("app:1"),
			app.Resources().Limits().Set(diecorev1.ResourceCPU, resource.MustParse("500m")),
			m.Spec().Containers().At("sidecar").Image().Set("sidecar:1"),
		)
	})
	dietesting.NoError(t, err)
	limits := pod.Spec().Containers().At("app").Resources().Limits()
	l := diecorev1.ResourceList(limits.Get())
	if cpu := l.Cpu(); cpu.MilliValue() != 500 {
		t.Errorf("cpu %v", cpu)
	}
	// a copy: changing it changes nothing of the die
	got := limits.Get()
	got[diecorev1.ResourceCPU] = resource.MustParse("1")
	l = diecorev1.ResourceList(limits.Get())
	if cpu := l.Cpu(); cpu.MilliValue() != 500 {
		t.Errorf("the die's cpu changed to %v", cpu)
	}
	containers := pod.Spec().Containers().Get()
	if len(containers) != 2 || containers[0].Name != "app" || containers[1].Image != "sidecar:1" {
		t.Errorf("containers %v", containers)
	}
	containers[0].Image = "changed"
	if pod.Spec().Containers().At("app").Image().Get() != "app:1" {
		t.Error("the die's container changed")
	}
	// absent, they're nil
	if absent := pod.Spec().Containers().At("sidecar").Resources().Limits().Get(); absent != nil {
		t.Errorf("absent limits %v", absent)
	}
	if absent := pod.Spec().InitContainers().Get(); absent != nil {
		t.Errorf("absent init containers %v", absent)
	}
}
