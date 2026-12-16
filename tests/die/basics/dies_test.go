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
	d, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error {
		c := d.Spec().Template().Spec().Containers().At("app")
		// reads have no side effects, and a missing element reads with its key
		if c.Name().Get() != "app" || c.Image().Get() != "" {
			t.Errorf("unexpected read: name=%q image=%q", c.Name().Get(), c.Image().Get())
		}
		if die.Intent(d) != "" {
			t.Errorf("reads recorded intent: %s", die.Intent(d))
		}
		return c.Image().Set("busybox")
	})
	dietesting.NoError(t, err)

	want := []corev1.Container{{Name: "app", Image: "busybox"}}
	if got := d.DieRelease().Spec.Template.Spec.Containers; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	assertIntent(t, die.Intent(d), `set .spec.template.spec.containers[name=app].image = "busybox"`)
	if got := *d.Spec().Template().Spec().DieRelease(); !reflect.DeepEqual(got.Containers, want) {
		t.Errorf("child release got %+v", got)
	}
}

func TestImmutability(t *testing.T) {
	a, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error { return d.Metadata().Name().Set("a") })
	dietesting.NoError(t, err)
	b, err := a.DieStamp(func(d *DeploymentDieMut) error { return d.Metadata().Name().Set("b") })
	dietesting.NoError(t, err)
	if DeploymentBlank.Metadata().Name().Get() != "" || a.Metadata().Name().Get() != "a" || b.Metadata().Name().Get() != "b" {
		t.Errorf("names: blank=%q a=%q b=%q", DeploymentBlank.Metadata().Name().Get(), a.Metadata().Name().Get(), b.Metadata().Name().Get())
	}

	// an immutable die has no writes: its mutable copy writes, without
	// reaching it
	c := corev1.ContainerBlank.DieMutable()
	dietesting.NoError(t, c.Name().Set("app"))
	dietesting.NoError(t, c.Image().Set("busybox"))
	if corev1.ContainerBlank.Name().Get() != "" || c.Name().Get() != "app" || c.Image().Get() != "busybox" {
		t.Errorf("unexpected container %+v", *c.DieRelease())
	}
	// nor does an immutable copy of it see its later writes
	frozen := c.DieImmutable()
	dietesting.NoError(t, c.Image().Set("nginx"))
	if frozen.Image().Get() != "busybox" {
		t.Errorf("an immutable copy saw a later write: %q", frozen.Image().Get())
	}

	// the zero value of a mutable die is a mutable blank, ready for a decoder
	var z DeploymentDieMut
	dietesting.NoError(t, z.Metadata().Name().Set("z"))
	if z.Metadata().Name().Get() != "z" {
		t.Errorf("zero value die is not mutable")
	}
}

func TestApplyPatchFromBlank(t *testing.T) {
	d, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error {
		if err := errors.Join(
			d.Metadata().Name().Set("my-app"),
			d.Metadata().Namespace().Set("default"),
			// explicit zero values, including an omitempty bool
			d.Spec().Replicas().Set(0),
			d.Spec().Paused().Set(false)); err != nil {
			return err
		}
		ps := d.Spec().Template().Spec()
		return errors.Join(
			ps.NodeSelector().Clear(),
			ps.InitContainers().Empty(),
			ps.Containers().At("app").Image().Set("busybox"),
		)
	})
	dietesting.NoError(t, err)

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
	stamped, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error { return d.DieFeed(new(serverDeployment())) })
	dietesting.NoError(t, err)
	d, err := stamped.DieStamp(func(d *DeploymentDieMut) error {
		return errors.Join(
			d.Spec().Template().Spec().Containers().At("app").Env().At("FOO").Value().Set("bar"),
			d.Metadata().Labels().Remove("team"),
		)
	})
	dietesting.NoError(t, err)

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
	stamped, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error { return d.DieFeed(new(serverDeployment())) })
	dietesting.NoError(t, err)
	d, err := stamped.DieStamp(func(d *DeploymentDieMut) error {
		v := d.Spec().Template().Spec().Volumes().At("creds")
		if !die.Has(v.Secret()) {
			t.Errorf("expected secret volume")
		}
		if err := v.EmptyDir().Medium().Set("Memory"); err != nil {
			return err
		}
		if die.Has(v.Secret()) || !die.Has(v.EmptyDir()) {
			t.Errorf("setting emptyDir did not clear secret")
		}
		return nil
	})
	dietesting.NoError(t, err)

	// inlined fields are addressed by their wire path, without .volumeSource
	assertIntent(t, die.Intent(d),
		`clear .spec.template.spec.volumes[name=creds].secret`,
		`set .spec.template.spec.volumes[name=creds].emptyDir.medium = "Memory"`,
	)
	want := []corev1.Volume{{Name: "creds", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{Medium: "Memory"}}}}
	if got := d.DieRelease().Spec.Template.Spec.Volumes; !reflect.DeepEqual(got, want) {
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
	c, err := corev1.ContainerBlank.DieStamp(func(c *corev1.ContainerDieMut) error {
		return c.Ports().At(corev1.ContainerPortKey{ContainerPort: 80, Protocol: "TCP"}).Name().Set("http")
	})
	dietesting.NoError(t, err)
	want := []corev1.ContainerPort{{Name: "http", ContainerPort: 80, Protocol: "TCP"}}
	if got := c.DieRelease().Ports; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	assertIntent(t, die.Intent(c), `set .ports[containerPort=80,protocol=TCP].name = "http"`)
	if keys := c.Ports().Keys(); !reflect.DeepEqual(keys, []corev1.ContainerPortKey{{ContainerPort: 80, Protocol: "TCP"}}) {
		t.Errorf("keys %+v", keys)
	}
}

