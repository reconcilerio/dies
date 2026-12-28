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
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Has of what is within a value written whole says what the die's encoding
// does, whether or not the die was fed a document that didn't have the value.
func TestHasWithinWrittenValues(t *testing.T) {
	const fed = `{"metadata": {"name": "web"}, "spec": {"template": {"spec": {"containers": [
		{"name": "bare"}, {"name": "app", "image": "app:1", "tty": false}]}}}}`
	app := corev1.Container{Name: "set", Image: "i", Args: []string{"x"}}
	pod := func(m *dieappsv1.DeploymentDieMut) *diecorev1.PodSpecDieMut { return m.Spec().Template().Spec() }
	for name, write := range map[string]func(m *dieappsv1.DeploymentDieMut){
		"an element set": func(m *dieappsv1.DeploymentDieMut) { pod(m).Containers().SetValue(app) },
		"an element set, then written within": func(m *dieappsv1.DeploymentDieMut) {
			pod(m).Containers().SetValue(app)
			pod(m).Containers().At("set").WorkingDir().Set("")
			pod(m).Containers().At("set").Image().Clear()
		},
		"an element created by a write": func(m *dieappsv1.DeploymentDieMut) {
			pod(m).Containers().At("set").Image().Set("i")
		},
		"an element that was fed, replaced": func(m *dieappsv1.DeploymentDieMut) {
			pod(m).Containers().SetValue(corev1.Container{Name: "bare", Image: "i"})
			pod(m).Containers().SetValue(corev1.Container{Name: "app", Args: []string{"x"}})
		},
		"an element removed, then written within": func(m *dieappsv1.DeploymentDieMut) {
			pod(m).Containers().Remove("app")
			pod(m).Containers().At("app").WorkingDir().Set("/")
		},
		"an element removed, then set": func(m *dieappsv1.DeploymentDieMut) {
			pod(m).Containers().Remove("app")
			pod(m).Containers().SetValue(corev1.Container{Name: "app", Args: []string{"x"}})
		},
		"a list cleared, then written within": func(m *dieappsv1.DeploymentDieMut) {
			pod(m).Containers().Clear()
			pod(m).Containers().At("app").WorkingDir().Set("/")
		},
		"an element removed, then a field of it cleared": func(m *dieappsv1.DeploymentDieMut) {
			pod(m).Containers().Remove("app")
			pod(m).Containers().At("app").Image().Clear()
		},
		"a parent stamped": func(m *dieappsv1.DeploymentDieMut) {
			die.StampValue(pod(m), func(s *corev1.PodSpec) { s.Containers = append(s.Containers, app) })
		},
		"a parent replaced": func(m *dieappsv1.DeploymentDieMut) {
			src := diecorev1.PodSpecDieBlank.DieMutable()
			src.Containers().SetValue(app)
			die.Replace(pod(m), src)
		},
	} {
		for _, doc := range []string{"", fed} {
			t.Run(fmt.Sprintf("%s/fed=%t", name, doc != ""), func(t *testing.T) {
				m := dieappsv1.DeploymentDieBlank.DieMutable()
				if doc != "" {
					dietesting.NoError(t, die.FeedJSON(m, []byte(doc)))
				}
				var observed []bool
				m.DieObserveAt(pod(m).Containers().AtEach().Image(), func(_ *die.StringValueMut, c die.Change[*die.StringValue]) {
					observed = append(observed, c.After.Has() || c.After.Get() == "")
				})
				write(m)
				if slices.Contains(observed, false) {
					t.Error("a change's After has an image that Has says isn't there")
				}
				checkHas(t, "mutable", m, pod(m).Containers().DieReadOnly())
				d := m.DieImmutable()
				checkHas(t, "immutable", d, d.Spec().Template().Spec().Containers())
			})
		}
	}
}

