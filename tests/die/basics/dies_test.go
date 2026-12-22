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

package basics_test

import (
	"encoding/json"
	"errors"
	. "reconciler.io/dies/apis/v2/apps/v1"
	"reflect"
	"strings"
	"testing"

	"k8s.io/utils/ptr"

	corev1 "reconciler.io/dies/apis/v2/core/v1"
	metav1 "reconciler.io/dies/apis/v2/meta/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// serverDeployment is the state of a deployment as read from the API server.
func serverDeployment() Deployment {
	return Deployment{
		APIVersion: "apps/v1",
		Kind:       "Deployment",
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app",
			Namespace: "default",
			Labels:    map[string]string{"team": "a"},
		},
		Spec: DeploymentSpec{
			Replicas: ptr.To[int32](3),
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{Name: "app", Image: "busybox:1", Env: []corev1.EnvVar{{Name: "A", Value: "1"}}},
						{Name: "sidecar", Image: "proxy"},
					},
					Volumes: []corev1.Volume{
						{Name: "creds", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "s"}}},
					},
				},
			},
		},
	}
}

func assertJSON(t *testing.T, got []byte, err error, want string) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("invalid json %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("invalid expected json %s: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("json mismatch\n got: %s\nwant: %s", got, want)
	}
}

func assertIntent(t *testing.T, got string, want ...string) {
	t.Helper()
	if w := strings.Join(want, "\n"); got != w {
		t.Errorf("intent mismatch\n got:\n%s\nwant:\n%s", got, w)
	}
}

func TestGetChainCreatesOnWrite(t *testing.T) {
	d := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) {
		c := d.Spec().Template().Spec().Containers().At("app")
		// reads have no side effects, and a missing element reads with its key
		if c.Name().Get() != "app" || c.Image().Get() != "" {
			t.Errorf("unexpected read: name=%q image=%q", c.Name().Get(), c.Image().Get())
		}
		if die.Intent(d) != "" {
			t.Errorf("reads recorded intent: %s", die.Intent(d))
		}
		c.Image().Set("busybox")
	})

	want := []corev1.Container{{Name: "app", Image: "busybox"}}
	if got := die.Release(d).Spec.Template.Spec.Containers; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	assertIntent(t, die.Intent(d), `set .spec.template.spec.containers[name=app].image = "busybox"`)
	if got := *die.Release(d.Spec().Template().Spec()); !reflect.DeepEqual(got.Containers, want) {
		t.Errorf("child release got %+v", got)
	}
}

func TestImmutability(t *testing.T) {
	a := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) { d.Metadata().Name().Set("a") })
	b := a.DieStamp(func(d *DeploymentDieMut) {
		d.Metadata().Name().Set("b")
	})
	if DeploymentBlank.Metadata().Name().Get() != "" || a.Metadata().Name().Get() != "a" || b.Metadata().Name().Get() != "b" {
		t.Errorf("names: blank=%q a=%q b=%q", DeploymentBlank.Metadata().Name().Get(), a.Metadata().Name().Get(), b.Metadata().Name().Get())
	}

	// an immutable die has no writes: its mutable copy writes, without
	// reaching it
	c := corev1.ContainerBlank.DieMutable()
	c.Name().Set("app")
	c.Image().Set("busybox")
	if corev1.ContainerBlank.Name().Get() != "" || c.Name().Get() != "app" || c.Image().Get() != "busybox" {
		t.Errorf("unexpected container %+v", *die.Release(c))
	}
	// nor does an immutable copy of it see its later writes
	frozen := die.Immutable(c)
	c.Image().Set("nginx")
	if frozen.Image().Get() != "busybox" {
		t.Errorf("an immutable copy saw a later write: %q", frozen.Image().Get())
	}

	// the zero value of a mutable die is a mutable blank, ready for a decoder
	var z DeploymentDieMut
	z.Metadata().Name().Set("z")
	if z.Metadata().Name().Get() != "z" {
		t.Errorf("zero value die is not mutable")
	}
}

