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
	"reflect"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// An object die's DieRelease is die.Release, and its value a copy.
func TestObjectDieRelease(t *testing.T) {
	d := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
		d.Metadata().Name().Set("web")
		d.Metadata().Labels().Set("app", "web")
		d.Spec().Replicas().Set(2)
	})
	got := d.DieRelease()
	if want := die.Release(d); !reflect.DeepEqual(got, want) {
		t.Errorf("released %v, want %v", got, want)
	}
	if got := d.DieMutable().DieRelease(); !reflect.DeepEqual(got, die.Release(d)) {
		t.Errorf("mutable released %v", got)
	}
	got.Labels["app"] = "changed"
	*got.Spec.Replicas = 5
	if d.Metadata().Labels().At("app") != "web" || d.Spec().Replicas().Get() != 2 {
		t.Error("the released value is shared with the die")
	}
}

// An object die's DieFeed is die.Feed: it copies the value and discards intent.
func TestObjectDieFeed(t *testing.T) {
	r := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Labels: map[string]string{"app": "web"}}}
	m := dieappsv1.DeploymentBlank.DieMutable()
	m.Spec().Replicas().Set(2)
	dietesting.NoError(t, m.DieFeed(r))
	if got := m.DieRelease(); !reflect.DeepEqual(got, r) {
		t.Errorf("fed %v, want %v", got, r)
	}
	if got := die.Intent(m); got != "" {
		t.Errorf("intent %q, want none", got)
	}
	r.Labels["app"] = "changed"
	if got := m.Metadata().Labels().At("app"); got != "web" {
		t.Errorf("label %q: the die shares the value it was fed", got)
	}

	dietesting.NoError(t, m.DieFeed(nil))
	if got := m.DieRelease(); !reflect.DeepEqual(got, &appsv1.Deployment{}) {
		t.Errorf("fed nil, got %v", got)
	}

	duplicates := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "a"}, {Name: "a"}}}}
	if err := diecorev1.PodBlank.DieMutable().DieFeed(duplicates); err == nil {
		t.Error("fed containers with one name, want an error")
	}
}
