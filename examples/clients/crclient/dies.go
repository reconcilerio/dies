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

package crclient

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8sdynamic "k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/v2/die/lists"
	"reconciler.io/dies/v2/die/schemes"
)

// DiesClient returns a dies client of a manager, beside its
// controller-runtime client, both of the manager's informers: a controller
// reconciles with dies, or with Go types, or both, reading what its
// watches cache.
//
//	dies, err := crclient.DiesClient(mgr, schemes.Default())
//	deployments := client.For[*dieappsv1.DeploymentDieMut](dies)
//
// Of a manager of dies, [NewManager], it's the dies cache's client. Of any
// other manager, with controller-runtime's own cache, it reads from that
// cache, of the same informers as the manager's client and controllers:
// of a kind's Go type of the manager's scheme, if it has one, converted,
// and otherwise as unstructured objects, or metadata only, as a
// controller-runtime client reads them; and it writes, and watches, by a
// dies client of the manager's config, REST mapper and HTTP client.
func DiesClient(mgr manager.Manager, scheme *schemes.Composite) (client.Client, error) {
	if c, ok := mgr.GetCache().(*Cache); ok {
		return c.Dies(), nil
	}
	cfg := rest.CopyConfig(mgr.GetConfig())
	cfg.ContentType = runtime.ContentTypeJSON
	dyn, err := k8sdynamic.NewForConfigAndClient(cfg, mgr.GetHTTPClient())
	if err != nil {
		return nil, err
	}
	engine := dynamic.New(dyn, mgr.GetRESTMapper(), scheme, dynamic.WithRESTConfig(cfg))
	return CachedReads(engine, mgr.GetCache(), mgr.GetScheme()), nil
}

// CachedReads returns a dies client that reads from a controller-runtime
// cache, or any reader, as [DiesClient] does of a manager's: of the Go
// types of a scheme, converted, as the cache's informers hold them. Reads
// the cache can't serve, uncached, and all other calls, are the engine's.
func CachedReads(engine client.Client, cache crclient.Reader, types *runtime.Scheme) client.Client {
	return &cachedReads{Client: engine, cache: cache, types: types}
}

type cachedReads struct {
	client.Client
	cache crclient.Reader
	types *runtime.Scheme
}

// Untyped returns the client itself, so that its typed clients read from
// the cache.
func (c *cachedReads) Untyped() client.Client { return c }

// Unwrap returns the engine, whose capabilities, such as discovery, are
// the client's.
func (c *cachedReads) Unwrap() client.Client { return c.Client }

// object returns an object of a kind the cache reads into: its Go type, of
// the scheme, metadata only, or unstructured.
func (c *cachedReads) object(gvk schema.GroupVersionKind, metadata bool) crclient.Object {
	if metadata {
		m := &metav1.PartialObjectMetadata{}
		m.SetGroupVersionKind(gvk)
		return m
	}
	if c.types != nil && c.types.Recognizes(gvk) {
		if o, err := c.types.New(gvk); err == nil {
			if obj, ok := o.(crclient.Object); ok {
				return obj
			}
		}
	}
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(gvk)
	return u
}

// list returns a list of a kind the cache lists into, as object.
func (c *cachedReads) list(gvk schema.GroupVersionKind, metadata bool) crclient.ObjectList {
	lgvk := gvk.GroupVersion().WithKind(gvk.Kind + "List")
	if metadata {
		l := &metav1.PartialObjectMetadataList{}
		l.SetGroupVersionKind(lgvk)
		return l
	}
	if c.types != nil && c.types.Recognizes(lgvk) {
		if o, err := c.types.New(lgvk); err == nil {
			if l, ok := o.(crclient.ObjectList); ok {
				return l
			}
		}
	}
	l := &unstructured.UnstructuredList{}
	l.SetGroupVersionKind(lgvk)
	return l
}

// unstructuredOf returns an object the cache read as an unstructured object
// of its kind.
func unstructuredOf(obj runtime.Object, gvk schema.GroupVersionKind) (*unstructured.Unstructured, error) {
	if u, ok := obj.(*unstructured.Unstructured); ok {
		return u, nil
	}
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: content}
	// the cache's typed objects have no type metadata
	u.SetGroupVersionKind(gvk)
	return u, nil
}

func (c *cachedReads) Get(ctx context.Context, key client.ObjectKey, opts ...client.GetOption) (*unstructured.Unstructured, error) {
	o := client.ApplyGetOptions(opts...)
	if o.Uncached || o.GVK.Empty() {
		return c.Client.Get(ctx, key, opts...)
	}
	obj := c.object(o.GVK, o.MetadataOnly)
	if err := c.cache.Get(ctx, key, obj); err != nil {
		return nil, err
	}
	return unstructuredOf(obj, o.GVK)
}

func (c *cachedReads) List(ctx context.Context, opts ...client.ListOption) (*lists.List[*unstructured.Unstructured], error) {
	o := client.ApplyListOptions(opts...)
	// a page, or a list of a resource version, is the server's
	if o.Uncached || o.GVK.Empty() || o.Limit > 0 || o.Continue != "" {
		return c.Client.List(ctx, opts...)
	}
	lopts := &crclient.ListOptions{Namespace: o.Namespace}
	if o.LabelSelector != "" {
		sel, err := labels.Parse(o.LabelSelector)
		if err != nil {
			return nil, err
		}
		lopts.LabelSelector = sel
	}
	if o.FieldSelector != "" {
		sel, err := fields.ParseSelector(o.FieldSelector)
		if err != nil {
			return nil, err
		}
		lopts.FieldSelector = sel
	}
	l := c.list(o.GVK, o.MetadataOnly)
	if err := c.cache.List(ctx, l, lopts); err != nil {
		return nil, err
	}
	items, err := metaItems(l)
	if err != nil {
		return nil, err
	}
	out := &lists.List[*unstructured.Unstructured]{}
	out.SetGroupVersionKind(o.GVK.GroupVersion().WithKind(o.GVK.Kind + "List"))
	out.SetResourceVersion(l.GetResourceVersion())
	for _, item := range items {
		u, err := unstructuredOf(item, o.GVK)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, u)
	}
	return out, nil
}

// metaItems returns a list's items.
func metaItems(l crclient.ObjectList) ([]runtime.Object, error) {
	if ul, ok := l.(*unstructured.UnstructuredList); ok {
		out := make([]runtime.Object, len(ul.Items))
		for i := range ul.Items {
			out[i] = &ul.Items[i]
		}
		return out, nil
	}
	items, err := meta.ExtractList(l)
	if err != nil {
		return nil, fmt.Errorf("crclient: listing %T: %w", l, err)
	}
	return items, nil
}