func TestApplyPatchFromBlank(t *testing.T) {
	d := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) {
		d.Metadata().Name().Set("my-app")
		d.Metadata().Namespace().Set("default")
		// explicit zero values, including an omitempty bool
		d.Spec().Replicas().Set(0)
		d.Spec().Paused().Set(false)
		ps := d.Spec().Template().Spec()
		ps.NodeSelector().Clear()
		ps.InitContainers().Empty()
		ps.Containers().At("app").Image().Set("busybox")
	})

	// containers is not omitempty, yet untouched fields never appear as null
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"metadata": {"name": "my-app", "namespace": "default"},
		"spec": {
			"replicas": 0,
			"paused": false,
			"template": {"spec": {
				"nodeSelector": null,
				"initContainers": [],
				"containers": [{"name": "app", "image": "busybox"}]
			}}
		}
	}`)
}

func TestPatchesFromServerState(t *testing.T) {
	stamped := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) { dietesting.NoError(t, die.Feed(d, new(serverDeployment()))) })
	d := stamped.DieStamp(func(d *DeploymentDieMut) {
		d.Spec().Template().Spec().Containers().At("app").Env().At("FOO").Value().Set("bar")
		d.Metadata().Labels().Remove("team")
	})

	// apply only states what was stamped
	got, err := die.ReleaseApplyPatch(d)
	// an apply can't remove a label: null would set it to "", so it's left
	// out, and the server removes it if this manager owned it
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"metadata": {"name": "my-app", "namespace": "default"},
		"spec": {"template": {"spec": {"containers": [
			{"name": "app", "env": [{"name": "FOO", "value": "bar"}]}
		]}}}
	}`)

	// merge patches can only replace lists, so the whole list is sent, each
	// container as fed from Go: its resources, a struct, present, as
	// encoding/json has them
	got, err = die.ReleaseMergePatch(d)
	assertJSON(t, got, err, `{
		"metadata": {"labels": {"team": null}},
		"spec": {"template": {"spec": {"containers": [
			{"name": "app", "image": "busybox:1", "env": [{"name": "A", "value": "1"}, {"name": "FOO", "value": "bar"}], "resources": {}},
			{"name": "sidecar", "image": "proxy", "resources": {}}
		]}}}
	}`)
}

