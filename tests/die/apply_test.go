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
	"errors"
	"reflect"
	"strings"
	"testing"

	appsv1ac "k8s.io/client-go/applyconfigurations/apps/v1"
	corev1ac "k8s.io/client-go/applyconfigurations/core/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func assertSameJSON(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	var gv, wv any
	_ = json.Unmarshal(g, &gv)
	_ = json.Unmarshal(w, &wv)
	if !reflect.DeepEqual(gv, wv) {
		t.Errorf("got %s\nwant %s", g, w)
	}
}

func desired() *appsv1ac.DeploymentApplyConfiguration {
	return appsv1ac.Deployment("web", "default").
		WithSpec(appsv1ac.DeploymentSpec().
			WithReplicas(2).
			WithTemplate(corev1ac.PodTemplateSpec().
				WithSpec(corev1ac.PodSpec().
					WithContainers(corev1ac.Container().WithName("app").WithImage("app:2")))))
}

func applyWeb(t *testing.T, fns ...func(*dieappsv1.DeploymentDieMut) error) *dieappsv1.DeploymentDie {
	t.Helper()
	out, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		if err := errors.Join(
			d.Metadata().Namespace().Set("default"),
			d.Metadata().Name().Set("web"),
		); err != nil {
			return err
		}
		for _, fn := range fns {
			if err := fn(d); err != nil {
				return err
			}
		}
		return nil
	})
	dietesting.NoError(t, err)
	return out
}

// A die's intent is an apply configuration of its own type, or of another,
// such as client-go's; and an apply configuration of any type feeds it.
func TestApplyConfigurations(t *testing.T) {
	live := die.Tare(applyWeb(t, func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Spec().Replicas().Set(3),
			d.Spec().Template().Spec().ServiceAccountName().Set("sa"),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	}))

	// fed over a value, an apply configuration is the intent, exactly, and
	// the value is the base with it applied
	stamped, err := live.DieStamp(func(d *dieappsv1.DeploymentDieMut) error { return d.Spec().Paused().Set(true) })
	dietesting.NoError(t, err)
	d := stamped.DieMutable()
	dietesting.NoError(t, d.DieFeedApplyConfiguration(desired()))
	assertSameJSON(t, d.DieMustReleaseApplyConfiguration(), desired())
	assertSameJSON(t, die.MustReleaseApplyConfigurationAs[appsv1ac.DeploymentApplyConfiguration](d), desired())
	if d.Spec().Replicas().Get() != 2 || d.Spec().Paused().Get() || d.Spec().Template().Spec().ServiceAccountName().Get() != "sa" || d.Spec().Template().Spec().Containers().At("app").Image().Get() != "app:2" {
		t.Errorf("value %+v", d.DieRelease().Spec)
	}
	if live.Spec().Replicas().Get() != 3 {
		t.Error("the fed die changed")
	}

	// a die within another is fed its own intent
	stamped2, err := d.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return die.FeedApplyConfiguration(d.Spec().Template().Spec().Containers().At("app"), corev1ac.Container().WithName("app").WithArgs("--verbose"))
	})
	dietesting.NoError(t, err)
	d = stamped2

	if got := d.Spec().Template().Spec().Containers().At("app").Args().Get(); !reflect.DeepEqual(got, []string{"--verbose"}) {
		t.Errorf("args %v", got)
	}
	// but releases none: only a root is applied
	if _, err := die.ReleaseApplyConfigurationAs[corev1ac.ContainerApplyConfiguration](d.Spec().Template().Spec().Containers().At("app")); err == nil {
		t.Error("released the apply configuration of a die within another")
	}
	if _, err := die.ReleaseApplyConfiguration(d.Spec()); err == nil {
		t.Error("released the apply configuration of a die within another")
	}
	// scoped too, which is an error, not a panic
	if _, err := die.ReleaseApplyConfiguration(d.Spec(), die.Subresource("status")); err == nil {
		t.Error("released a scoped apply configuration of a die within another")
	}

	// an element of a list map with no other fields is still there
	keys, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.DieFeedApplyConfiguration(appsv1ac.Deployment("web", "default").
			WithSpec(appsv1ac.DeploymentSpec().WithTemplate(corev1ac.PodTemplateSpec().
				WithSpec(corev1ac.PodSpec().WithContainers(corev1ac.Container().WithName("sidecar"))))))
	})
	dietesting.NoError(t, err)
	if !keys.Spec().Template().Spec().Containers().Has("sidecar") {
		t.Error("the sidecar isn't there")
	}
}