// checkHas checks Has of fields of each container against d's encoding.
func checkHas(t *testing.T, name string, d die.Die, containers *diecorev1.ContainerDieListMap) {
	t.Helper()
	data, err := die.ReleaseJSON(d)
	dietesting.NoError(t, err)
	var got struct {
		Spec struct {
			Template struct {
				Spec struct{ Containers []map[string]any }
			}
		}
	}
	dietesting.NoError(t, json.Unmarshal(data, &got))
	encoded := got.Spec.Template.Spec.Containers
	if len(encoded) != containers.Len() || len(encoded) == 0 {
		t.Fatalf("%s: %d containers encoded of %d: %s", name, len(encoded), containers.Len(), data)
	}
	for _, e := range encoded {
		c := containers.At(e["name"].(string))
		for field, has := range map[string]bool{
			"name":       c.Name().Has(),
			"image":      c.Image().Has(),
			"args":       c.Args().Has(),
			"tty":        c.TTY().Has(),
			"workingDir": c.WorkingDir().Has(),
			"resources":  die.Has(c.Resources()),
		} {
			if _, want := e[field]; has != want {
				t.Errorf("%s: Has of %s's %s is %t, but its encoding is %v", name, e["name"], field, has, e)
			}
		}
	}
}

// An element written within after it was removed is a new one, with its key and
// nothing that the removed one had.
func TestWriteWithinRemovedElement(t *testing.T) {
	for _, doc := range []string{`{}`, `{"spec": {"containers": [
		{"name": "app", "image": "app:1", "tty": false, "futureField": 1, "securityContext": {"privileged": false},
			"ports": [{"containerPort": 80, "name": "http"}]}]}}`} {
		m := diecorev1.PodDieBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(m, []byte(doc)))
		m.Spec().Containers().Remove("app")
		c := m.Spec().Containers().At("app")
		c.SecurityContext().RunAsNonRoot().Set(true)
		c.Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: 80}).HostPort().Set(8080)
		if got := c.Name().Get(); got != "app" {
			t.Errorf("the element written is named %q", got)
		}
		const want = `{"name":"app","ports":[{"containerPort":80,"hostPort":8080,"protocol":"TCP"}],"securityContext":{"runAsNonRoot":true}}`
		check := func(name string, d die.Die) {
			t.Helper()
			data, err := die.ReleaseJSON(d)
			dietesting.NoError(t, err)
			var got struct {
				Spec struct{ Containers []map[string]any }
			}
			dietesting.NoError(t, json.Unmarshal(data, &got))
			if len(got.Spec.Containers) != 1 {
				t.Fatalf("%s: %s", name, data)
			}
			delete(got.Spec.Containers[0], "resources")
			enc, _ := json.Marshal(got.Spec.Containers[0])
			if string(enc) != want {
				t.Errorf("%s of %s: %s, want %s", name, doc, enc, want)
			}
		}
		check("mutable", m)
		check("immutable", m.DieImmutable())
		patch, err := die.ReleaseApplyPatch(m)
		dietesting.NoError(t, err)
		if !strings.Contains(string(patch), `"name":"app"`) || strings.Contains(string(patch), "app:1") {
			t.Errorf("apply patch of %s: %s", doc, patch)
		}
		intent := fmt.Sprint(die.Intent(m))
		for _, want := range []string{"clear .spec.containers[name=app]", "set .spec.containers[name=app].securityContext.runAsNonRoot = true"} {
			if !strings.Contains(intent, want) {
				t.Errorf("intent doesn't have %q:\n%s", want, intent)
			}
		}
		die.Tare(m)
		check("tared", m)
	}
}