func TestUnionOverInlinedStruct(t *testing.T) {
	stamped := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) { dietesting.NoError(t, die.Feed(d, new(serverDeployment()))) })
	d := stamped.DieStamp(func(d *DeploymentDieMut) {
		v := d.Spec().Template().Spec().Volumes().At("creds")
		if !die.Has(v.Secret()) {
			t.Errorf("expected secret volume")
		}
		v.EmptyDir().Medium().Set("Memory")
		if die.Has(v.Secret()) || !die.Has(v.EmptyDir()) {
			t.Errorf("setting emptyDir did not clear secret")
		}
	})

	// inlined fields are addressed by their wire path, without .volumeSource
	assertIntent(t, die.Intent(d),
		`clear .spec.template.spec.volumes[name=creds].secret`,
		`set .spec.template.spec.volumes[name=creds].emptyDir.medium = "Memory"`,
	)
	want := []corev1.Volume{{Name: "creds", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{Medium: "Memory"}}}}
	if got := die.Release(d).Spec.Template.Spec.Volumes; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"metadata": {"name": "my-app", "namespace": "default"},
		"spec": {"template": {"spec": {"volumes": [
			{"name": "creds", "secret": null, "emptyDir": {"medium": "Memory"}}
		]}}}
	}`)
}

func TestMultiKeyListMap(t *testing.T) {
	c := corev1.ContainerBlank.DieStamp(func(c *corev1.ContainerDieMut) {
		c.Ports().At(corev1.ContainerPortKey{ContainerPort: 80, Protocol: "TCP"}).Name().Set("http")
	})
	want := []corev1.ContainerPort{{Name: "http", ContainerPort: 80, Protocol: "TCP"}}
	if got := die.Release(c).Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	assertIntent(t, die.Intent(c), `set .ports[containerPort=80,protocol=TCP].name = "http"`)
	if keys := c.Ports().Keys(); !reflect.DeepEqual(keys, []corev1.ContainerPortKey{{ContainerPort: 80, Protocol: "TCP"}}) {
		t.Errorf("keys %+v", keys)
	}
}

func TestDefaultedListMapKey(t *testing.T) {
	// as created by a client, before the server defaults the protocol
	c := corev1.ContainerBlank.DieStamp(func(d *corev1.ContainerDieMut) {
		dietesting.NoError(t, die.Feed(d, &corev1.Container{
			Name:  "app",
			Ports: []corev1.ContainerPort{{ContainerPort: 80}},
		}))
	})

	// an unset protocol and the default protocol identify the same element
	for _, k := range []corev1.ContainerPortKey{{ContainerPort: 80}, {ContainerPort: 80, Protocol: "TCP"}} {
		if !c.Ports().Has(k) {
			t.Errorf("port %+v not found", k)
		}
	}
	if c.Ports().Has(corev1.ContainerPortKey{ContainerPort: 80, Protocol: "UDP"}) {
		t.Errorf("UDP port should not match")
	}
	if keys := c.Ports().Keys(); !reflect.DeepEqual(keys, []corev1.ContainerPortKey{{ContainerPort: 80, Protocol: "TCP"}}) {
		t.Errorf("keys %+v", keys)
	}

	c = c.DieStamp(func(c *corev1.ContainerDieMut) {
		// updates the existing element rather than adding a second one
		c.Ports().At(corev1.ContainerPortKey{ContainerPort: 80}).Name().Set("http")
		// a new element gets the default written explicitly
		c.Ports().At(corev1.ContainerPortKey{ContainerPort: 8080}).Name().Set("alt")
	})
	want := []corev1.ContainerPort{
		{Name: "http", ContainerPort: 80},
		{Name: "alt", ContainerPort: 8080, Protocol: "TCP"},
	}
	if got := die.Release(c).Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	assertIntent(t, die.Intent(c),
		`set .ports[containerPort=80,protocol=TCP].name = "http"`,
		`set .ports[containerPort=8080,protocol=TCP].name = "alt"`,
	)

	// keys are always sent in full, so the server never has to default them
	// to identify the element
	got, err := die.ReleaseApplyPatch(c)
	assertJSON(t, got, err, `{"ports": [
		{"containerPort": 80, "protocol": "TCP", "name": "http"},
		{"containerPort": 8080, "protocol": "TCP", "name": "alt"}
	]}`)

	// diffing a stamp matches elements by their defaulted keys
	s := die.Tare(c).DieMutable()
	die.StampValue(s, func(r *corev1.Container) {
		r.Ports[0].Protocol = "TCP"
		r.Ports[1].Protocol = ""
	})
	assertIntent(t, die.Intent(s),
		`set .ports[containerPort=80,protocol=TCP].protocol = "TCP"`,
		`set .ports[containerPort=8080,protocol=TCP].protocol = ""`,
	)
}

func TestStampRecordsIntent(t *testing.T) {
	stamped := corev1.ContainerBlank.DieStamp(func(d *corev1.ContainerDieMut) {
		dietesting.NoError(t, die.Feed(d, &corev1.Container{
			Name:  "app",
			Image: "busybox:1",
			Env:   []corev1.EnvVar{{Name: "A", Value: "1"}, {Name: "B", Value: "2"}},
		}))
	})
	c := stamped.DieMutable()
	die.StampValue(c, func(r *corev1.Container) {
		r.Image = "busybox:2"
		r.Env = r.Env[:1]
	})
	assertIntent(t, die.Intent(c),
		`set .image = "busybox:2"`,
		`clear .env[name=B]`,
	)
}

func TestStampEReturnsError(t *testing.T) {
	boom := errors.New("boom")

	// the copy is returned as fn left it, with fn's error, and the original
	// is unchanged
	got, err := die.StampE(corev1.ContainerBlank, func(d *corev1.ContainerDieMut) error {
		d.Name().Set("app")
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected %v, got %v", boom, err)
	}
	if name := got.Name().Get(); name != "app" {
		t.Errorf("expected name %q, got %q", "app", name)
	}
	if corev1.ContainerBlank.Name().Get() != "" {
		t.Errorf("expected the blank to be unchanged")
	}

	// on a mutable die, fn writes the die itself
	m := corev1.ContainerBlank.DieMutable()
	out, err := die.StampMutE(m, func(d *corev1.ContainerDieMut) error {
		return die.Feed(d, &corev1.Container{Name: "app", Image: "busybox:1"})
	})
	dietesting.NoError(t, err)
	if out != m {
		t.Errorf("expected the mutable die itself")
	}
	if image := m.Image().Get(); image != "busybox:1" {
		t.Errorf("expected image %q, got %q", "busybox:1", image)
	}
}

// Stamping a mutable die that fails keeps what fn wrote, whether the die is a
// root or within another, and a die a client zeroed as it decoded into it is
// still the die it was.
func TestStampMutE(t *testing.T) {
	boom := errors.New("boom")
	d := DeploymentBlank.DieMutable()
	spec, err := die.StampMutE(d.Spec(), func(m *DeploymentSpecDieMut) error {
		m.Replicas().Set(3)
		return boom
	})
	if !errors.Is(err, boom) {
		t.Errorf("expected %v, got %v", boom, err)
	}
	if spec.Replicas().Get() != 3 || d.Spec().Replicas().Get() != 3 {
		t.Errorf("replicas %d, and %d within the root, want 3", spec.Replicas().Get(), d.Spec().Replicas().Get())
	}

	out, err := die.StampMutE(d, func(m *DeploymentDieMut) error {
		*m = DeploymentDieMut{}
		return json.Unmarshal([]byte(`{"spec":{"replicas":5}}`), m)
	})
	dietesting.NoError(t, err)
	if out != d || d.Spec().Replicas().Get() != 5 {
		t.Errorf("replicas %d, want 5, of the die itself: %t", d.Spec().Replicas().Get(), out == d)
	}
}

func TestRebaseKeepsIntent(t *testing.T) {
	d := DeploymentBlank.DieMutable()
	dietesting.NoError(t, die.Feed(d, new(serverDeployment())))
	d.Spec().Template().Spec().Containers().At("app").Image().Set("busybox:2")

	// someone else scaled the deployment; rebasing the die onto the latest
	// state keeps our intent on top of it
	latest := serverDeployment()
	latest.Spec.Replicas = ptr.To[int32](5)
	b, _ := json.Marshal(latest)
	if err := die.Rebase(d, &latest); err != nil {
		t.Fatal(err)
	}
	if got := d.Spec().Replicas().Get(); got != 5 {
		t.Errorf("replicas %d, want 5", got)
	}
	if got := d.Spec().Template().Spec().Containers().At("app").Image().Get(); got != "busybox:2" {
		t.Errorf("image %q, want busybox:2", got)
	}
	assertIntent(t, die.Intent(d), `set .spec.template.spec.containers[name=app].image = "busybox:2"`)

	// after a successful write the intent is tared
	die.Tare(d)
	assertIntent(t, die.Intent(d))
	if got := d.Spec().Template().Spec().Containers().At("app").Image().Get(); got != "busybox:2" {
		t.Errorf("image %q, want busybox:2", got)
	}

	// decoding, unlike rebasing, makes the die what was decoded
	d.Spec().Template().Spec().Containers().At("app").Image().Set("busybox:3")
	if err := json.Unmarshal(b, d); err != nil {
		t.Fatal(err)
	}
	assertIntent(t, die.Intent(d))
	if got := d.Spec().Template().Spec().Containers().At("app").Image().Get(); got == "busybox:3" {
		t.Errorf("image %q after decoding", got)
	}

	// an immutable die cannot be decoded into
	if err := json.Unmarshal(b, DeploymentBlank); err == nil {
		t.Errorf("expected error unmarshaling into an immutable die")
	}
}

func TestSubresourceSplit(t *testing.T) {
	d := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) {
		d.Metadata().Name().Set("my-app")
		d.Spec().Replicas().Set(2)
		d.Status().ObservedGeneration().Set(4)
		ready := d.Status().Conditions().At("Ready")
		ready.Status().Set(corev1.ConditionTrue)
		ready.Reason().Set("Available")
	})

	got, err := die.ReleaseApplyPatch(d, die.MainResource())
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"metadata": {"name": "my-app"},
		"spec": {"replicas": 2}
	}`)
	got, err = die.ReleaseApplyPatch(d, die.Subresource("status"))
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"metadata": {"name": "my-app"},
		"status": {
			"observedGeneration": 4,
			"conditions": [{"type": "Ready", "status": "True", "reason": "Available"}]
		}
	}`)

	// handles and child dies are locations, so no path needs spelling out
	got, err = die.ReleaseApplyPatch(d, die.Only(d.Spec().Replicas(), d.Status().Conditions()))
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"metadata": {"name": "my-app"},
		"spec": {"replicas": 2},
		"status": {
			"conditions": [{"type": "Ready", "status": "True", "reason": "Available"}]
		}
	}`)
}

