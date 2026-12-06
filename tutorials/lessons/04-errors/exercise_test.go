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

package errs_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"

	"reconciler.io/dies/tutorials/internal/check"
	errs "reconciler.io/dies/tutorials/lessons/04-errors"
)

func TestErrors(t *testing.T) {
	t.Run("task 1: several writes, one error", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return errs.Release("web", "prod", 3) })
		check.NoError(t, "Release should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.Equal(t, "The Deployment Release returns should be named \"web\".", d.Metadata().Name().Get(), "web")
		check.Equal(t, "The Deployment Release returns should be in the namespace \"prod\".", d.Metadata().Namespace().Get(), "prod",
			"write the namespace too: errors.Join(…) takes every write's error, and returns nil when they're all nil.")
		check.Equal(t, "The Deployment Release returns should have 3 replicas.", d.Spec().Replicas().Get(), int32(3))
	})

	t.Run("task 2: an error from a feed", func(t *testing.T) {
		three := int32(3)
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return errs.Load(&appsv1.Deployment{Spec: appsv1.DeploymentSpec{Replicas: &three}})
		})
		check.NoError(t, "Load of a Deployment with 3 replicas should succeed.", err)
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The die Load returns should have the Deployment's 3 replicas.", d.Spec().Replicas().Get(), int32(3),
			"m.DieFeed(deployment) replaces the mutable die's value with the Deployment's.")

		twice := &appsv1.Deployment{Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "app"}, {Name: "app"}},
		}}}}
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return errs.Load(twice) })
		check.True(t, "Load of a Deployment with two containers named \"app\" should return an error.", err != nil,
			"a list map can't hold two elements with the same key, so DieFeed refuses them: return its error, rather than dropping it.")
	})

	immutable := json.Unmarshal([]byte(`{}`), dieappsv1.DeploymentBlank)

	t.Run("task 3: telling a die's error from another", func(t *testing.T) {
		got := check.Call(t, func() bool { return errs.IsDieError(fmt.Errorf("saving: %w", immutable)) })
		check.Todo(t, 3, got)
		check.Equal(t, "IsDieError of a wrapped die error should report true.", got, true)
		got = check.Call(t, func() bool { return errs.IsDieError(errors.New("connection refused")) })
		check.Equal(t, "IsDieError of another error should report false.", got, false,
			"errors.As(err, &target), with target a *die.Error, reports whether err is a die's error.")
	})

	t.Run("task 4: a write to an immutable die", func(t *testing.T) {
		got := check.Call(t, func() bool { return errs.IsImmutable(fmt.Errorf("saving: %w", immutable)) })
		check.Todo(t, 4, got)
		check.Equal(t, "IsImmutable of a write to an immutable die should report true.", got, true)
		_, dup := errs.Load(&appsv1.Deployment{Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "app"}, {Name: "app"}},
		}}}})
		got = check.Call(t, func() bool { return errs.IsImmutable(dup) })
		check.Equal(t, "IsImmutable of another die error, a duplicate key, should report false.", got, false,
			"errors.Is(err, die.ErrImmutable) asks about that one error, where errors.As asks about any die error.")
	})

	t.Run("task 5: importing what can be loaded", func(t *testing.T) {
		named := func(name string, containers ...string) *appsv1.Deployment {
			d := &appsv1.Deployment{}
			d.Name = name
			for _, c := range containers {
				d.Spec.Template.Spec.Containers = append(d.Spec.Template.Spec.Containers, corev1.Container{Name: c})
			}
			return d
		}
		imported, err := check.Call2(t, func() ([]*dieappsv1.DeploymentDie, error) {
			return errs.Import("staging", []*appsv1.Deployment{named("web", "app"), named("broken", "app", "app"), named("worker", "app")})
		})
		check.Todo(t, 5, imported != nil || err != nil)
		names := []string{}
		for _, d := range imported {
			names = append(names, d.Metadata().Name().Get())
			check.Equal(t, fmt.Sprintf("%s should be imported into the namespace \"staging\".", d.Metadata().Name().Get()), d.Metadata().Namespace().Get(), "staging",
				"after Load, of task 2, stamp what it returns with the namespace.")
		}
		check.DeepEqual(t, "Import should return the Deployments it could load, in order.", names, []string{"web", "worker"},
			"skip a Deployment Load can't load, and go on with the next.")
		if !check.True(t, "Import should return an error of the Deployment it couldn't load.", err != nil,
			"collect each error, and return errors.Join of them.") {
			return
		}
		check.True(t, "Import's error should name the Deployment it couldn't load.", strings.HasPrefix(err.Error(), "broken: "),
			"fmt.Errorf(\"%s: %w\", deployment.Name, err) wraps an error with the name.")
		check.True(t, "IsDieError of Import's error should report true.", errs.IsDieError(err),
			"wrap each error with %w, not %v, so errors.As still finds the die's error.")
		_, err = check.Call2(t, func() ([]*dieappsv1.DeploymentDie, error) {
			return errs.Import("staging", []*appsv1.Deployment{named("web", "app")})
		})
		check.NoError(t, "Import of Deployments it can all load should succeed.", err,
			"errors.Join of no errors is nil.")
	})
}