// Scopes narrow a root's apply configuration, as they narrow its apply
// patch, to a subresource's intent or the main resource's.
func TestApplyConfigurationScopes(t *testing.T) {
	d := applyWeb(t, func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			m.Spec().Replicas().Set(3),
			m.Status().ObservedGeneration().Set(2),
		)
	})
	status := appsv1ac.Deployment("web", "default").WithStatus(appsv1ac.DeploymentStatus().WithObservedGeneration(2))
	assertSameJSON(t, d.DieMustReleaseApplyConfiguration(die.Subresource("status")), status)
	assertSameJSON(t, die.MustReleaseApplyConfigurationAs[appsv1ac.DeploymentApplyConfiguration](d, die.Subresource("status")), status)
	assertSameJSON(t, d.DieMutable().DieMustReleaseApplyConfiguration(die.MainResource()), appsv1ac.Deployment("web", "default").WithSpec(appsv1ac.DeploymentSpec().WithReplicas(3)))
	assertSameJSON(t, d.DieMustReleaseApplyConfiguration(), status.WithSpec(appsv1ac.DeploymentSpec().WithReplicas(3)))
}

// server is a deployment as an API server returns it from an apply.
const server = `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","namespace":"default","resourceVersion":"7"},"spec":{"replicas":3}}`

// An applied apply configuration's result is a die of its type, without
// intent: the state to write from next.
func TestApplied(t *testing.T) {
	d := applyWeb(t, func(m *dieappsv1.DeploymentDieMut) error { return m.Spec().Replicas().Set(3) })

	ac := d.DieMustReleaseApplyConfiguration()
	if _, err := ac.Applied(); err == nil || !strings.Contains(err.Error(), "hasn't been applied") {
		t.Errorf("before an apply: %v", err)
	}
	// a client decodes the result into the apply configuration
	dietesting.NoError(t, json.Unmarshal([]byte(server), ac))
	applied := ac.MustApplied()
	_ = (*dieappsv1.DeploymentDie)(applied) // of the type it is
	if applied.GetResourceVersion() != "7" || applied.Spec().Replicas().Get() != 3 || die.Intent(applied) != "" {
		t.Errorf("applied %s, intent %s", die.MustReleaseJSON(applied), die.Intent(applied))
	}
	// the source isn't changed
	if d.GetResourceVersion() != "" {
		t.Error("the source changed")
	}

	// of a mutable die, a mutable die
	mac := d.DieMutable().DieMustReleaseApplyConfiguration()
	dietesting.NoError(t, json.Unmarshal([]byte(server), mac))
	m := mac.MustApplied()
	_ = (*dieappsv1.DeploymentDieMut)(m) // of the type it is
	if m.GetResourceVersion() != "7" || die.Intent(m) != "" {
		t.Errorf("applied %s, intent %s", die.MustReleaseJSON(m), die.Intent(m))
	}

	// a client that zeroes the apply configuration before decoding into it,
	// as controller-runtime's fake does, leaves its type
	for _, zeroed := range []func() (string, error){
		func() (string, error) {
			ac := d.DieMustReleaseApplyConfiguration()
			*ac = die.ApplyConfigurationOf[*dieappsv1.DeploymentDie]{}
			if err := json.Unmarshal([]byte(server), ac); err != nil {
				return "", err
			}
			got, err := ac.Applied()
			return got.GetResourceVersion(), err
		},
		func() (string, error) {
			ac := d.DieMutable().DieMustReleaseApplyConfiguration()
			*ac = die.ApplyConfigurationOf[*dieappsv1.DeploymentDieMut]{}
			if err := json.Unmarshal([]byte(server), ac); err != nil {
				return "", err
			}
			got, err := ac.Applied()
			return got.GetResourceVersion(), err
		},
	} {
		if rv, err := zeroed(); err != nil || rv != "7" {
			t.Errorf("zeroed: %q, %v", rv, err)
		}
	}
}
