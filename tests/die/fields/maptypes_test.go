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
package fields_test

import (
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/fields"
)

// The map handle types that dies and the library declare are the interfaces.
var (
	_ die.Map[string, string]                            = (*fields.StringMap)(nil)
	_ die.MapMut[string, string]                         = (*fields.StringMapMut)(nil)
	_ die.Map[corev1.ResourceName, resource.Quantity]    = (*diecorev1.QuantityMapByResourceName)(nil)
	_ die.MapMut[corev1.ResourceName, resource.Quantity] = (*diecorev1.QuantityMapByResourceNameMut)(nil)
)

// merge is generic code that takes any package's maps.
func merge[K ~string, V any](to die.MapMut[K, V], from die.Map[K, V]) {
	for k, v := range from.All() {
		if !to.Has(k) {
			to.Set(k, v)
		}
	}
}

func TestGenericCodeTakesMaps(t *testing.T) {
	from := diecorev1.PodBlank.DieStamp(func(d *diecorev1.PodDieMut) {
		d.Metadata().Labels().Set("app", "a")
		d.Metadata().Labels().Set("tier", "web")
		d.Spec().Containers().At("app").Resources().Limits().Set(corev1.ResourceMemory, resource.MustParse("1Gi"))
		d.Spec().Containers().At("app").Resources().Limits().Set(corev1.ResourceCPU, resource.MustParse("1"))
	})
	to := diecorev1.PodBlank.DieMutable()
	to.Metadata().Labels().Set("app", "b")
	merge(to.Metadata().Labels(), from.Metadata().Labels())
	if got := to.Metadata().Labels().Get(); !reflect.DeepEqual(got, map[string]string{"app": "b", "tier": "web"}) {
		t.Errorf("labels %v", got)
	}
	limits := to.Spec().Containers().At("app").Resources().Limits()
	if got := limits.Get(); got != nil {
		t.Errorf("absent limits %v, want nil", got)
	}
	merge(limits, from.Spec().Containers().At("app").Resources().Limits())
	if got := limits.Keys(); !reflect.DeepEqual(got, []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory}) {
		t.Errorf("limits' keys %v", got)
	}
	if got := corev1.ResourceList(limits.Get()); got.Cpu().String() != "1" {
		t.Errorf("limits %v", got)
	}
}

// A map's entry in generic code is at the location its declared Entry is.
func TestEntryOf(t *testing.T) {
	labels := diecorev1.PodBlank.DieMutable().Metadata().Labels()
	fields.EntryMutOf(labels, "app").Set("a")
	if got := labels.Entry("app").Get(); got != "a" {
		t.Errorf("entry %q", got)
	}
	entry := fields.EntryOf(labels.DieReadOnly(), "app")
	if got, want := entry.DiePath().String(), labels.Entry("app").DiePath().String(); got != want || entry.Get() != "a" {
		t.Errorf("entry %q at %s, want a at %s", entry.Get(), got, want)
	}
	fields.EntryMutOf(labels, "app").Clear()
	if labels.Has("app") || entry.Has() {
		t.Error("the entry wasn't removed")
	}
}