// So is a map or a struct written within after it was cleared.
func TestWriteWithinCleared(t *testing.T) {
	m := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(m, []byte(`{"metadata": {"labels": {"a": "1", "b": "2"}}, "spec": {"securityContext": {"runAsUser": 0, "runAsNonRoot": false}}}`)))
	m.Metadata().Labels().Clear()
	m.Metadata().Labels().Set("b", "3")
	die.Clear(m.Spec().SecurityContext())
	m.Spec().SecurityContext().FSGroup().Set(1)
	if m.Spec().SecurityContext().RunAsUser().Has() || m.Metadata().Labels().Has("a") {
		t.Error("what was cleared is still there")
	}
	data, err := die.ReleaseJSON(m)
	dietesting.NoError(t, err)
	for _, want := range []string{`"labels":{"b":"3"}`, `"securityContext":{"fsGroup":1}`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}
}

// Has is of a map's entry set on a die that was fed other entries.
func TestHasMapEntrySetOnFedDie(t *testing.T) {
	m := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(m, []byte(`{"metadata": {"labels": {"a": "1"}}}`)))
	m.Metadata().Labels().Set("b", "2")
	for _, k := range []string{"a", "b"} {
		if v, ok := m.Metadata().Labels().Lookup(k); !ok || !m.Metadata().Labels().Entry(k).Has() {
			t.Errorf("label %s is %q, present %t", k, v, ok)
		}
	}
}

// The intent of a map's replacement is in the order of its keys, not in that
// of Go's maps.
func TestReplaceMapIntentOrder(t *testing.T) {
	labels := func(value string, keys ...string) *diecorev1.PodDieMut {
		m := diecorev1.PodDieBlank.DieMutable()
		for _, k := range keys {
			m.Metadata().Labels().Set(k, value)
		}
		return m
	}
	want := ""
	for i := range 200 {
		m := labels("x", "d", "b", "a", "c", "e")
		die.Tare(m)
		m.Metadata().Labels().Replace(labels("y", "h", "g", "e", "f").Metadata().Labels())
		got := fmt.Sprint(die.Intent(m))
		if i == 0 {
			want = got
		}
		if got != want {
			t.Fatalf("intent varies:\n%s\nand:\n%s", want, got)
		}
	}
	t.Log(want)
}

// A list map or a map that code makes empty is there, and empty, whether it had
// elements or was absent, as an atomic list or map is.
func TestStampValueToEmpty(t *testing.T) {
	for name, tt := range map[string]struct{ base, value, patch string }{
		"absent": {
			base:  `{"metadata": {"name": "web"}, "spec": {}}`,
			value: `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web", "labels": {}}, "spec": {"containers": [], "tolerations": [], "volumes": [], "nodeSelector": {}}}`,
			patch: `{"metadata": {"labels": {}}, "spec": {"containers": [], "tolerations": [], "volumes": [], "nodeSelector": {}}}`,
		},
		"with elements": {
			base:  `{"metadata": {"name": "web", "labels": {"a": "1"}}, "spec": {"containers": [{"name": "app"}], "tolerations": [{"key": "a"}], "volumes": [{"name": "v"}], "nodeSelector": {"a": "1"}}}`,
			value: `{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "web", "labels": {}}, "spec": {"containers": [], "tolerations": [], "volumes": [], "nodeSelector": {}}}`,
			patch: `{"metadata": {"labels": {"a": null}}, "spec": {"containers": [], "tolerations": [], "volumes": [], "nodeSelector": {"a": null}}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := diecorev1.PodDieBlank.DieMutable()
			dietesting.NoError(t, die.FeedJSON(d, []byte(`{"apiVersion": "v1", "kind": "Pod", `+tt.base[1:])))
			die.StampValue(d, func(p *corev1.Pod) {
				p.Labels = map[string]string{}
				p.Spec.Containers = []corev1.Container{}
				p.Spec.Tolerations = []corev1.Toleration{}
				p.Spec.Volumes = []corev1.Volume{}
				p.Spec.NodeSelector = map[string]string{}
			})
			assertJSON(t, die.MustReleaseJSON(d), nil, tt.value)
			assertJSON(t, die.MustReleaseMergePatch(d), nil, tt.patch)
		})
	}
}
