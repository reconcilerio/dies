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

package schemes_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	dieapiextensionsv1 "reconciler.io/dies/apis/v2/apiextensions/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	dienetworkingv1 "reconciler.io/dies/apis/v2/networking/v1"
	dierbacv1 "reconciler.io/dies/apis/v2/rbac/v1"
	"reconciler.io/dies/v2/die/schemes"
)

// groups is a builder of the group versions the tests use, as a program's
// would be.
var groups = schemes.NewBuilder(diecorev1.SchemeBuilder.Add, dieappsv1.SchemeBuilder.Add, dieapiextensionsv1.SchemeBuilder.Add, dienetworkingv1.SchemeBuilder.Add, dierbacv1.SchemeBuilder.Add)

var deployment = schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}

func composite(t *testing.T) *schemes.Composite {
	t.Helper()
	cs := schemes.NewComposite()
	if err := groups.AddToComposite(cs); err != nil {
		t.Fatal(err)
	}
	return cs
}

// A kind has a type of each category, each in its own scheme.
func TestCompositeNewForOfEachCategory(t *testing.T) {
	cs := composite(t)
	for c, want := range map[schemes.Category]runtime.Object{
		schemes.Types:   &appsv1.Deployment{},
		schemes.Dies:    &dieappsv1.DeploymentDie{},
		schemes.DieMuts: &dieappsv1.DeploymentDieMut{},
	} {
		got, err := cs.NewFor(deployment, c)
		if err != nil {
			t.Fatalf("%s: %v", c, err)
		}
		if reflect.TypeOf(got) != reflect.TypeOf(want) {
			t.Errorf("%s: new %T, want %T", c, got, want)
		}
		if typ, ok := cs.TypeOf(deployment, c); !ok || typ != reflect.TypeOf(want).Elem() {
			t.Errorf("%s: type %v, want %v", c, typ, reflect.TypeOf(want).Elem())
		}
	}
	// a list is of the category of its items
	list := deployment.GroupVersion().WithKind("DeploymentList")
	for c, want := range map[schemes.Category]reflect.Type{
		schemes.Types:   reflect.TypeFor[appsv1.DeploymentList](),
		schemes.Dies:    reflect.TypeFor[dieappsv1.DeploymentListDie](),
		schemes.DieMuts: reflect.TypeFor[dieappsv1.DeploymentListDieMut](),
	} {
		if typ, ok := cs.TypeOf(list, c); !ok || typ != want {
			t.Errorf("%s: list type %v, want %v", c, typ, want)
		}
	}
	if _, err := cs.NewFor(deployment, schemes.Category(7)); !errors.Is(err, schemes.ErrCategory) {
		t.Errorf("error %v, want ErrCategory", err)
	}
	if _, ok := cs.TypeOf(deployment, schemes.Category(-1)); ok {
		t.Error("a type of a category that isn't one")
	}
}

// An object of any category has its kind, and the scheme it is registered
// in, which a client of that type takes.
func TestCompositeSchemeFor(t *testing.T) {
	cs := composite(t)
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(deployment)
	for _, tc := range []struct {
		name string
		obj  runtime.Object
		c    schemes.Category
		kind schema.GroupVersionKind
	}{
		{"a type", &appsv1.Deployment{}, schemes.Types, deployment},
		{"an immutable die", dieappsv1.DeploymentDieBlank, schemes.Dies, deployment},
		{"a mutable die", dieappsv1.DeploymentDieBlank.DieMutable(), schemes.DieMuts, deployment},
		{"a list of immutable dies", dieappsv1.NewDeploymentListDie(), schemes.Dies, deployment.GroupVersion().WithKind("DeploymentList")},
		{"a list of mutable dies", dieappsv1.NewDeploymentListDieMut(), schemes.DieMuts, deployment.GroupVersion().WithKind("DeploymentList")},
		{"a meta type", &metav1.Status{}, schemes.Types, schema.GroupVersionKind{Version: "v1", Kind: "Status"}},
		{"an unstructured object", u, schemes.Types, deployment},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c, err := cs.SchemeFor(tc.obj)
			if err != nil {
				t.Fatal(err)
			}
			if c != tc.c || s != cs.Scheme(tc.c) {
				t.Errorf("category %s, want %s", c, tc.c)
			}
			kinds, _, err := cs.ObjectKinds(tc.obj)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(kinds, tc.kind) {
				t.Errorf("kinds %v, want %v", kinds, tc.kind)
			}
			// the scheme alone knows the object, as a client would ask it
			if _, _, err := s.ObjectKinds(tc.obj); err != nil {
				t.Errorf("the scheme for the object doesn't know it: %v", err)
			}
		})
	}

	if _, _, err := cs.SchemeFor(&dieappsv1.DeploymentList{}); err != nil {
		t.Errorf("an upstream list: %v", err)
	}
	if _, _, err := cs.ObjectKinds(&unregistered{}); err == nil || !runtime.IsNotRegisteredError(err) {
		t.Errorf("error %v, want not registered", err)
	}
	if !cs.Recognizes(deployment) || cs.Recognizes(schema.GroupVersionKind{Group: "example.dev", Version: "v1", Kind: "Widget"}) {
		t.Error("Recognizes is wrong")
	}
}

// unregistered is an object no scheme has.
type unregistered struct{ metav1.TypeMeta }

func (u *unregistered) DeepCopyObject() runtime.Object { c := *u; return &c }

