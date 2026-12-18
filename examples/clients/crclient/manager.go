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
	"net/http"
	"sync"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	crcache "sigs.k8s.io/controller-runtime/pkg/cache"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	"reconciler.io/dies/client/v2"
	diecache "reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/v2/die/schemes"
)

// A controller-runtime manager of dies: its client and cache are a dies
// client's, so its controllers watch, and its reconcilers read and write,
// Go types, mutable dies and unstructured objects alike, without
// controller-runtime's typed clients:
//
//	mgr, err := crclient.NewManager(cfg, schemes.Default(), manager.Options{})
//	err = builder.ControllerManagedBy(mgr).
//		For(&dieappsv1.DeploymentDieMut{}).
//		Complete(reconciler)
//
// The manager's scheme is the composite scheme's of mutable dies, what its
// client decodes into, so its controllers, and the helpers that find an
// object's kind by it, such as controllerutil.SetControllerReference's, are
// of mutable dies: a runtime.Scheme has one Go type of a kind, so it can't
// have both a kind's Go type and its die. Its client, which finds kinds by
// the composite scheme, reads and writes Go types too. One dies client, of
// the cluster's config, is its REST mapper's, its cache's and its client's. Its client reads from the cache, as controller-runtime's
// does, except of the kinds its client options disable caching for, and of
// unstructured objects unless they say otherwise, and writes through the
// dies client.

// ManagerOption configures the dies of a manager.
type ManagerOption func(*managerConfig)

type managerConfig struct {
	scheme *schemes.Composite
	engine func(cfg *rest.Config) (client.Client, error)

	once sync.Once
	dies client.Client
	err  error
	// opts are the dies cache's options, of the manager's cache options
	opts []diecache.Option
}

// WithEngine makes the dies client of a manager of a function of its
// config, rather than a dynamic client of it, such as a fake's, for tests.
func WithEngine(fn func(cfg *rest.Config) (client.Client, error)) ManagerOption {
	return func(c *managerConfig) { c.engine = fn }
}

// WithCacheOptions gives the dies cache of a manager options, such as its
// indexes, beside those of the manager's cache options.
func WithCacheOptions(opts ...diecache.Option) ManagerOption {
	return func(c *managerConfig) { c.opts = append(c.opts, opts...) }
}

// NewManager returns a manager of a cluster's config whose client and cache
// are of dies: see [ManagerOptions]. Its config asks for JSON, as dies are
// JSON, of any of controller-runtime's own clients that might otherwise ask
// for protobuf of a built-in kind. Its API reader is the dies client's,
// uncached: see [WrapManager].
func NewManager(cfg *rest.Config, scheme *schemes.Composite, opts manager.Options, mopts ...ManagerOption) (manager.Manager, error) {
	cfg = rest.CopyConfig(cfg)
	cfg.ContentType = runtime.ContentTypeJSON
	cfg.AcceptContentTypes = runtime.ContentTypeJSON
	mgr, err := manager.New(cfg, ManagerOptions(scheme, opts, mopts...))
	if err != nil {
		return nil, err
	}
	return WrapManager(mgr), nil
}

// WrapManager returns a manager of dies, of [ManagerOptions], whose API
// reader, GetAPIReader, reads from the API server by its dies client,
// never its cache, as controller-runtime's does, but of any type its client
// reads: controller-runtime makes its own API reader, of its own client of
// the manager's scheme, which a manager's options can't change, so it would
// read only mutable dies and unstructured objects, of the cluster, never of
// an engine given WithEngine. A manager of another cache is returned as it
// is. [NewManager] wraps the manager it makes.
func WrapManager(mgr manager.Manager) manager.Manager {
	c, ok := mgr.GetCache().(*Cache)
	if !ok {
		return mgr
	}
	return &diesManager{Manager: mgr, apiReader: apiReader{New(c.Dies().Unwrap())}}
}

// diesManager is a manager of dies, of the dies client's API reader.
type diesManager struct {
	manager.Manager
	apiReader crclient.Reader
}

func (m *diesManager) GetAPIReader() crclient.Reader { return m.apiReader }

// apiReader reads from the API server, never a cache, by a dies client.
type apiReader struct{ c *Client }

func (r apiReader) Get(ctx context.Context, key crclient.ObjectKey, obj crclient.Object, opts ...crclient.GetOption) error {
	extra := []client.GetOption{client.Uncached}
	if client.IsMetadataOnly(obj) {
		extra = append(extra, client.MetadataOnly)
	}
	return r.c.get(ctx, key, obj, extra, opts...)
}

