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
	"errors"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/base"
)

// A die's error is returned by decodes, and encodes, and a write the die
// can't hold, a mistake in the code, panics with one.

func dieError(t *testing.T, fn func()) *base.Error {
	t.Helper()
	var got *base.Error
	func() {
		defer func() {
			r := recover()
			e, ok := r.(*base.Error)
			if !ok {
				t.Fatalf("recovered %#v, want a *base.Error", r)
			}
			got = e
		}()
		fn()
	}()
	return got
}

func TestFluentAndEVariants(t *testing.T) {
	blank := dieappsv1.DeploymentDieBlank

	// a write to an immutable die through an interface it implements
	panicked := dieError(t, func() { blank.SetName("web") })
	if !errors.Is(panicked, base.ErrImmutable) {
		t.Errorf("panicked with %v", panicked)
	}
	// on a mutable die, the write succeeds
	m := blank.DieMutable()
	m.Spec().Replicas().Set(2)

	// a cause, such as JSON's, is wrapped
	err := die.FeedJSON(blank.DieMutable(), []byte(`{"spec": "not an object"}`))
	var typeErr *json.UnmarshalTypeError
	if !errors.As(err, &typeErr) {
		t.Errorf("DieFeedJSON returned %v, want it to wrap a *json.UnmarshalTypeError", err)
	}
	// a patch of a die within another: a mistake in the code
	_ = dieError(t, func() { _, _ = die.ReleaseApplyPatch(blank.Spec()) })
}

// StampValue panics with a die's error when the die can't hold what its
// function left, as a write that can't be held does.
func TestStampValuePanics(t *testing.T) {
	m := dieappsv1.DeploymentDieBlank.DieMutable()
	panicked := dieError(t, func() {
		die.StampValue(m, func(d *appsv1.Deployment) {
			d.Spec.Paused = true
			d.Spec.Template.Spec.Containers = []corev1.Container{{Name: "app"}, {Name: "app"}}
		})
	})
	if panicked == nil {
		t.Fatal("didn't panic")
	}
	if m.Spec().Paused().Get() {
		t.Error("what the die can't hold was recorded")
	}
}

// DieStamp panics with a die's error when a write within it can't be held,
// as the write does; a stamp of a die within an immutable one runs on a
// copy, a new root.
func TestDieStampPanics(t *testing.T) {
	panicked := dieError(t, func() {
		dieappsv1.DeploymentDieBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) {
			d.Spec().Template().Spec().Containers().At("app").Args().Remove(1)
		})
	})
	if panicked == nil {
		t.Fatal("didn't panic")
	}

	spec := dieappsv1.DeploymentDieBlank.Spec().DieStamp(func(d *dieappsv1.DeploymentSpecDieMut) {
		d.Replicas().Set(3)
	})
	if spec.Replicas().Get() != 3 || len(spec.DiePath()) != 0 || dieappsv1.DeploymentDieBlank.Spec().Replicas().Has() {
		t.Errorf("DieStamp on a child of an immutable die: replicas %d at %s", spec.Replicas().Get(), spec.DiePath())
	}
}

// A panic that isn't a die's error, such as the caller's own, isn't
// recovered.
func TestEVariantsDontRecoverOtherPanics(t *testing.T) {
	defer func() {
		if r := recover(); r != "the caller's own" {
			t.Errorf("recovered %#v", r)
		}
	}()
	die.StampValue(dieappsv1.DeploymentDieBlank.DieMutable(), func(*dieappsv1.Deployment) { panic("the caller's own") })
	t.Error("didn't panic")
}