// A builder registers one category with a scheme, as a runtime.Scheme's
// AddToScheme does; AddToScheme itself registers the mutable dies, as
// before.
func TestBuilderAddsACategory(t *testing.T) {
	for c, want := range map[schemes.Category]reflect.Type{
		schemes.Types:   reflect.TypeFor[appsv1.Deployment](),
		schemes.Dies:    reflect.TypeFor[dieappsv1.DeploymentDie](),
		schemes.DieMuts: reflect.TypeFor[dieappsv1.DeploymentDieMut](),
	} {
		s := runtime.NewScheme()
		if err := groups.AddToSchemeAs(c)(s); err != nil {
			t.Fatal(err)
		}
		if got := s.AllKnownTypes()[deployment]; got != want {
			t.Errorf("%s: %v, want %v", c, got, want)
		}
	}
	s := runtime.NewScheme()
	if err := groups.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if got := s.AllKnownTypes()[deployment]; got != reflect.TypeFor[dieappsv1.DeploymentDieMut]() {
		t.Errorf("AddToScheme registers %v, want the mutable die", got)
	}

	// a builder of builders, as a group's is of its versions'
	var b schemes.Builder
	b.Register(dieappsv1.SchemeBuilder.Add)
	cs := schemes.NewComposite()
	if err := b.AddToComposite(cs); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.NewFor(deployment, schemes.Dies); err != nil {
		t.Error(err)
	}
	if err := b.Add(runtime.NewScheme(), schemes.Category(3)); !errors.Is(err, schemes.ErrCategory) {
		t.Errorf("error %v, want ErrCategory", err)
	}
}

// A die package registers how its kinds are served, which a composite scheme
// says of the kinds registered with it.
func TestCompositeResource(t *testing.T) {
	cs := composite(t)
	for gvk, want := range map[schema.GroupVersionKind]schemes.Resource{
		deployment:                         {Plural: "deployments", Singular: "deployment", Namespaced: true, Subresources: []string{"scale", "status"}},
		{Version: "v1", Kind: "Namespace"}: {Plural: "namespaces", Singular: "namespace", Subresources: []string{"finalize", "status"}},
		{Version: "v1", Kind: "Endpoints"}: {Plural: "endpoints", Singular: "endpoints", Namespaced: true},
		{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRole"}:         {Plural: "clusterroles", Singular: "clusterrole"},
		{Group: "apiextensions.k8s.io", Version: "v1", Kind: "CustomResourceDefinition"}: {Plural: "customresourcedefinitions", Singular: "customresourcedefinition", Subresources: []string{"status"}},
	} {
		got, ok := cs.Resource(gvk)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: resource %+v, %v; want %+v", gvk, got, ok, want)
		}
	}
	if r, _ := cs.Resource(deployment); !r.HasSubresource("scale") {
		t.Error("a deployment has no scale subresource")
	}
	// not of a list, nor of a kind the composite doesn't have
	if _, ok := cs.Resource(deployment.GroupVersion().WithKind("DeploymentList")); ok {
		t.Error("a list has a resource")
	}
	if _, ok := schemes.NewComposite().Resource(deployment); ok {
		t.Error("an empty composite has a resource")
	}
	if got := cs.Resources()[deployment]; !got.Namespaced {
		t.Errorf("resources %+v", got)
	}
}

// A composite scheme's REST mapper maps its kinds to their resources, by
// their names, plural and singular, in their scope.
func TestCompositeRESTMapper(t *testing.T) {
	m := composite(t).RESTMapper()
	for gvk, want := range map[schema.GroupVersionKind]struct {
		resource   string
		namespaced bool
	}{
		deployment:                         {"deployments", true},
		{Version: "v1", Kind: "Endpoints"}: {"endpoints", true},
		{Group: "networking.k8s.io", Version: "v1", Kind: "IngressClass"}: {"ingressclasses", false},
	} {
		got, err := m.RESTMapping(gvk.GroupKind(), gvk.Version)
		if err != nil {
			t.Errorf("%s: %v", gvk, err)
			continue
		}
		if got.Resource.Resource != want.resource || (got.Scope.Name() == meta.RESTScopeNameNamespace) != want.namespaced {
			t.Errorf("%s: %s, %s", gvk, got.Resource, got.Scope.Name())
		}
	}
	// a resource is found by its singular name too
	if gvk, err := m.KindFor(deployment.GroupVersion().WithResource("deployment")); err != nil || gvk != deployment {
		t.Errorf("by its singular name: %s, %v", gvk, err)
	}
}

// A resource registered without names has its kind's guessed names; one
// with names, such as a custom resource's from +kubebuilder:resource, keeps
// them.
func TestResourceNames(t *testing.T) {
	gv := schema.GroupVersion{Group: "names.example.dev", Version: "v1"}
	schemes.RegisterResources(gv, map[string]schemes.Resource{
		"Policy":   {Namespaced: true},
		"Sprocket": {Plural: "sprocketry", Singular: "sprock"},
	})
	cs := schemes.NewComposite()
	cs.Scheme(schemes.Types).AddKnownTypeWithName(gv.WithKind("Policy"), &unstructured.Unstructured{})
	cs.Scheme(schemes.Types).AddKnownTypeWithName(gv.WithKind("Sprocket"), &unstructured.Unstructured{})
	for kind, want := range map[string][2]string{"Policy": {"policies", "policy"}, "Sprocket": {"sprocketry", "sprock"}} {
		r, ok := cs.Resource(gv.WithKind(kind))
		if !ok || r.Plural != want[0] || r.Singular != want[1] {
			t.Errorf("%s: %+v, %v; want %v", kind, r, ok, want)
		}
	}
	m, err := cs.RESTMapper().RESTMapping(schema.GroupKind{Group: gv.Group, Kind: "Sprocket"}, gv.Version)
	if err != nil || m.Resource.Resource != "sprocketry" || m.Scope.Name() != meta.RESTScopeNameRoot {
		t.Errorf("mapping %+v, %v", m, err)
	}
}
