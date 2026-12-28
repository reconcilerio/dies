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
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func podOf(t *testing.T, spec string) *diecorev1.PodDieMut {
	t.Helper()
	d := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(`{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": `+spec+`}`)))
	return d
}

func specOf(t *testing.T, d *diecorev1.PodDieMut, want string) {
	t.Helper()
	b, err := die.ReleaseJSON(d.Spec())
	dietesting.NoError(t, err)
	sameJSON(t, b, want)
}

const fullContainer = `{"containers": [{"name": "app", "image": "app:1", "imagePullPolicy": "Always", "tty": true, "env": [{"name": "A", "value": "1"}]}]}`

// A field that a value given whole doesn't have is cleared, of one Go holds by
// value too: its JSON doesn't have it, and an empty string may not be valid.
func TestGivenValueClearsFieldsItDoesNotHave(t *testing.T) {
	given := corev1.Container{Name: "app", Image: "app:2", Env: []corev1.EnvVar{{Name: "A"}}}
	for name, write := range map[string]func(l *diecorev1.ContainerDieListMapMut){
		"Set": func(l *diecorev1.ContainerDieListMapMut) { l.SetValue(given) },
		"Replace of the list": func(l *diecorev1.ContainerDieListMapMut) {
			l.Replace(diecorev1.PodSpecDieBlank.DieStamp(func(s *diecorev1.PodSpecDieMut) { s.Containers().SetValue(given) }).Containers())
		},
		"Replace of the element": func(l *diecorev1.ContainerDieListMapMut) {
			die.Replace(l.At("app"), diecorev1.ContainerDieBlank.DieStamp(func(c *diecorev1.ContainerDieMut) { die.Feed(c, &given) }))
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := podOf(t, fullContainer)
			write(d.Spec().Containers())
			specOf(t, d, `{"containers": [{"name": "app", "image": "app:2", "env": [{"name": "A"}]}]}`)
			if c := d.Spec().Containers().At("app"); c.ImagePullPolicy().Has() || c.TTY().Has() {
				t.Error("a field that isn't given is present")
			}

			apply, err := die.ReleaseApplyPatch(d)
			dietesting.NoError(t, err)
			sameJSON(t, apply, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [
				{"name": "app", "image": "app:2", "imagePullPolicy": null, "tty": null, "env": [{"name": "A", "value": null}]}]}}`)
			merge, err := die.ReleaseMergePatch(d)
			dietesting.NoError(t, err)
			sameJSON(t, merge, `{"spec": {"containers": [{"name": "app", "image": "app:2", "env": [{"name": "A"}]}]}}`)
			strategic, err := die.ReleaseStrategicMergePatch(d)
			dietesting.NoError(t, err)
			var p struct {
				Spec struct{ Containers []map[string]any }
			}
			dietesting.NoError(t, json.Unmarshal(strategic, &p))
			for _, k := range []string{"imagePullPolicy", "tty"} {
				if v, ok := p.Spec.Containers[0][k]; !ok || v != nil {
					t.Errorf("a strategic merge patch doesn't remove %s: %s", k, strategic)
				}
			}
		})
	}
}

// An atomic list's elements have only what they're given, too.
func TestGivenElementsHaveOnlyTheirFields(t *testing.T) {
	d := podOf(t, `{"tolerations": [{"key": "a", "operator": "Exists", "effect": "NoSchedule"}, {"key": "b", "effect": ""}]}`)
	d.Spec().Tolerations().SetValue(corev1.Toleration{Key: "a", Operator: corev1.TolerationOpExists}, corev1.Toleration{Key: "b"})
	// the second is as it was
	specOf(t, d, `{"tolerations": [{"key": "a", "operator": "Exists"}, {"key": "b", "effect": ""}]}`)
}

// A zero value that a die was given, or was decoded with, is one it has, so a
// replacement copies it.
func TestReplaceKeepsExplicitZeros(t *testing.T) {
	for name, src := range map[string]*diecorev1.PodDie{
		"set": diecorev1.PodDieBlank.DieStamp(func(d *diecorev1.PodDieMut) {
			c := d.Spec().Containers().At("app")
			c.Image().Set("app:1")
			c.TTY().Set(false)
		}),
		"decoded": die.Immutable(podOf(t, `{"containers": [{"name": "app", "image": "app:1", "tty": false}]}`)),
	} {
		t.Run(name, func(t *testing.T) {
			from := src.Spec().Containers()
			for name, write := range map[string]func(l *diecorev1.ContainerDieListMapMut){
				"list":    func(l *diecorev1.ContainerDieListMapMut) { l.Replace(from) },
				"element": func(l *diecorev1.ContainerDieListMapMut) { die.Replace(l.At("app"), from.At("app")) },
			} {
				d := podOf(t, fullContainer)
				write(d.Spec().Containers())
				t.Log(name)
				specOf(t, d, `{"containers": [{"name": "app", "image": "app:1", "tty": false}]}`)
			}
			d := podOf(t, fullContainer)
			d.Spec().Containers().At("app").TTY().Replace(from.At("app").TTY())
			d.Spec().Containers().At("app").ImagePullPolicy().Replace(from.At("app").ImagePullPolicy())
			d.Spec().Containers().At("app").Env().Clear()
			specOf(t, d, `{"containers": [{"name": "app", "image": "app:1", "tty": false}]}`)
		})
	}
}

// The zero value that code assigns to a field is what it sets it to.
func TestStampValueSetsZeros(t *testing.T) {
	d := podOf(t, fullContainer)
	die.StampValue(d, func(p *corev1.Pod) { p.Spec.Containers[0].TTY = false })
	specOf(t, d, `{"containers": [{"name": "app", "image": "app:1", "imagePullPolicy": "Always", "tty": false, "env": [{"name": "A", "value": "1"}]}]}`)
	apply, err := die.ReleaseApplyPatch(d)
	dietesting.NoError(t, err)
	sameJSON(t, apply, `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web"}, "spec": {"containers": [{"name": "app", "tty": false}]}}`)
}

// What a die is rebased onto is a whole value.
func TestRebaseHasOnlyTheNewFields(t *testing.T) {
	d := podOf(t, `{"hostNetwork": true, "priorityClassName": "high", "nodeName": "a"}`)
	dietesting.NoError(t, die.Rebase(d, &corev1.Pod{Spec: corev1.PodSpec{NodeName: "b"}}))
	b, err := die.ReleaseJSON(d.Spec())
	dietesting.NoError(t, err)
	var got map[string]any
	dietesting.NoError(t, json.Unmarshal(b, &got))
	for _, k := range []string{"hostNetwork", "priorityClassName"} {
		if v, ok := got[k]; ok {
			t.Errorf("%s is %v, and the new value doesn't have it", k, v)
		}
	}
}
