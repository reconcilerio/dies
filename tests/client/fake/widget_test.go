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
	"context"
	"errors"
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	examplewidgetv1 "reconciler.io/dies/examples/widget/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Every object die releases an apply configuration: of its kind's type, or
// a die.ApplyConfiguration for a kind without one, such as a custom
// resource's.
func TestApplyCustomKind(t *testing.T) {
	ctx := context.Background()
	cs := scheme(t)
	dietesting.NoError(t, examplewidgetv1.SchemeBuilder.AddToComposite(cs))
	widgets := client.For[*examplewidgetv1.WidgetDie](fake.New(cs))

	widget, err := examplewidgetv1.WidgetBlank.DieStamp(func(m *examplewidgetv1.WidgetDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("web"),
			m.Spec().Ports().At("http").Port().Set(8080),
			m.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.NoError(t, err)
	cfg := widget.DieMustReleaseApplyConfiguration()
	_ = (*die.ApplyConfigurationOf[*examplewidgetv1.WidgetDie])(cfg) // of the type it is
	got, err := widgets.Apply(ctx, cfg, client.FieldOwner("a"))
	dietesting.NoError(t, err)
	if port := got.Spec().Ports().At("http").Port().Get(); port != 8080 {
		t.Errorf("port %d", port)
	}
	if !slices.Equal(managers(got), []string{"a"}) {
		t.Errorf("managers %v", managers(got))
	}
	// and of a client of its mutable die
	mut, err := client.For[*examplewidgetv1.WidgetDieMut](widgets).Apply(ctx, widget.DieMutable().DieMustReleaseApplyConfiguration(), client.FieldOwner("a"))
	dietesting.NoError(t, err)
	if port := mut.Spec().Ports().At("http").Port().Get(); port != 8080 {
		t.Errorf("port %d", port)
	}
}

// A kind's scope and subresources are its resource's, of the composite
// scheme, as its die package registers them: no kind needs declaring.
func TestResources(t *testing.T) {
	cs := scheme(t)
	dietesting.NoError(t, examplewidgetv1.SchemeBuilder.AddToComposite(cs))
	c := fake.New(cs)
	for _, tc := range []struct {
		gvk        schema.GroupVersionKind
		namespaced bool
	}{
		{schema.GroupVersionKind{Version: "v1", Kind: "Pod"}, true},
		{schema.GroupVersionKind{Version: "v1", Kind: "Namespace"}, false},
		{schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRole"}, false},
		{schema.GroupVersionKind{Group: "apiextensions.k8s.io", Version: "v1", Kind: "CustomResourceDefinition"}, false},
		{examplewidgetv1.SchemeGroupVersion.WithKind("Widget"), true},
	} {
		m, err := c.RESTMapper().RESTMapping(tc.gvk.GroupKind(), tc.gvk.Version)
		if err != nil {
			t.Errorf("%s: %v", tc.gvk, err)
			continue
		}
		if got := m.Scope.Name() == meta.RESTScopeNameNamespace; got != tc.namespaced {
			t.Errorf("%s: namespaced %v, want %v", tc.gvk, got, tc.namespaced)
		}
	}
}
