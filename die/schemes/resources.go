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

package schemes

import (
	"slices"
	"sync"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Resource is how the API server serves a kind's objects: by which names, in
// namespaces or of the cluster, and with which subresources. A die package
// registers its kinds', from their types' markers: +kubebuilder:resource's
// path and singular for its names, which are otherwise guessed from the
// kind, as client-gen and the API server's own resources name them;
// +genclient:nonNamespaced or +kubebuilder:resource:scope=Cluster for a kind
// of the cluster; and +k8s:supportsSubresource or +kubebuilder:subresource
// for its subresources, normalized as +die:resource and +die:subresource.
type Resource struct {
	// Plural is the resource's name, as in its path, such as deployments.
	Plural string
	// Singular is the resource's singular name, such as deployment.
	Singular string
	// Namespaced is whether the kind's objects are in namespaces, rather
	// than of the cluster.
	Namespaced bool
	// Subresources are the names of the subresources the kind's resource
	// serves, such as status, sorted.
	Subresources []string
	// Scale is where the values of the scale subresource are in the kind's
	// objects, for a kind whose resource serves one at paths of its own, as
	// a custom resource's +kubebuilder:subresource:scale says; a built-in
	// kind's are its .spec.replicas and .status.replicas, and the selector
	// of its .spec.selector.
	Scale *Scale
}

// Scale is where the values of a scale subresource are in an object, as
// JSON paths, such as .spec.replicas.
type Scale struct {
	SpecReplicasPath   string
	StatusReplicasPath string
	// LabelSelectorPath is of the selector, as a string, if the scale has
	// one.
	LabelSelectorPath string
}

// HasSubresource reports whether the resource serves a subresource.
func (r Resource) HasSubresource(name string) bool { return slices.Contains(r.Subresources, name) }

var resources = struct {
	sync.RWMutex
	m map[schema.GroupVersionKind]Resource
}{m: map[schema.GroupVersionKind]Resource{}}

// RegisterResources registers the resources of a group version's kinds, by
// kind. Die packages register their kinds' as they are initialized; a
// [Composite] has those of the kinds registered with it. A resource without
// names has its kind's guessed names. It returns true, so that a package
// variable can call it.
func RegisterResources(gv schema.GroupVersion, byKind map[string]Resource) bool {
	resources.Lock()
	defer resources.Unlock()
	for kind, r := range byKind {
		resources.m[gv.WithKind(kind)] = r.Named(gv.WithKind(kind))
	}
	return true
}

// Named returns the resource with names, its own or else those guessed from
// a kind, and its subresources sorted.
func (r Resource) Named(gvk schema.GroupVersionKind) Resource {
	plural, singular := meta.UnsafeGuessKindToResource(gvk)
	if r.Plural == "" {
		r.Plural = plural.Resource
	}
	if r.Singular == "" {
		r.Singular = singular.Resource
	}
	r.Subresources = slices.Sorted(slices.Values(r.Subresources))
	return r
}

// Resource returns how the API server serves a kind's objects, for a kind
// registered with the composite scheme, in any category, whose resource is
// registered, as a die package's are.
func (cs *Composite) Resource(gvk schema.GroupVersionKind) (Resource, bool) {
	if !cs.Recognizes(gvk) {
		return Resource{}, false
	}
	resources.RLock()
	defer resources.RUnlock()
	r, ok := resources.m[gvk]
	if ok {
		r.Subresources = slices.Clone(r.Subresources)
	}
	return r, ok
}

// RESTMapper returns a REST mapper of the kinds registered with the
// composite scheme whose resources are registered: each kind's resource, by
// its names, in namespaces or of the cluster. It is static: it knows the
// resources the scheme's die packages say the API server serves, not those
// a cluster does.
func (cs *Composite) RESTMapper() meta.RESTMapper {
	return MapperOf(cs.Resources())
}

// MapperOf returns a static REST mapper of kinds' resources.
func MapperOf(resources map[schema.GroupVersionKind]Resource) meta.RESTMapper {
	m := meta.NewDefaultRESTMapper(nil)
	for gvk, r := range resources {
		r = r.Named(gvk)
		scope := meta.RESTScopeRoot
		if r.Namespaced {
			scope = meta.RESTScopeNamespace
		}
		m.AddSpecific(gvk, gvk.GroupVersion().WithResource(r.Plural), gvk.GroupVersion().WithResource(r.Singular), scope)
	}
	return m
}

// Resources returns the resources of the kinds registered with the composite
// scheme whose resources are registered, by kind.
func (cs *Composite) Resources() map[schema.GroupVersionKind]Resource {
	out := map[schema.GroupVersionKind]Resource{}
	for _, c := range categories {
		for gvk := range cs.schemes[c].AllKnownTypes() {
			if _, ok := out[gvk]; ok {
				continue
			}
			if r, ok := cs.Resource(gvk); ok {
				out[gvk] = r
			}
		}
	}
	return out
}