func (r apiReader) List(ctx context.Context, list crclient.ObjectList, opts ...crclient.ListOption) error {
	extra := []client.ListOption{client.Uncached}
	if proto, err := r.c.itemOf(list); err == nil && client.IsMetadataOnly(proto) {
		extra = append(extra, client.MetadataOnly)
	}
	return r.c.list(ctx, list, extra, opts...)
}

// ManagerOptions returns a manager's options of dies: its scheme, of the
// composite scheme's mutable dies, and its REST mapper, cache and client,
// those of a dies client of the cluster's config.
func ManagerOptions(scheme *schemes.Composite, opts manager.Options, mopts ...ManagerOption) manager.Options {
	mc := &managerConfig{scheme: scheme, engine: func(cfg *rest.Config) (client.Client, error) {
		cfg = rest.CopyConfig(cfg)
		cfg.ContentType = runtime.ContentTypeJSON
		return dynamic.NewForConfig(cfg, scheme)
	}}
	for _, o := range mopts {
		o(mc)
	}
	opts.Scheme = scheme.Scheme(schemes.DieMuts)
	opts.MapperProvider = func(cfg *rest.Config, _ *http.Client) (meta.RESTMapperWithContext, error) {
		dies, err := mc.client(cfg)
		if err != nil {
			return nil, err
		}
		return restMapperOf(dies.RESTMapper()), nil
	}
	opts.NewCache = func(cfg *rest.Config, copts crcache.Options) (crcache.Cache, error) {
		dies, err := mc.client(cfg)
		if err != nil {
			return nil, err
		}
		dopts, err := CacheOptions(dies, copts)
		if err != nil {
			return nil, err
		}
		return NewCache(diecache.New(dies, append(mc.opts, dopts...)...), copts)
	}
	opts.NewClient = func(cfg *rest.Config, copts crclient.Options) (crclient.Client, error) {
		dies, err := mc.client(cfg)
		if err != nil {
			return nil, err
		}
		return newManagerClient(dies, copts)
	}
	return opts
}

// client returns the manager's dies client, made once.
func (mc *managerConfig) client(cfg *rest.Config) (client.Client, error) {
	mc.once.Do(func() { mc.dies, mc.err = mc.engine(cfg) })
	return mc.dies, mc.err
}

// managerClient is a manager's client: it reads from the cache, unless
// told not to, and otherwise is the dies client's.
type managerClient struct {
	*Client
	cache        crclient.Reader
	uncached     map[schema.GroupVersionKind]bool
	unstructured bool
}

func newManagerClient(dies client.Client, copts crclient.Options) (crclient.Client, error) {
	mc := &managerClient{Client: New(dies), uncached: map[schema.GroupVersionKind]bool{}}
	if copts.Cache == nil || copts.Cache.Reader == nil {
		return mc.Client, nil
	}
	mc.cache, mc.unstructured = copts.Cache.Reader, copts.Cache.Unstructured
	for _, obj := range copts.Cache.DisableFor {
		gvk, err := mc.GroupVersionKindFor(obj)
		if err != nil {
			return nil, err
		}
		mc.uncached[gvk] = true
	}
	// writes are of the dies client, rather than the cache's
	if c, ok := copts.Cache.Reader.(*Cache); ok {
		mc.Client = New(c.Dies())
	}
	return mc, nil
}

// cached reports whether reads of an object are of the cache.
func (c *managerClient) cached(obj runtime.Object) bool {
	if _, ok := obj.(runtime.Unstructured); ok && !c.unstructured {
		return false
	}
	gvk, err := c.GroupVersionKindFor(obj)
	return err == nil && !c.uncached[gvk]
}

func (c *managerClient) Get(ctx context.Context, key crclient.ObjectKey, obj crclient.Object, opts ...crclient.GetOption) error {
	if c.cached(obj) {
		return c.cache.Get(ctx, key, obj, opts...)
	}
	return c.get(ctx, key, obj, []client.GetOption{client.Uncached}, opts...)
}

func (c *managerClient) List(ctx context.Context, list crclient.ObjectList, opts ...crclient.ListOption) error {
	proto, err := c.itemOf(list)
	if err != nil {
		return err
	}
	if _, ok := list.(*unstructured.UnstructuredList); ok && !c.unstructured {
		return c.list(ctx, list, []client.ListOption{client.Uncached}, opts...)
	}
	if c.cached(proto) {
		return c.cache.List(ctx, list, opts...)
	}
	return c.list(ctx, list, []client.ListOption{client.Uncached}, opts...)
}
