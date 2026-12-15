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

package fake_test

import (
	"errors"
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	dieapiextensionsv1 "reconciler.io/dies/apis/v2/apiextensions/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	dierbacv1 "reconciler.io/dies/apis/v2/rbac/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func scheme(t *testing.T) *schemes.Composite {
	t.Helper()
	cs := schemes.NewComposite()
	dietesting.NoError(t, schemes.NewBuilder(diecorev1.SchemeBuilder.Add, dieapiextensionsv1.SchemeBuilder.Add, dierbacv1.SchemeBuilder.Add).AddToComposite(cs))
	return cs
}

// pod is a pod die of a name, in the default namespace.
func pod(t *testing.T, name string, fns ...func(*diecorev1.PodDieMut) error) *diecorev1.PodDie {
	t.Helper()
	d, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		if err := errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set(name),
		); err != nil {
			return err
		}
		for _, fn := range fns {
			if err := fn(m); err != nil {
				return err
			}
		}
		return nil
	})
	dietesting.NoError(t, err)
	return d
}

// ac is a die's intent as an apply configuration.
func ac(d die.Die, scopes ...die.Scope) runtime.ApplyConfiguration {
	return die.MustReleaseApplyConfiguration(d, scopes...)
}

func managers(obj metav1.Object) []string {
	var out []string
	for _, f := range obj.GetManagedFields() {
		out = append(out, f.Manager)
	}
	slices.Sort(out)
	return out
}
