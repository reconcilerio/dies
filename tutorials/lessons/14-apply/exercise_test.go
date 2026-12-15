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

package apply_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	apply "reconciler.io/dies/tutorials/lessons/14-apply"
)

func TestApply(t *testing.T) {
	ctx := context.Background()
	deployments := func() client.TypedClient[*dieappsv1.DeploymentDie] {
		return client.For[*dieappsv1.DeploymentDie](fake.New(schemes.Default()))
	}
	// what Desired returns, for the tasks after it
	desired, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("web"),
			m.Spec().Selector().MatchLabels().Set("app", "web"),
			m.Spec().Template().Metadata().Labels().Set("app", "web"),
			m.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.
		// applied returns a client of a server the desired Deployment is applied
		// to, as the tutorial, and with 2 replicas, as an autoscaler
		NoError(t, err)

	applied := func(t *testing.T, replicas bool) client.TypedClient[*dieappsv1.DeploymentDie] {
		c := deployments()
		_, err := c.Apply(ctx, die.MustReleaseApplyConfiguration(desired), client.FieldOwner(apply.Manager))
		dietesting.NoError(t, err)
		if replicas {
			two, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
				return errors.Join(m.Metadata().Namespace().Set("default"), m.Metadata().Name().Set("web"), m.Spec().Replicas().Set(2))
			})
			dietesting.NoError(t, err)
			_, err = c.Apply(ctx, die.MustReleaseApplyConfiguration(two), client.FieldOwner("autoscaler"))
			dietesting.NoError(t, err)
		}
		return c
	}
	// failing returns a client of a server, as applied returns, whose
	// requests fail when fail says they should
	failing := func(t *testing.T, replicas bool, fail func(r client.Request) bool) client.TypedClient[*dieappsv1.DeploymentDie] {
		return client.For[*dieappsv1.DeploymentDie](check.FailingClient(applied(t, replicas), fail))
	}
	// nth is a condition of the nth request of a verb
	nth := func(verb string, n int) func(r client.Request) bool {
		seen := 0
		return func(r client.Request) bool {
			if r.Verb != verb {
				return false
			}
			seen++
			return seen == n
		}
	}

	t.Run("task 1: the desired object, from a blank", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return apply.Desired("default", "web", "app:1") })
		check.NoError(t, "Desired should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.Die(t, "Desired should return the desired Deployment.", die.Tare(d), die.Tare(desired),
			"set the namespace, the name, .spec.selector.matchLabels and .spec.template.metadata.labels app: web, and the app container's image.")
	})

	t.Run("task 2: applying", func(t *testing.T) {
		c := deployments()
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return apply.Apply(ctx, c, desired) })
		check.NoError(t, "Apply should succeed.", err,
			"die.ReleaseApplyConfiguration(d) releases the intent for the client's Apply, which needs a field owner: client.FieldOwner(Manager).")
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The Deployment Apply returns should have a uid, as the server created it.", d.Metadata().UID().Get() != "", true,
			"return what the client's Apply returns.")
		managers := map[string]bool{}
		for _, f := range d.Metadata().ManagedFields().Get() {
			managers[f.Manager] = true
		}
		check.True(t, "The tutorial should manage the Deployment's fields.", managers[apply.Manager],
			"pass client.FieldOwner(Manager) to Apply.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.Apply(ctx, failing(t, false, check.Verb("apply")), desired)
		})
		check.Propagated(t, "When the client's Apply fails, Apply should return its error.", err,
			"return what the client's Apply returns: the object, or its error.")
	})

	t.Run("task 3: a conflict", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.Scale(ctx, applied(t, false), "default", "web", "autoscaler", 3)
		})
		check.NoError(t, "Scale of replicas nobody owns should succeed.", err)
		check.Todo(t, 3, d != nil)
		check.Equal(t, "The Deployment Scale returns should have 3 replicas.", d.Spec().Replicas().Get(), int32(3))
		check.Equal(t, "It should keep the tutorial's image.", d.Spec().Template().Spec().Containers().At("app").Image().Get(), "app:1",
			"apply only the identity and the replicas: an apply leaves what another manager owns.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.Scale(ctx, applied(t, true), "default", "web", "operator", 3)
		})
		check.True(t, "Scale of replicas the autoscaler owns, as another manager, should return a conflict.", apierrors.IsConflict(err),
			"apply as the manager you're given, without forcing: the server refuses to change another manager's field.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.Scale(ctx, failing(t, false, check.Verb("apply")), "default", "web", "autoscaler", 3)
		})
		check.Propagated(t, "When the client's Apply fails, Scale should return its error.", err,
			"return what the client's Apply returns: the object, or its error.")
	})

	t.Run("task 4: forcing ownership", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.ForceScale(ctx, applied(t, true), "default", "web", "operator", 3)
		})
		check.NoError(t, "ForceScale of replicas the autoscaler owns should succeed.", err,
			"client.ForceOwnership takes fields from other managers.")
		check.Todo(t, 4, d != nil)
		check.Equal(t, "The Deployment ForceScale returns should have 3 replicas.", d.Spec().Replicas().Get(), int32(3))

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.ForceScale(ctx, failing(t, true, check.Verb("apply")), "default", "web", "operator", 3)
		})
		check.Propagated(t, "When the client's Apply fails, ForceScale should return its error.", err,
			"return what the client's Apply returns: the object, or its error.")
	})

	t.Run("task 5: deploying", func(t *testing.T) {
		image := func(d *dieappsv1.DeploymentDie) string {
			return d.Spec().Template().Spec().Containers().At("app").Image().Get()
		}
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.Deploy(ctx, deployments(), "default", "web", "app:2", 3, false)
		})
		check.NoError(t, "Deploy of a new Deployment should succeed.", err)
		check.Todo(t, 5, d != nil)
		check.Equal(t, "The new Deployment should run app:2.", image(d), "app:2",
			"apply Desired, of task 1, with Apply, of task 2.")
		check.Equal(t, "The new Deployment should have 3 replicas.", d.Spec().Replicas().Get(), int32(3),
			"then Scale, of task 3, as ScaleManager, and return what it returns.")

		d, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.Deploy(ctx, applied(t, true), "default", "web", "app:2", 3, false)
		})
		check.NoError(t, "Deploy, without force, of a Deployment whose replicas the autoscaler owns should succeed.", err,
			"a conflict over the replicas, apierrors.IsConflict(err), isn't Deploy's error: return the Deployment Apply returned.")
		if d != nil {
			check.Equal(t, "It should run app:2.", image(d), "app:2")
			check.Equal(t, "It should keep the autoscaler's 2 replicas.", d.Spec().Replicas().Get(), int32(2))
		}

		d, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.Deploy(ctx, applied(t, true), "default", "web", "app:2", 3, true)
		})
		check.NoError(t, "Deploy, with force, of a Deployment whose replicas the autoscaler owns should succeed.", err)
		if d != nil {
			check.Equal(t, "It should have 3 replicas, forced.", d.Spec().Replicas().Get(), int32(3),
				"with force, scale with ForceScale, of task 4.")
		}

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return apply.Deploy(ctx, failing(t, false, nth("apply", 1)), "default", "web", "app:2", 3, false)
		})
		check.Propagated(t, "When applying the Deployment fails, Deploy should return the error.", err,
			"return the error Apply returns, before scaling.")
		for _, force := range []bool{false, true} {
			_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
				return apply.Deploy(ctx, failing(t, true, nth("apply", 2)), "default", "web", "app:2", 3, force)
			})
			check.Propagated(t, fmt.Sprintf("When scaling fails with an error that isn't a conflict, Deploy, with force %t, should return it.", force), err,
				"leave the replicas only on a conflict, apierrors.IsConflict(err): return any other error of scaling.")
		}
	})
}