func TestPresenceOfOptionalScalars(t *testing.T) {
	d := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) {
		ps := d.Spec().Template().Spec()
		if ps.AutomountServiceAccountToken().Has() {
			t.Errorf("unset field is present")
		}
		ps.AutomountServiceAccountToken().Set(false)
		if !ps.AutomountServiceAccountToken().Has() || ps.AutomountServiceAccountToken().Get() {
			t.Errorf("explicit false is not present")
		}
	})
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"spec": {"template": {"spec": {"automountServiceAccountToken": false}}}
	}`)

	d = d.DieStamp(func(d *DeploymentDieMut) {
		d.Spec().Template().Spec().AutomountServiceAccountToken().Clear()
	})
	if d.Spec().Template().Spec().AutomountServiceAccountToken().Has() {
		t.Errorf("cleared field is present")
	}
	got, err = die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"spec": {"template": {"spec": {"automountServiceAccountToken": null}}}
	}`)
}

// Equal compares intent as well as values, so that dies that are equal have
// no diff.
func TestEqualComparesIntent(t *testing.T) {
	fed := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) {
		dietesting.NoError(t, die.Feed(d, &Deployment{
			APIVersion: "apps/v1",
			Kind:       "Deployment",
			Name:       "x",
		}))
	})
	stamped := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) { d.Metadata().Name().Set("x") })
	if fed.Equal(stamped) {
		t.Errorf("equal values with different intent should not be equal")
	}
	if !reflect.DeepEqual(*die.Release(fed), *die.Release(stamped)) {
		t.Errorf("expected equal values")
	}
	if die.Intent(fed) == die.Intent(stamped) {
		t.Errorf("expected different intent")
	}
}

