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

package stamping_test

import (
	"errors"
	"fmt"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	stamping "reconciler.io/dies/tutorials/lessons/02-stamping"
)

func TestStamping(t *testing.T) {
	t.Run("task 1: a new, named Deployment", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return stamping.Named("web") })
		check.NoError(t, "Named should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.Equal(t, "The Deployment Named returns should be named \"web\".", d.Metadata().Name().Get(), "web",
			"inside DieStamp, the function gets a mutable copy of the blank: set the name on it.")
		check.Equal(t, "The Deployment Named returns should still be a Deployment.", d.Kind().Get(), "Deployment",
			"start from dieappsv1.DeploymentBlank, which has the kind already.")
		check.Equal(t, "The Deployment blank should still have no name.", dieappsv1.DeploymentBlank.Metadata().Name().Get(), "",
			"a blank is immutable: DieStamp copies it, and the function writes to the copy.")
	})

	t.Run("task 2: a scaled copy", func(t *testing.T) {
		web, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return errors.Join(m.Metadata().Name().Set("web"), m.Spec().Replicas().Set(1))
		})
		dietesting.NoError(t, err)
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return stamping.Scaled(web, 3) })
		check.NoError(t, "Scaled should succeed.", err)
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The Deployment Scaled returns should have 3 replicas.", d.Spec().Replicas().Get(), int32(3),
			"stamp the Deployment you're given, and set the replicas on the mutable copy your function gets.")
		check.Equal(t, "The Deployment Scaled returns should keep its name.", d.Metadata().Name().Get(), "web",
			"stamp the Deployment you're given, not the blank: a stamp starts from the die it's called on.")
		check.Equal(t, "The Deployment given to Scaled should still have 1 replica.", web.Spec().Replicas().Get(), int32(1),
			"an immutable die never changes: DieStamp returns a new one.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return stamping.Scaled(check.Failing(web), 3) })
		check.Propagated(t, "When its write fails, Scaled should return the error.", err,
			"return what DieStamp returns: the stamped die, or the error your function returned.")
	})

	t.Run("task 3: scaling a mutable die in place", func(t *testing.T) {
		m := dieappsv1.DeploymentBlank.DieMutable()
		err := check.Do(t, func() error { return stamping.ScaleInPlace(m, 5) })
		check.NoError(t, "ScaleInPlace should succeed.", err)
		check.Equal(t, "The mutable Deployment given to ScaleInPlace should have 5 replicas.", m.Spec().Replicas().Get(), int32(5),
			"a mutable die is written in place: set the replicas on m itself, and return the error the write returns.")

		err = check.Do(t, func() error {
			return stamping.ScaleInPlace(check.FailingMut(t, dieappsv1.DeploymentBlank.DieMutable()), 5)
		})
		check.Propagated(t, "When its write fails, ScaleInPlace should return the error.", err,
			"return the error Set returns.")
	})

	t.Run("task 4: an immutable snapshot", func(t *testing.T) {
		m := dieappsv1.DeploymentBlank.DieMutable()
		dietesting.NoError(t, m.Spec().Replicas().Set(2))
		d := check.Call(t, func() *dieappsv1.DeploymentDie { return stamping.Snapshot(m) })
		check.Todo(t, 4, d != nil)
		check.Equal(t, "The snapshot should have the 2 replicas m had when it was taken.", d.Spec().Replicas().Get(), int32(2))
		dietesting.NoError(t, m.Spec().Replicas().Set(7))
		check.Equal(t, "The snapshot should keep its 2 replicas after m is scaled to 7.", d.Spec().Replicas().Get(), int32(2),
			"DieImmutable copies a mutable die: the copy never sees later writes. DieReadOnly, which shares m's state, would.")
	})

	t.Run("task 5: a rollout", func(t *testing.T) {
		steps, err := check.Call2(t, func() ([]*dieappsv1.DeploymentDie, error) { return stamping.Rollout("web", 3) })
		check.NoError(t, "Rollout should succeed.", err)
		check.Todo(t, 5, steps != nil)
		if !check.Equal(t, "Rollout(\"web\", 3) should return 3 steps.", len(steps), 3,
			"scale a replica at a time, from 1 up to 3, keeping each step.") {
			return
		}
		for i, d := range steps {
			check.Equal(t, fmt.Sprintf("Step %d should be named \"web\".", i+1), d.Metadata().Name().Get(), "web",
				"start from Named, of task 1, and scale a mutable copy of what it returns: DieMutable() makes one.")
			check.Equal(t, fmt.Sprintf("Step %d should have %d replicas.", i+1, i+1), d.Spec().Replicas().Get(), int32(i+1),
				"keep each step with Snapshot, of task 4: a copy that later steps' writes don't change.")
		}
	})
}
