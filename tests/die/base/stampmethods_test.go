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
	"errors"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	"reconciler.io/dies/v2/die/unstructured"
)

var errStamp = errors.New("stamp")

// scale and scaler are a function and a named type of one, which a stamp takes
// as it does a literal.
func scale(d *dieappsv1.DeploymentDieMut) error { d.Spec().Replicas().Set(3); return nil }

type scaler func(d *dieappsv1.DeploymentDieMut) error

// A die's DieStampE returns the die as fn left it, with fn's error.
func TestDieStampE(t *testing.T) {
	d := dieappsv1.DeploymentBlank
	for _, fn := range []scaler{scale, func(d *dieappsv1.DeploymentDieMut) error { _ = scale(d); return errStamp }} {
		got, err := d.DieStampE(fn)
		want, wantErr := die.StampE(d, fn)
		if !errors.Is(err, wantErr) || !got.Equal(want) || got.Spec().Replicas().Get() != 3 {
			t.Errorf("stamped %q with error %v, want %q with %v", die.Intent(got), err, die.Intent(want), wantErr)
		}
	}
	if d.Spec().Replicas().Has() {
		t.Error("the stamp changed the immutable die")
	}

	m := d.DieMutable()
	got, err := m.DieStampE(func(d *dieappsv1.DeploymentDieMut) error { _ = scale(d); return errStamp })
	if got != m || !errors.Is(err, errStamp) || m.Spec().Replicas().Get() != 3 {
		t.Errorf("stamped %q with error %v, want the die itself, as it was left", die.Intent(got), err)
	}
}

// A die's DieStampAtomic is one change for each fn, or none if one fails.
func TestDieStampAtomic(t *testing.T) {
	changes := 0
	d := die.Observe(dieappsv1.DeploymentBlank, func(*dieappsv1.DeploymentDieMut, die.Change[*dieappsv1.DeploymentDie]) { changes++ })
	pause := func(d *dieappsv1.DeploymentDieMut) error {
		d.Spec().Paused().Set(true)
		d.Spec().RevisionHistoryLimit().Set(1)
		return nil
	}
	fail := func(d *dieappsv1.DeploymentDieMut) error { d.Metadata().Name().Set("x"); return errStamp }

	got, err := d.DieStampAtomic(scale, pause)
	dietesting.NoError(t, err)
	if changes != 2 || got.Spec().Replicas().Get() != 3 || !got.Spec().Paused().Get() {
		t.Errorf("%d changes, intent %q, want 2 changes", changes, die.Intent(got))
	}
	if got, err := d.DieStampAtomic(scale, fail); got != d || !errors.Is(err, errStamp) {
		t.Errorf("failed with %v and intent %q, want the die unchanged", err, die.Intent(got))
	}

	m := d.DieMutable()
	if got, err := m.DieStampAtomic(scale, fail); got != m || !errors.Is(err, errStamp) || die.Intent(m) != "" {
		t.Errorf("failed with %v and intent %q, want it rolled back", err, die.Intent(m))
	}
	_, err = m.DieStampAtomic(scale)
	dietesting.NoError(t, err)
	if m.Spec().Replicas().Get() != 3 {
		t.Errorf("intent %q, want 3 replicas", die.Intent(m))
	}
}

// Unstructured dies have both.
func TestUnstructuredDieStamps(t *testing.T) {
	name := func(d *unstructured.ObjectMut) error { d.SetName("web"); return nil }
	d, err := unstructured.Blank.DieStampE(name)
	dietesting.NoError(t, err)
	got, err := d.DieMutable().DieStampAtomic(name, func(*unstructured.ObjectMut) error { return errStamp })
	if d.GetName() != "web" || got.GetName() != "web" || !errors.Is(err, errStamp) {
		t.Errorf("names %q and %q with error %v", d.GetName(), got.GetName(), err)
	}
}
