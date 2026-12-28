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

package gauge

import (
	"errors"
	"slices"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
)

// update stands in for a lesson's function, instrumented as mentor
// instruments it.
func update(base *dieappsv1.DeploymentDie, replicas int32, fail bool) (__r0 *dieappsv1.DeploymentDie, __r1 error) {
	__f := Func("update", []string{"base", "replicas", "fail"}, base, replicas, fail)
	defer func() { Returned(__f, recover(), []string{"", ""}, __r0, __r1) }()
	Local("update.base", base)
	Began(__f, 1, 1, "func update(…)")
	if fail {
		Enter(10, 10, "panic(…)")
		panic(errors.New("boom"))
	}
	if replicas < 0 {
		return nil, errors.New("negative")
	}
	// the result is read as it returns, after the deferred calls ran
	defer func() {
		__r0 = __r0.DieStamp(func(m *dieappsv1.DeploymentDieMut) { m.Metadata().Labels().Set("deferred", "yes") })
	}()
	return base.DieStamp(func(m *dieappsv1.DeploymentDieMut) {
		m.Spec().Replicas().Set(replicas)
	}), nil
}

func TestCalls(t *testing.T) {
	recording, result = true, Result{}
	defer func() { recording, result = false, Result{} }()
	base := dieappsv1.DeploymentDieBlank

	update(base, 3, false)
	func() {
		defer func() {
			if r := recover(); r == nil || r.(error).Error() != "boom" {
				t.Errorf("the panic should panic again, as it was, not %v", r)
			}
		}()
		update(base, 4, true)
	}()
	update(base, -1, false)

	if len(result.Calls) != 3 {
		t.Fatalf("%d calls, want 3", len(result.Calls))
	}
	ok, failed, refused := result.Calls[0], result.Calls[1], result.Calls[2]
	if !ok.Returned || ok.Panic != "" {
		t.Errorf("the first call should return: %+v", ok)
	}
	// only the dies a call is passed and returns, not its other values
	if len(ok.Args) != 1 || ok.Args[0].Name != "base" || ok.Args[0].Die == nil {
		t.Errorf("the first call's arguments should be its die alone: %+v", ok.Args)
	}
	if len(ok.Results) != 1 {
		t.Fatalf("the first call's results should be its die alone: %+v", ok.Results)
	}
	d := ok.Results[0].Die
	if d == nil || d.Forms["intent"].Text != "set .spec.replicas = 3\nset .metadata.labels[\"deferred\"] = \"yes\"" {
		t.Errorf("the first call's die should be shown with its intent, as its deferred call left it: %+v", ok.Results[0])
	}
	if failed.Returned || failed.Panic != "boom" || len(failed.Results) != 0 {
		t.Errorf("the second call should record its panic, and no results: %+v", failed)
	}
	// a nil die is the die returned
	if len(refused.Results) != 1 || refused.Results[0].Text != "nil" || refused.Results[0].Die != nil {
		t.Errorf("the third call should return a nil die: %+v", refused.Results)
	}
	// the statement that panicked is a step of the panic
	var panics []Snapshot
	for _, s := range result.Steps {
		if s.Panic != "" {
			panics = append(panics, s)
		}
	}
	if len(panics) != 1 || panics[0].Line != 10 || panics[0].Panic != "boom" || panics[0].Call != 2 {
		t.Errorf("one step, of the statement that panicked, should record the panic: %+v", panics)
	}

	// each call begins with a step at its signature, of its parameters as
	// passed
	for k := 1; k <= 3; k++ {
		i := slices.IndexFunc(result.Steps, func(s Snapshot) bool { return s.Call == k })
		if i < 0 || result.Steps[i].Line != 1 || len(result.Steps[i].Dies) != 1 || result.Steps[i].Dies[0].Name != "update.base" {
			t.Errorf("call %d should begin with a step of its parameter as passed: %+v", k, result.Steps[max(i, 0):])
		}
	}

	// a call within a call isn't one of the trace's
	func() {
		f := Func("outer", nil)
		defer func() { Returned(f, recover(), nil) }()
		update(base, 5, false)
	}()
	if len(result.Calls) != 4 || result.Calls[3].Func != "outer" {
		t.Errorf("a call within another should be the other's: %+v", result.Calls[3:])
	}
	// and doesn't begin with a step of its own
	if slices.ContainsFunc(result.Steps, func(s Snapshot) bool { return s.Call == 4 && s.Line == 1 }) {
		t.Errorf("a call within another shouldn't record a step as it begins")
	}
}

func TestLocalNil(t *testing.T) {
	dies, depth = nil, 1
	defer func() { dies, depth = nil, 0 }()
	Local("f.d", dieappsv1.DeploymentDieBlank)
	if len(dies) != 1 {
		t.Fatalf("a die should be shown: %d", len(dies))
	}
	// a nil die, as of a loop's next turn, isn't shown, nor the die before
	var none *dieappsv1.DeploymentDie
	Local("f.d", none)
	if len(dies) != 0 {
		t.Errorf("a nil die shouldn't be shown, nor the die before it: %d", len(dies))
	}
	Local("f.d", dieappsv1.DeploymentDieBlank)
	Local("f.d", nil)
	if len(dies) != 0 {
		t.Errorf("nil shouldn't be shown, nor the die before it: %d", len(dies))
	}
	// a value that isn't a die changes nothing
	Local("f.d", dieappsv1.DeploymentDieBlank)
	Local("f.n", 3)
	if len(dies) != 1 {
		t.Errorf("a value that isn't a die shouldn't be shown: %d", len(dies))
	}
}
