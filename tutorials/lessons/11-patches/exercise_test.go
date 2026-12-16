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

package patches_test

import (
	"encoding/json"
	"errors"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	patches "reconciler.io/dies/tutorials/lessons/11-patches"
)

// patch checks a patch is the JSON it should be, whatever the order of its
// fields. A merge patch released where an apply should be, or the reverse,
// is told as the mix-up it is.
func patch(t *testing.T, what string, got []byte, want string, hints ...string) {
	t.Helper()
	var g, w any
	if !check.NoError(t, what, json.Unmarshal(got, &g)) {
		return
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	switch {
	case isApply(w) && !isApply(g):
		hints = []string{"that's a merge patch: it has no apiVersion or kind to say what to apply to. die.ReleaseApplyPatch releases a server-side apply."}
	case !isApply(w) && isApply(g):
		hints = []string{"that's a server-side apply: it has the object's apiVersion and kind. die.ReleaseMergePatch releases a merge patch, of only what changed."}
	}
	if !check.DeepEqual(t, what, g, w, hints...) {
		t.Logf("got:  %s\n    want: %s", got, want)
	}
}

// isApply reports whether a patch is a server-side apply: it says what it
// applies to, its apiVersion and kind, as a merge patch never does.
func isApply(patch any) bool {
	m, ok := patch.(map[string]any)
	if !ok {
		return false
	}
	_, version := m["apiVersion"]
	_, kind := m["kind"]
	return version && kind
}

func TestPatches(t *testing.T) {
	one := int32(1)
	server := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "prod", ResourceVersion: "10",
			Labels: map[string]string{"app": "web", "canary": "true"}},
		Spec: appsv1.DeploymentSpec{Replicas: &one},
	}
	// an update of the server's Deployment, as lesson 10 made: 3 replicas,
	// without the canary label, and 3 replicas ready in its status
	update, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			m.DieFeed(server),
			m.Spec().Replicas().Set(3),
			m.Metadata().Labels().Remove("canary"),
			m.Status().ReadyReplicas().Set(3),
		)
	})
	dietesting.NoError(t, err)

	t.Run("task 1: a merge patch", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return patches.MergePatch(update) })
		check.NoError(t, "MergePatch should succeed.", err)
		check.Todo(t, 1, b != nil)
		patch(t, "The merge patch should send only what changed: the replicas, the label removed, and the status.", b,
			`{"metadata":{"labels":{"canary":null}},"spec":{"replicas":3},"status":{"readyReplicas":3}}`,
			"die.ReleaseMergePatch(d) releases a die's intent as a merge patch.")
	})

	t.Run("task 2: an apply patch", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return patches.ApplyPatch(update) })
		check.NoError(t, "ApplyPatch should succeed.", err)
		check.Todo(t, 2, b != nil)
		patch(t, "The apply patch should send the object's identity, and what was set.", b,
			`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","namespace":"prod"},"spec":{"replicas":3},"status":{"readyReplicas":3}}`,
			"die.ReleaseApplyPatch(d) releases a die's intent as a server-side apply request.")
	})

	t.Run("task 3: the status subresource", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return patches.StatusApply(update) })
		check.NoError(t, "StatusApply should succeed.", err)
		check.Todo(t, 3, b != nil)
		patch(t, "The status apply should send only the status.", b,
			`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","namespace":"prod"},"status":{"readyReplicas":3}}`,
			"pass a scope to the release: die.ReleaseApplyPatch(d, die.Subresource(\"status\")).")
	})

	t.Run("task 4: the main resource", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return patches.MainApply(update) })
		check.NoError(t, "MainApply should succeed.", err)
		check.Todo(t, 4, b != nil)
		patch(t, "The main apply should send everything but the status.", b,
			`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","namespace":"prod"},"spec":{"replicas":3}}`,
			"die.MainResource() is a scope that drops every subresource's intent.")
	})

	t.Run("task 5: only some fields", func(t *testing.T) {
		b, err := check.Call2(t, func() ([]byte, error) { return patches.ScalePatch(update) })
		check.NoError(t, "ScalePatch should succeed.", err)
		check.Todo(t, 5, b != nil)
		patch(t, "The scale patch should send only the replicas.", b, `{"spec":{"replicas":3}}`,
			"die.Only(locations...) keeps the intent at those locations: die.Only(d.Spec().Replicas()).")
	})

	t.Run("task 6: the requests of an update", func(t *testing.T) {
		labeled, err := update.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return m.Metadata().Labels().Set("tier", "web")
		})
		dietesting.NoError(t, err)
		requests, err := check.Call2(t, func() ([]patches.Request, error) { return patches.Requests(labeled) })
		check.NoError(t, "Requests should succeed.", err)
		check.Todo(t, 6, requests != nil)
		var subresources []string
		for _, r := range requests {
			subresources = append(subresources, r.Subresource)
		}
		if !check.DeepEqual(t, "Requests should return requests of the main resource, the status, and the scale, in that order.", subresources, []string{"", "status", "scale"}) {
			return
		}
		patch(t, "The main resource's apply should send everything but the status and the replicas.", requests[0].Patch,
			`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","namespace":"prod","labels":{"tier":"web"}}}`,
			"scopes passed together each narrow what the one before kept: die.MainResource(), then die.Except(d.Spec().Replicas()).")
		patch(t, "The status's apply should send only the status.", requests[1].Patch,
			`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"web","namespace":"prod"},"status":{"readyReplicas":3}}`,
			"StatusApply, of task 3, releases it.")
		patch(t, "The scale's patch should send only the replicas.", requests[2].Patch, `{"spec":{"replicas":3}}`,
			"ScalePatch, of task 5, releases it.")
	})
}
