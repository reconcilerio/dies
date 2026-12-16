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

package lists_test

import (
	"errors"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dierbacv1 "reconciler.io/dies/apis/v2/rbac/v1"
	diefields "reconciler.io/dies/v2/die/fields"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	lists "reconciler.io/dies/tutorials/lessons/07-lists"
)

func TestLists(t *testing.T) {
	web, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Template().Spec().Containers().At("app").Args().SetValue("--port=8080")
	})
	dietesting.NoError(t, err)
	role, err := dierbacv1.RoleBlank.DieStamp(func(m *dierbacv1.RoleDieMut) error {
		return m.Rules().SetValue(
			rbacv1.PolicyRule{APIGroups: []string{""}, Resources: []string{"configmaps"}, Verbs: []string{"get", "list"}},
			rbacv1.PolicyRule{APIGroups: []string{"apps"}, Resources: []string{"deployments", "replicasets"}, Verbs: []string{"get"}},
		)
	})
	dietesting.NoError(t, err)
	args := func(d *dieappsv1.DeploymentDie) []string {
		return d.Spec().Template().Spec().Containers().At("app").Args().Get()
	}

	t.Run("task 1: setting a list", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return lists.WithArgs(web, "--port=9090", "--tls") })
		check.NoError(t, "WithArgs should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.DeepEqual(t, "The app container should run with --port=9090 --tls.", args(d), []string{"--port=9090", "--tls"},
			"a list's SetValue(items...) sets it to those values, in place of what it had.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return lists.WithArgs(check.Failing(web), "--port=9090", "--tls")
		})
		check.Propagated(t, "When its write fails, WithArgs should return the error.", err,
			"return what DieStamp returns: the stamped die, or the error your function returned.")
	})

	t.Run("task 2: appending", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return lists.Verbose(web) })
		check.NoError(t, "Verbose should succeed.", err)
		check.Todo(t, 2, d != nil)
		check.DeepEqual(t, "The app container should run with --port=8080 --verbose.", args(d), []string{"--port=8080", "--verbose"},
			"AppendValue(items...) adds to the end, keeping what's there: stamp the Deployment you're given.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return lists.Verbose(check.Failing(web)) })
		check.Propagated(t, "When its write fails, Verbose should return the error.", err,
			"AppendValue is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 3: ranging over a list", func(t *testing.T) {
		got := check.Call(t, func() []string { return lists.Resources(role) })
		check.Todo(t, 3, got != nil)
		check.DeepEqual(t, "Resources should return each rule's resources, in order.", got, []string{"configmaps", "deployments", "replicasets"},
			"for _, rule := range role.Rules().All() gives each rule's die: append its Resources().Get()….")
	})

	t.Run("task 4: writing through an index", func(t *testing.T) {
		r, err := check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.GrantWatch(role, 1) })
		check.NoError(t, "GrantWatch should succeed.", err)
		check.Todo(t, 4, r != nil)
		check.DeepEqual(t, "The second rule should get and watch.", r.Rules().At(1).Verbs().Get(), []string{"get", "watch"},
			"Rules().At(i) is the rule at index i, as a die: append to its Verbs().")
		check.DeepEqual(t, "The first rule should be as it was.", r.Rules().At(0).Verbs().Get(), []string{"get", "list"})

		_, err = check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.GrantWatch(check.Failing(role), 1) })
		check.Propagated(t, "When its write fails, GrantWatch should return the error.", err,
			"return the error of the verbs' write, from the function you give DieStamp.")

		_, err = check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.GrantWatch(role, 2) })
		check.True(t, "GrantWatch of an index the Role has no rule at should return an error.", err != nil,
			"a write through an index past the end of a list is an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 5: removing by index", func(t *testing.T) {
		r, err := check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.WithoutRule(role, 0) })
		check.NoError(t, "WithoutRule should succeed.", err)
		check.Todo(t, 5, r != nil)
		check.Equal(t, "The Role WithoutRule returns should have 1 rule.", r.Rules().Len(), 1,
			"Remove(i) removes the element at index i.")
		check.DeepEqual(t, "Its rule should be the one for deployments, which moved down to index 0.", r.Rules().At(0).Resources().Get(),
			[]string{"deployments", "replicasets"})

		_, err = check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.WithoutRule(check.Failing(role), 0) })
		check.Propagated(t, "When its write fails, WithoutRule should return the error.", err,
			"Remove is a write, so it returns an error: return it, from the function you give DieStamp.")

		_, err = check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.WithoutRule(role, 2) })
		check.True(t, "WithoutRule of an index the Role has no rule at should return an error.", err != nil,
			"Remove of an index past the end of a list is an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 6: setting a list of dies", func(t *testing.T) {
		read, err := dierbacv1.PolicyRuleBlank.DieStamp(func(m *dierbacv1.PolicyRuleDieMut) error {
			return errors.Join(m.Resources().SetValue("secrets"), m.Verbs().SetValue("get"))
		})
		dietesting.NoError(t, err)
		write, err := read.DieStamp(func(m *dierbacv1.PolicyRuleDieMut) error {
			return m.Verbs().SetValue("update")
		})
		dietesting.NoError(t, err)
		r, err := check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.WithRules(role, read, write) })
		check.NoError(t, "WithRules should succeed.", err)
		check.Todo(t, 6, r != nil)
		check.Equal(t, "The Role WithRules returns should have 2 rules.", r.Rules().Len(), 2,
			"Set(items...) takes dies of the element's type, and sets the list to copies of them.")
		check.DeepEqual(t, "Its first rule should get.", r.Rules().At(0).Verbs().Get(), []string{"get"})
		check.DeepEqual(t, "Its second rule should update.", r.Rules().At(1).Verbs().Get(), []string{"update"})

		_, err = check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.WithRules(check.Failing(role), read, write) })
		check.Propagated(t, "When its write fails, WithRules should return the error.", err,
			"Set is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 7: revoking a resource", func(t *testing.T) {
		role, err := dierbacv1.RoleBlank.DieStamp(func(m *dierbacv1.RoleDieMut) error {
			return m.Rules().SetValue(
				rbacv1.PolicyRule{Resources: []string{"configmaps"}, Verbs: []string{"get"}},
				rbacv1.PolicyRule{Resources: []string{"deployments", "configmaps"}, Verbs: []string{"list"}},
				rbacv1.PolicyRule{Resources: []string{"secrets"}, Verbs: []string{"get"}},
				rbacv1.PolicyRule{Resources: []string{"configmaps"}, Verbs: []string{"watch"}},
			)
		})
		dietesting.NoError(t, err)
		d, err := check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.Revoke(role, "configmaps") })
		check.NoError(t, "Revoke should succeed.", err)
		check.Todo(t, 7, d != nil)
		check.DeepEqual(t, "The Role Revoke returns should grant only deployments and secrets.", lists.Resources(d), []string{"deployments", "secrets"},
			"remove each rule whose only resource is configmaps with WithoutRule, of task 5, going from the last rule to the first, so the indexes still to come don't move.",
			"a rule that grants deployments too keeps them: write its resources without configmaps, through At(i).")
		if check.Equal(t, "The Role Revoke returns should have 2 rules.", d.Rules().Len(), 2) {
			check.DeepEqual(t, "The rule that granted deployments too should keep its verbs.", d.Rules().At(0).Verbs().Get(), []string{"list"})
			check.DeepEqual(t, "The rule of secrets should keep its verbs.", d.Rules().At(1).Verbs().Get(), []string{"get"})
		}
		check.Equal(t, "The Role given to Revoke should keep its 4 rules.", role.Rules().Len(), 4,
			"each of your functions returns a copy: carry on from what it returns.")

		_, err = check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.Revoke(check.Failing(role), "configmaps") })
		check.Propagated(t, "When removing a rule fails, Revoke should return the error.", err,
			"return the error WithoutRule returns, before going on.")
		rewriting := check.FailingAt(t, role, func(m *dierbacv1.RoleDieMut) *diefields.ListMut[string, diefields.Value[string], diefields.ValueMut[string]] {
			return m.Rules().At(1).Resources()
		})
		_, err = check.Call2(t, func() (*dierbacv1.RoleDie, error) { return lists.Revoke(rewriting, "configmaps") })
		check.Propagated(t, "When writing a rule's resources fails, Revoke should return the error.", err,
			"return the error of the stamp that writes the rule's resources, before going on.")
	})
}
