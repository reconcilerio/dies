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

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
)

// The handle types that dies and the library declare are the interfaces.
var (
	_ die.ListMap[corev1.Container, *diecorev1.ContainerDie, string]                                       = (*diecorev1.ContainerDieListMap)(nil)
	_ die.ListMapMut[corev1.Container, *diecorev1.ContainerDieMut, *diecorev1.ContainerDieElemMut, string] = (*diecorev1.ContainerDieListMapMut)(nil)
	_ die.ListMap[corev1.ContainerPort, *diecorev1.ContainerPortDie, diecorev1.ContainerPortDieKey]        = (*diecorev1.ContainerPortDieListMap)(nil)
	_ die.List[corev1.Toleration, *diecorev1.TolerationDie]                                                = (*diecorev1.TolerationDieItems)(nil)
	_ die.ListMut[corev1.Toleration, *diecorev1.TolerationDieMut]                                          = (*diecorev1.TolerationDieItemsMut)(nil)
	_ die.List[string, *die.StringValue]                                                                   = (*die.StringItems)(nil)
	_ die.ListMut[string, *die.StringValueMut]                                                             = (*die.StringItemsMut)(nil)
)

// keysOf and countOf are generic code that takes any package's lists.
func keysOf[C, CD, K any](l die.ListMap[C, CD, K]) (keys []K) {
	for k := range l.All() {
		keys = append(keys, k)
	}
	return keys
}

func countOf[E, ED any](l die.List[E, ED]) (n int) {
	for range l.All() {
		n++
	}
	return n
}

func TestGenericCodeTakesLists(t *testing.T) {
	spec := diecorev1.PodSpecDieBlank.DieStamp(func(d *diecorev1.PodSpecDieMut) {
		d.Containers().SetValue(corev1.Container{Name: "a", Args: []string{"x", "y"}})
		d.Containers().SetValue(corev1.Container{Name: "b"})
		d.Tolerations().AppendValue(corev1.Toleration{Key: "k"})
	})
	if got := keysOf(spec.Containers()); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("containers %v", got)
	}
	if got := keysOf(spec.DieMutable().Containers()); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("mutable containers %v", got)
	}
	if got := countOf(spec.Tolerations()); got != 1 {
		t.Errorf("%d tolerations", got)
	}
	if got := countOf(spec.Containers().At("a").Args()); got != 2 {
		t.Errorf("%d args", got)
	}
}
