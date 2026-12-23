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
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diemetav1 "reconciler.io/dies/apis/v2/meta/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/fields"
	"reconciler.io/dies/v2/die/jsonpath"
)

// The leaf handle types that dies and the library declare are the interfaces.
var (
	_ die.Value[string]               = (*fields.StringValue)(nil)
	_ die.ValueMut[string]            = (*fields.StringValueMut)(nil)
	_ die.Optional[int64]             = (*fields.Int64Optional)(nil)
	_ die.OptionalMut[int64]          = (*fields.Int64OptionalMut)(nil)
	_ die.Value[string]               = (*fields.AnyValue[string])(nil)
	_ die.ValueMut[string]            = (*fields.AnyValueMut[string])(nil)
	_ die.Value[corev1.PullPolicy]    = (*diecorev1.PullPolicyValue)(nil)
	_ die.ValueMut[corev1.PullPolicy] = (*diecorev1.PullPolicyValueMut)(nil)
	_ die.Optional[metav1.Time]       = (*diemetav1.TimeOptional)(nil)
	_ die.OptionalMut[metav1.Time]    = (*diemetav1.TimeOptionalMut)(nil)
)

func valueOf[V any](v die.Value[V]) V { return v.Get() }

func setDefault[V any](v die.ValueMut[V], value V) {
	if !v.Has() {
		v.Set(value)
	}
}

func orElse[V any](o die.Optional[V], value V) V {
	if v, ok := o.Lookup(); ok {
		return v
	}
	return value
}

// Generic code takes any package's leaf handles, by the interfaces.
func TestGenericCodeTakesLeaves(t *testing.T) {
	pod := diecorev1.PodSpecBlank.DieMutable()
	app := pod.Containers().At("app")
	setDefault(app.Image(), "app:1")
	setDefault(app.Image(), "app:2")
	setDefault(app.ImagePullPolicy(), corev1.PullAlways)
	labels := diecorev1.PodBlank.DieMutable().Metadata().Labels()
	setDefault(labels.Entry("zone"), "a")
	if got := valueOf(app.DieReadOnly().Image()); got != "app:1" {
		t.Errorf("image %q", got)
	}
	if got := valueOf(app.ImagePullPolicy()); got != corev1.PullAlways {
		t.Errorf("pull policy %q", got)
	}
	if got := labels.At("zone"); got != "a" {
		t.Errorf("zone %q", got)
	}
	if got := orElse(app.SecurityContext().RunAsUser(), 7); got != 7 {
		t.Errorf("absent user %d", got)
	}
	app.SecurityContext().RunAsUser().Set(0)
	if got := orElse(app.SecurityContext().RunAsUser(), 7); got != 0 {
		t.Errorf("user %d", got)
	}
}

// A handle JSONPath finds writes the field an accessor's handle reads, and can
// be observed.
func TestAnyValueOfAField(t *testing.T) {
	pod := diecorev1.PodSpecBlank.DieMutable()
	pod.Containers().At("app").Image().Set("app:1")
	image := func(d *diecorev1.PodSpecDieMut) *fields.AnyValueMut[string] {
		return jsonpath.MustFindValuesMut[string](d, "{.containers[0].image}")[0]
	}
	var from, to string
	die.ObserveAt(pod, image(pod), func(_ *fields.AnyValueMut[string], c die.Change[*fields.AnyValue[string]]) {
		from, to = c.Before.Get(), c.After.Get()
	})
	image(pod).Set("app:2")
	if got := pod.Containers().At("app").Image().Get(); got != "app:2" || from != "app:1" || to != "app:2" {
		t.Errorf("image %q, observed from %q to %q", got, from, to)
	}
}