func TestDeepCopyIsIndependent(t *testing.T) {
	m := DeploymentBlank.DieMutable()
	c := die.DeepCopy(m)
	c.Metadata().Name().Set("c")
	c.Metadata().Labels().Set("k", "v")
	if m.Metadata().Name().Get() != "" || m.Metadata().Labels().Len() != 0 {
		t.Errorf("copy shares state with original")
	}
	if c.Metadata().Labels().At("k") != "v" {
		t.Errorf("copy lost its write")
	}
}

func TestBase(t *testing.T) {
	server := serverDeployment()
	d := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) {
		dietesting.NoError(t, die.Feed(d, &server))
		d.Spec().Replicas().Set(5)
		d.Metadata().Labels().Remove("team")
	})

	// the base is the value as fed, without the intent over it
	b := die.Base(d)
	assertIntent(t, die.Intent(b))
	if got := b.Spec().Replicas().Get(); got != 3 {
		t.Errorf("base replicas %d, want 3", got)
	}
	if got := b.Metadata().Labels().At("team"); got != "a" {
		t.Errorf("base team label %q, want a", got)
	}
	if got := d.Spec().Replicas().Get(); got != 5 {
		t.Errorf("replicas %d, want 5: Base mustn't change the die", got)
	}

	// a mutable die's base is mutable, and unlinked from it
	m := d.DieMutable()
	mb := die.Base(m)
	mb.Spec().Replicas().Set(7)
	if got := m.Spec().Replicas().Get(); got != 5 {
		t.Errorf("replicas %d, want 5: writing the base mustn't write the die", got)
	}
	if got := die.Base(m).Spec().Replicas().Get(); got != 3 {
		t.Errorf("base replicas %d, want 3", got)
	}

	// of a die of any type
	var any die.Die = d
	if got := die.Base(any).(*DeploymentDie).Spec().Replicas().Get(); got != 3 {
		t.Errorf("base replicas %d, want 3", got)
	}

	// taring makes the current value the base
	if got := die.Base(die.Tare(d)).Spec().Replicas().Get(); got != 5 {
		t.Errorf("tared base replicas %d, want 5", got)
	}

	// a die within another isn't a root
	defer func() {
		if recover() == nil {
			t.Errorf("expected Base of a die within another to panic")
		}
	}()
	die.Base(d.Spec())
}
