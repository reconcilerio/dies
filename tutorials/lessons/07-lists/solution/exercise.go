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

package lists

import (
	"slices"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dierbacv1 "reconciler.io/dies/apis/v2/rbac/v1"
)

// WithArgs returns a copy of a Deployment whose app container runs with
// args, in place of any it had.
func WithArgs(d *dieappsv1.DeploymentDie, args ...string) (*dieappsv1.DeploymentDie, error) {
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Template().Spec().Containers().At("app").Args().SetValue(args...)
	})
}

// Verbose returns a copy of a Deployment whose app container's args end
// with --verbose.
func Verbose(d *dieappsv1.DeploymentDie) (*dieappsv1.DeploymentDie, error) {
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Template().Spec().Containers().At("app").Args().AppendValue("--verbose")
	})
}

// Resources returns the resources of each of a Role's rules, in order.
func Resources(role *dierbacv1.RoleDie) []string {
	var resources []string
	for _, rule := range role.Rules().All() {
		resources = append(resources, rule.Resources().Get()...)
	}
	return resources
}

// GrantWatch returns a copy of a Role whose rule at an index may also watch.
func GrantWatch(role *dierbacv1.RoleDie, i int) (*dierbacv1.RoleDie, error) {
	return role.DieStampE(func(m *dierbacv1.RoleDieMut) error {
		return m.Rules().At(i).Verbs().AppendValue("watch")
	})
}

// WithoutRule returns a copy of a Role without its rule at an index.
func WithoutRule(role *dierbacv1.RoleDie, i int) (*dierbacv1.RoleDie, error) {
	return role.DieStampE(func(m *dierbacv1.RoleDieMut) error {
		return m.Rules().Remove(i)
	})
}

// WithRules returns a copy of a Role with two rules, in place of any it had.
func WithRules(role *dierbacv1.RoleDie, read, write *dierbacv1.PolicyRuleDie) (*dierbacv1.RoleDie, error) {
	return role.DieStampE(func(m *dierbacv1.RoleDieMut) error {
		return m.Rules().Set(read, write)
	})
}

// Revoke returns a copy of a Role without access to a resource: rules that
// grant only it are removed, and others no longer list it.
func Revoke(role *dierbacv1.RoleDie, resource string) (*dierbacv1.RoleDie, error) {
	for i := role.Rules().Len() - 1; i >= 0; i-- {
		resources := role.Rules().At(i).Resources().Get()
		if !slices.Contains(resources, resource) {
			continue
		}
		var err error
		rest := slices.DeleteFunc(slices.Clone(resources), func(r string) bool { return r == resource })
		if len(rest) == 0 {
			role, err = WithoutRule(role, i)
		} else {
			role, err = role.DieStampE(func(m *dierbacv1.RoleDieMut) error {
				return m.Rules().At(i).Resources().SetValue(rest...)
			})
		}
		if err != nil {
			return nil, err
		}
	}
	return role, nil
}
