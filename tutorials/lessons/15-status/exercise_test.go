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

package status_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	status "reconciler.io/dies/tutorials/lessons/15-status"
)

func TestStatus(t *testing.T) {
	ctx := context.Background()
	deployment := func(namespace, name, tier string) *dieappsv1.DeploymentDie {
		stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return errors.Join(
				m.Metadata().Namespace().Set(namespace),
				m.Metadata().Name().Set(name),
				m.Metadata().Labels().Set("tier", tier),
				m.Spec().Replicas().Set(3),
			)
		})
		dietesting.NoError(t, err)
		return stamped

	}
	server := func() client.TypedClient[*dieappsv1.DeploymentDie] {
		return client.For[*dieappsv1.DeploymentDie](fake.New(schemes.Default(), fake.WithObjects(
			deployment("default", "web", "frontend"),
			deployment("default", "api", "backend"),
			deployment("default", "cache", "backend"),
			deployment("other", "db", "backend"),
		)))
	}
	// failing returns a client of a server whose requests of the verbs fail
	failing := func(verbs ...string) client.TypedClient[*dieappsv1.DeploymentDie] {
		return client.For[*dieappsv1.DeploymentDie](check.FailingClient(server(), check.Verb(verbs...)))
	}
	get := func(t *testing.T, c client.TypedClient[*dieappsv1.DeploymentDie]) *dieappsv1.DeploymentDie {
		d, err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: "web"})
		dietesting.NoError(t, err)
		return d
	}

	t.Run("task 1: applying status", func(t *testing.T) {
		c := server()
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return status.ReportReady(ctx, c, "default", "web", 2) })
		check.NoError(t, "ReportReady should succeed.", err)
		check.Todo(t, 1, d != nil)
		stored := get(t, c)
		check.Equal(t, "The server's Deployment should have 2 ready replicas.", stored.Status().ReadyReplicas().Get(), int32(2),
			"the server ignores status in a write of the main resource: apply through deployments.SubResource(\"status\"), with the scope die.Subresource(\"status\").")
		check.Equal(t, "It should keep its 3 replicas.", stored.Spec().Replicas().Get(), int32(3),
			"build the status apply from a blank of the Deployment's identity: an apply sends only what you set.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return status.ReportReady(ctx, failing("apply"), "default", "web", 2)
		})
		check.Propagated(t, "When the status's Apply fails, ReportReady should return its error.", err,
			"return what the status client's Apply returns: the object, or its error.")
	})

	t.Run("task 2: a condition", func(t *testing.T) {
		c := server()
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return status.MarkAvailable(ctx, c, "default", "web", "Ready")
		})
		check.NoError(t, "MarkAvailable should succeed.", err)
		check.Todo(t, 2, d != nil)
		available := get(t, c).Status().Conditions().At(dieappsv1.DeploymentAvailable)
		check.Equal(t, "The server's Deployment should be Available.", available.Status().Get(), diecorev1.ConditionTrue,
			"conditions are a list map keyed by type: m.Status().Conditions().At(dieappsv1.DeploymentAvailable) is the Available condition.")
		check.Equal(t, "Its Available condition's reason should be Ready.", available.Reason().Get(), "Ready")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return status.MarkAvailable(ctx, failing("apply"), "default", "web", "Ready")
		})
		check.Propagated(t, "When the status's Apply fails, MarkAvailable should return its error.", err,
			"return what the status client's Apply returns: the object, or its error.")
	})

	t.Run("task 3: listing", func(t *testing.T) {
		names, err := check.Call2(t, func() ([]string, error) { return status.Names(ctx, server(), "default") })
		check.NoError(t, "Names should succeed.", err)
		check.Todo(t, 3, names != nil)
		slices.Sort(names)
		check.DeepEqual(t, "Names should return the names of the Deployments in the default namespace.", names, []string{"api", "cache", "web"},
			"deployments.List(ctx, client.InNamespace(namespace)) lists one namespace; without it, List lists them all.")

		_, err = check.Call2(t, func() ([]string, error) { return status.Names(ctx, failing("list"), "default") })
		check.Propagated(t, "When List fails, Names should return its error.", err,
			"return List's error, before reading the list it returns with it.")
	})

	t.Run("task 4: selecting by label", func(t *testing.T) {
		names, err := check.Call2(t, func() ([]string, error) { return status.Tier(ctx, server(), "default", "backend") })
		check.NoError(t, "Tier should succeed.", err)
		check.Todo(t, 4, names != nil)
		slices.Sort(names)
		check.DeepEqual(t, "Tier should return the backend Deployments of the default namespace.", names, []string{"api", "cache"},
			"client.MatchingLabels{\"tier\": tier} selects by label, with client.InNamespace(namespace).")

		_, err = check.Call2(t, func() ([]string, error) { return status.Tier(ctx, failing("list"), "default", "backend") })
		check.Propagated(t, "When List fails, Tier should return its error.", err,
			"return List's error, before reading the list it returns with it.")
	})

	t.Run("task 5: marking a tier", func(t *testing.T) {
		c := server()
		// the Deployment controller reports each Deployment's ready replicas
		for _, name := range []string{"web", "api", "cache"} {
			ready, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
				return errors.Join(m.Metadata().Namespace().Set("default"), m.Metadata().Name().Set(name), m.Status().ReadyReplicas().Set(3))
			})
			dietesting.NoError(t, err)
			_, err = c.SubResource("status").Apply(ctx, die.MustReleaseApplyConfiguration(ready, die.Subresource("status")), client.FieldOwner("deployment-controller"))
			dietesting.NoError(t, err)
		}
		names, err := check.Call2(t, func() ([]string, error) {
			return status.MarkTierAvailable(ctx, c, "default", "backend", "HealthCheckPassed")
		})
		check.NoError(t, "MarkTierAvailable should succeed.", err)
		check.Todo(t, 5, names != nil)
		slices.Sort(names)
		check.DeepEqual(t, "MarkTierAvailable should mark the backend tier of the default namespace.", names, []string{"api", "cache"},
			"Tier, of task 4, lists the names of the tier's Deployments.")
		for _, name := range []string{"api", "cache"} {
			d, err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: name})
			dietesting.NoError(t, err)
			available := d.Status().Conditions().At(dieappsv1.DeploymentAvailable)
			check.Equal(t, name+" should be available.", available.Status().Get(), diecorev1.ConditionTrue,
				"MarkAvailable, of task 2, marks each.")
			check.Equal(t, name+"'s Available condition should have the reason.", available.Reason().Get(), "HealthCheckPassed")
			check.Equal(t, name+" should keep the Deployment controller's 3 ready replicas.", d.Status().ReadyReplicas().Get(), int32(3),
				"apply only the condition, from a blank: an apply leaves the fields other managers own.")
		}
		web := get(t, c)
		check.Equal(t, "web, of the frontend tier, should have no conditions.", web.Status().Conditions().Len(), 0,
			"mark only the tier's Deployments.")

		for _, verb := range []string{"list", "apply"} {
			_, err = check.Call2(t, func() ([]string, error) {
				return status.MarkTierAvailable(ctx, failing(verb), "default", "backend", "HealthCheckPassed")
			})
			check.Propagated(t, "When the client's "+verb+" fails, MarkTierAvailable should return its error.", err,
				"return the error of Tier, and of each MarkAvailable, before going on.")
		}
	})
}