func TestDefaultedListMapKey(t *testing.T) {
	// as created by a client, before the server defaults the protocol
	c, err := corev1.ContainerBlank.DieStamp(func(d *corev1.ContainerDieMut) error {
		return d.DieFeed(&corev1.Container{
			Name:  "app",
			Ports: []corev1.ContainerPort{{ContainerPort: 80}},
		})
	})
	dietesting.NoError(t, err)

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

	c, err = c.DieStamp(func(c *corev1.ContainerDieMut) error {
		// updates the existing element rather than adding a second one
		return errors.Join(
			c.Ports().At(corev1.ContainerPortKey{ContainerPort: 80}).Name().Set("http"),
			// a new element gets the default written explicitly
			c.Ports().At(corev1.ContainerPortKey{ContainerPort: 8080}).Name().Set("alt"),
		)
	})
	dietesting.NoError(t, err)
	want := []corev1.ContainerPort{
		{Name: "http", ContainerPort: 80},
		{Name: "alt", ContainerPort: 8080, Protocol: "TCP"},
	}
	if got := c.DieRelease().Ports; !reflect.DeepEqual(got, want) {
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
	dietesting.NoError(t, die.StampValue(s, func(r *corev1.Container) error {
		r.Ports[0].Protocol = "TCP"
		r.Ports[1].Protocol = ""
		return nil
	}))
	assertIntent(t, die.Intent(s),
		`set .ports[containerPort=80,protocol=TCP].protocol = "TCP"`,
		`set .ports[containerPort=8080,protocol=TCP].protocol = ""`,
	)
}

func TestStampRecordsIntent(t *testing.T) {
	stamped, err := corev1.ContainerBlank.DieStamp(func(d *corev1.ContainerDieMut) error {
		return d.DieFeed(&corev1.Container{
			Name:  "app",
			Image: "busybox:1",
			Env:   []corev1.EnvVar{{Name: "A", Value: "1"}, {Name: "B", Value: "2"}},
		})
	})
	dietesting.NoError(t, err)
	c := stamped.DieMutable()
	dietesting.NoError(t, die.StampValue(c, func(r *corev1.Container) error {
		r.Image = "busybox:2"
		r.Env = r.Env[:1]
		return nil
	}))
	assertIntent(t, die.Intent(c),
		`set .image = "busybox:2"`,
		`clear .env[name=B]`,
	)
}

func TestRebaseKeepsIntent(t *testing.T) {
	d := DeploymentBlank.DieMutable()
	dietesting.NoError(t, d.DieFeed(new(serverDeployment())), d.Spec().Template().Spec().Containers().At("app").Image().Set("busybox:2"))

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
	dietesting.NoError(t, d.Spec().Template().Spec().Containers().At("app").Image().Set("busybox:3"))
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
	d, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error {
		if err := errors.Join(
			d.Metadata().Name().Set("my-app"),
			d.Spec().Replicas().Set(2),
			d.Status().ObservedGeneration().Set(4)); err != nil {
			return err
		}
		ready := d.Status().Conditions().At("Ready")
		return errors.Join(
			ready.Status().Set(corev1.ConditionTrue),
			ready.Reason().Set("Available"),
		)
	})
	dietesting.NoError(t, err)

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
	d, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error {
		ps := d.Spec().Template().Spec()
		if ps.AutomountServiceAccountToken().Has() {
			t.Errorf("unset field is present")
		}
		if err := ps.AutomountServiceAccountToken().Set(false); err != nil {
			return err
		}
		if !ps.AutomountServiceAccountToken().Has() || ps.AutomountServiceAccountToken().Get() {
			t.Errorf("explicit false is not present")
		}
		return nil
	})
	dietesting.NoError(t, err)
	got, err := die.ReleaseApplyPatch(d)
	assertJSON(t, got, err, `{
		"apiVersion": "apps/v1",
		"kind": "Deployment",
		"spec": {"template": {"spec": {"automountServiceAccountToken": false}}}
	}`)

	d, err = d.DieStamp(func(d *DeploymentDieMut) error {
		return d.Spec().Template().Spec().AutomountServiceAccountToken().Clear()
	})
	dietesting.NoError(t, err)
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
	fed, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error {
		return d.DieFeed(&Deployment{
			APIVersion: "apps/v1",
			Kind:       "Deployment",
			Name:       "x",
		})
	})
	dietesting.NoError(t, err)
	stamped, err := DeploymentBlank.DieStamp(func(d *DeploymentDieMut) error { return d.Metadata().Name().Set("x") })
	dietesting.NoError(t, err)
	if fed.Equal(stamped) {
		t.Errorf("equal values with different intent should not be equal")
	}
	if !reflect.DeepEqual(*fed.DieRelease(), *stamped.DieRelease()) {
		t.Errorf("expected equal values")
	}
	if die.Intent(fed) == die.Intent(stamped) {
		t.Errorf("expected different intent")
	}
}

func TestDeepCopyIsIndependent(t *testing.T) {
	m := DeploymentBlank.DieMutable()
	c := m.DeepCopy()
	dietesting.NoError(t, c.Metadata().Name().Set("c"))
	dietesting.NoError(t, c.Metadata().Labels().Set("k", "v"))
	if m.Metadata().Name().Get() != "" || m.Metadata().Labels().Len() != 0 {
		t.Errorf("copy shares state with original")
	}
	if c.Metadata().Labels().At("k") != "v" {
		t.Errorf("copy lost its write")
	}
}
