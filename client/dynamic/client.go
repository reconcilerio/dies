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

// Package dynamic is a [client.Client] that sends requests by client-go's
// dynamic client: the untyped client, of unstructured objects, of which
// [client.For] and [client.ForKind] make typed clients.
package dynamic

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	k8sdynamic "k8s.io/client-go/dynamic"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/client-go/util/watchlist"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die/lists"
	"reconciler.io/dies/v2/die/schemes"
)

// New returns a client that sends requests by a client-go dynamic client,
// mapping kinds to resources by the mapper. Its typed clients find kinds,
// and convert objects, by the scheme, such as schemes.Default(), of the
// kinds of every die package imported.
func New(dyn k8sdynamic.Interface, mapper meta.RESTMapper, scheme *schemes.Composite, opts ...Option) client.Client {
	c := &dynamicClient{dyn: dyn, mapper: mapper, scheme: scheme}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Option configures a client.
type Option func(*dynamicClient)

// WithRESTConfig is the config of the cluster the dynamic client sends to,
// for requests it doesn't send, such as streams of reconciler.io/dies/client/v2/stream:
// a pod's logs, exec, attach and port forwarding, and proxies.
// [NewForConfig] sets it.
func WithRESTConfig(cfg *rest.Config) Option {
	return func(c *dynamicClient) { c.cfg = rest.CopyConfig(cfg) }
}

// WithDiscovery is the discovery client of the cluster, which
// client.DiscoveryOf returns. [NewForConfig] sets it.
func WithDiscovery(d discovery.DiscoveryInterface) Option {
	return func(c *dynamicClient) { c.disco = d }
}

// WithMetadata reads objects' metadata, of a read with
// [client.MetadataOnly], by a client-go metadata client, which the server
// sends only the metadata of. Without it, such a read is of the whole
// object, of which the client returns the metadata.
func WithMetadata(md metadata.Interface) Option {
	return func(c *dynamicClient) { c.md = md }
}

// NewForConfig returns a client of the cluster of a config, which maps kinds
// to resources by the cluster's discovery, rediscovering when a kind isn't
// found, such as a custom resource's just defined (see
// [NewRefreshingRESTMapper]), and logs the server's warnings by the logger
// of each request's context (see [WarningLogger]).
func NewForConfig(cfg *rest.Config, scheme *schemes.Composite) (client.Client, error) {
	cfg = logWarnings(cfg)
	dyn, err := k8sdynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dc, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	md, err := metadata.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	mapper := NewRefreshingRESTMapper(restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(dc)), time.Second)
	return New(dyn, mapper, scheme, WithMetadata(md), WithRESTConfig(cfg), WithDiscovery(dc)), nil
}

type dynamicClient struct {
	dyn    k8sdynamic.Interface
	md     metadata.Interface
	cfg    *rest.Config
	disco  discovery.DiscoveryInterface
	mapper meta.RESTMapper
	scheme *schemes.Composite
}

// RESTConfig returns the config of the cluster, if the client has one, for
// the requests it doesn't send, such as streams.
func (c *dynamicClient) RESTConfig() *rest.Config {
	if c.cfg == nil {
		return nil
	}
	return rest.CopyConfig(c.cfg)
}

// Discovery returns the cluster's discovery client, if the client has one.
func (c *dynamicClient) Discovery() discovery.DiscoveryInterface { return c.disco }

// IsWatchListSemanticsUnSupported reports whether the dynamic client
// doesn't stream lists, as client-go's fakes don't, for an informer's
// reflector, which then lists and watches.
func (c *dynamicClient) IsWatchListSemanticsUnSupported() bool {
	return watchlist.DoesClientNotSupportWatchListSemantics(c.dyn)
}

var _ client.Client = (*dynamicClient)(nil)

func (c *dynamicClient) Kind() schema.GroupVersionKind { return schema.GroupVersionKind{} }
func (c *dynamicClient) Untyped() client.Client        { return c }
func (c *dynamicClient) Scheme() *schemes.Composite    { return c.scheme }
func (c *dynamicClient) RESTMapper() meta.RESTMapper   { return c.mapper }

// resource returns the resource of a request's kind, in a namespace if it
// is namespaced.
func (c *dynamicClient) resource(gvk schema.GroupVersionKind, namespace string) (k8sdynamic.ResourceInterface, error) {
	if gvk.Empty() {
		return nil, fmt.Errorf("dynamic: a request needs a kind: give one with client.OfKind, or send it by a typed client of client.For or client.ForKind")
	}
	m, err := c.mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return nil, err
	}
	r := c.dyn.Resource(m.Resource)
	if m.Scope.Name() == meta.RESTScopeNameNamespace {
		return r.Namespace(namespace), nil
	}
	return r, nil
}

// body returns a copy of an object to send, of the request's kind, or its
// own.
func body(obj *unstructured.Unstructured, gvk schema.GroupVersionKind) (*unstructured.Unstructured, schema.GroupVersionKind, error) {
	if obj == nil {
		return nil, gvk, fmt.Errorf("dynamic: a nil object can't be sent")
	}
	u := obj.DeepCopy()
	if gvk.Empty() {
		gvk = u.GroupVersionKind()
	}
	u.SetGroupVersionKind(gvk)
	return u, gvk, nil
}

func (c *dynamicClient) Get(ctx context.Context, key client.ObjectKey, opts ...client.GetOption) (*unstructured.Unstructured, error) {
	return c.get(ctx, key, client.ApplyGetOptions(opts...))
}

func (c *dynamicClient) get(ctx context.Context, key client.ObjectKey, o client.GetOptions, subresources ...string) (*unstructured.Unstructured, error) {
	metadataOnly := o.MetadataOnly && len(subresources) == 0
	if metadataOnly && c.md != nil {
		r, err := c.metadataResource(o.GVK, key.Namespace)
		if err != nil {
			return nil, err
		}
		m, err := r.Get(ctx, key.Name, o.GetOptions)
		if err != nil {
			return nil, err
		}
		return fromMetadata(m, o.GVK)
	}
	r, err := c.resource(o.GVK, key.Namespace)
	if err != nil {
		return nil, err
	}
	u, err := r.Get(ctx, key.Name, o.GetOptions, subresources...)
	if err != nil || !metadataOnly {
		return u, err
	}
	return client.StripToMetadata(u), nil
}

func (c *dynamicClient) List(ctx context.Context, opts ...client.ListOption) (*lists.List[*unstructured.Unstructured], error) {
	o := client.ApplyListOptions(opts...)
	out := &lists.List[*unstructured.Unstructured]{}
	out.SetGroupVersionKind(o.GVK.GroupVersion().WithKind(o.GVK.Kind + "List"))
	if o.MetadataOnly && c.md != nil {
		r, err := c.metadataResource(o.GVK, o.Namespace)
		if err != nil {
			return nil, err
		}
		ml, err := r.List(ctx, o.ListOptions)
		if err != nil {
			return nil, err
		}
		out.ListMeta = ml.ListMeta
		out.Items = make([]*unstructured.Unstructured, len(ml.Items))
		for i := range ml.Items {
			if out.Items[i], err = fromMetadata(&ml.Items[i], o.GVK); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	r, err := c.resource(o.GVK, o.Namespace)
	if err != nil {
		return nil, err
	}
	ul, err := r.List(ctx, o.ListOptions)
	if err != nil {
		return nil, err
	}
	out.Items = make([]*unstructured.Unstructured, len(ul.Items))
	out.SetResourceVersion(ul.GetResourceVersion())
	out.SetContinue(ul.GetContinue())
	out.RemainingItemCount = ul.GetRemainingItemCount()
	for i := range ul.Items {
		out.Items[i] = &ul.Items[i]
		if o.MetadataOnly {
			out.Items[i] = client.StripToMetadata(out.Items[i])
		}
	}
	return out, nil
}

func (c *dynamicClient) Watch(ctx context.Context, opts ...client.ListOption) (client.Watcher[*unstructured.Unstructured], error) {
	o := client.ApplyListOptions(opts...)
	r, err := c.resource(o.GVK, o.Namespace)
	if err != nil {
		return nil, err
	}
	o.Watch = true
	if o.MetadataOnly && c.md != nil {
		mr, err := c.metadataResource(o.GVK, o.Namespace)
		if err != nil {
			return nil, err
		}
		w, err := mr.Watch(ctx, o.ListOptions)
		if err != nil {
			return nil, err
		}
		return watchOf(w, func(obj runtime.Object) (*unstructured.Unstructured, bool) {
			m, ok := obj.(*metav1.PartialObjectMetadata)
			if !ok {
				return nil, false
			}
			u, err := fromMetadata(m, o.GVK)
			return u, err == nil
		}), nil
	}
	w, err := r.Watch(ctx, o.ListOptions)
	if err != nil {
		return nil, err
	}
	return watchOf(w, func(obj runtime.Object) (*unstructured.Unstructured, bool) {
		u, ok := obj.(*unstructured.Unstructured)
		if ok && o.MetadataOnly {
			u = client.StripToMetadata(u)
		}
		return u, ok
	}), nil
}

// metadataResource returns the metadata client's resource of a request's
// kind, in a namespace if it is namespaced.
func (c *dynamicClient) metadataResource(gvk schema.GroupVersionKind, namespace string) (metadata.ResourceInterface, error) {
	if gvk.Empty() {
		return nil, fmt.Errorf("dynamic: a request needs a kind: give one with client.OfKind, or send it by a typed client of client.For or client.ForKind")
	}
	m, err := c.mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return nil, err
	}
	r := c.md.Resource(m.Resource)
	if m.Scope.Name() == meta.RESTScopeNameNamespace {
		return r.Namespace(namespace), nil
	}
	return r, nil
}

// fromMetadata returns an object's metadata as an unstructured object of
// its kind, as [StripToMetadata] returns it.
func fromMetadata(m *metav1.PartialObjectMetadata, gvk schema.GroupVersionKind) (*unstructured.Unstructured, error) {
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&m.ObjectMeta)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: map[string]any{"metadata": content}}
	u.SetGroupVersionKind(gvk)
	return u, nil
}

func (c *dynamicClient) Create(ctx context.Context, obj *unstructured.Unstructured, opts ...client.CreateOption) (*unstructured.Unstructured, error) {
	o := client.ApplyCreateOptions(opts...)
	u, gvk, err := body(obj, o.GVK)
	if err != nil {
		return nil, err
	}
	r, err := c.resource(gvk, u.GetNamespace())
	if err != nil {
		return nil, err
	}
	return r.Create(ctx, u, o.CreateOptions)
}

func (c *dynamicClient) Update(ctx context.Context, obj *unstructured.Unstructured, opts ...client.UpdateOption) (*unstructured.Unstructured, error) {
	return c.update(ctx, obj, client.ApplyUpdateOptions(opts...))
}

func (c *dynamicClient) update(ctx context.Context, obj *unstructured.Unstructured, o client.UpdateOptions, subresources ...string) (*unstructured.Unstructured, error) {
	u, gvk, err := body(obj, o.GVK)
	if err != nil {
		return nil, err
	}
	if o.RequireResourceVersion && u.GetResourceVersion() == "" {
		return nil, fmt.Errorf("dynamic: an update of %s %s/%s requires a resource version, as client.RequireResourceVersion says: read the object to update, or set its resource version", gvk, u.GetNamespace(), u.GetName())
	}
	r, err := c.resource(gvk, u.GetNamespace())
	if err != nil {
		return nil, err
	}
	return r.Update(ctx, u, o.UpdateOptions, subresources...)
}

func (c *dynamicClient) Patch(ctx context.Context, key client.ObjectKey, patch client.Patch, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	return c.patch(ctx, key, patch, client.ApplyPatchOptions(opts...))
}

func (c *dynamicClient) patch(ctx context.Context, key client.ObjectKey, patch client.Patch, o client.PatchOptions, subresources ...string) (*unstructured.Unstructured, error) {
	r, err := c.resource(o.GVK, key.Namespace)
	if err != nil {
		return nil, err
	}
	data, err := patch.Data()
	if err != nil {
		return nil, err
	}
	if data, err = client.LockPatch(patch.Type(), data, o.OptimisticLock); err != nil {
		return nil, err
	}
	return r.Patch(ctx, key.Name, patch.Type(), data, o.PatchOptions, subresources...)
}

func (c *dynamicClient) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	return c.apply(ctx, ac, client.ApplyPatchOptions(opts...), "")
}

// apply sends an apply configuration, as JSON, to the object of its kind,
// namespace and name, which must be the request's kind, if it has one.
func (c *dynamicClient) apply(ctx context.Context, ac runtime.ApplyConfiguration, o client.PatchOptions, subresource string) (*unstructured.Unstructured, error) {
	data, gvk, key, err := encodeApply(ac, o)
	if err != nil {
		return nil, err
	}
	if !o.GVK.Empty() && o.GVK != gvk {
		return nil, fmt.Errorf("dynamic: an apply configuration of %s can't be applied to %s", gvk, o.GVK)
	}
	r, err := c.resource(gvk, key.Namespace)
	if err != nil {
		return nil, err
	}
	return sendApply(ctx, r, key.Name, ac, data, o, subresource)
}

// encodeApply returns an apply configuration as JSON, and its kind and key.
func encodeApply(ac runtime.ApplyConfiguration, o client.PatchOptions) ([]byte, schema.GroupVersionKind, client.ObjectKey, error) {
	if o.FieldManager == "" {
		return nil, schema.GroupVersionKind{}, client.ObjectKey{}, fmt.Errorf("dynamic: an apply requires a field owner, such as client.FieldOwner(%q)", "my-controller")
	}
	data, err := json.Marshal(ac)
	if err != nil {
		return nil, schema.GroupVersionKind{}, client.ObjectKey{}, fmt.Errorf("dynamic: encoding a %T: %w", ac, err)
	}
	var id struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(data, &id); err != nil {
		return nil, schema.GroupVersionKind{}, client.ObjectKey{}, fmt.Errorf("dynamic: decoding the identity of a %T: %w", ac, err)
	}
	gvk := schema.FromAPIVersionAndKind(id.APIVersion, id.Kind)
	if gvk.Kind == "" || gvk.Version == "" {
		return nil, gvk, client.ObjectKey{}, fmt.Errorf("dynamic: an apply configuration needs an apiVersion and kind, not %q", gvk)
	}
	return data, gvk, client.ObjectKey{Namespace: id.Metadata.Namespace, Name: id.Metadata.Name}, nil
}

// sendApply sends an apply's data, and decodes the result into the
// configuration, if it keeps one, as a die's does, for its Applied.
func sendApply(ctx context.Context, r k8sdynamic.ResourceInterface, name string, ac runtime.ApplyConfiguration, data []byte, o client.PatchOptions, subresource string) (*unstructured.Unstructured, error) {
	if name == "" {
		return nil, fmt.Errorf("dynamic: an apply configuration needs a name")
	}
	data, err := client.LockPatch(types.ApplyPatchType, data, o.OptimisticLock)
	if err != nil {
		return nil, err
	}
	var subresources []string
	if subresource != "" {
		subresources = []string{subresource}
	}
	u, err := r.Patch(ctx, name, types.ApplyPatchType, data, o.PatchOptions, subresources...)
	if err != nil {
		return nil, err
	}
	result, err := u.MarshalJSON()
	if err != nil {
		return nil, err
	}
	if err := client.DecodeApplyResult(ac, result); err != nil {
		return nil, err
	}
	return u, nil
}

func (c *dynamicClient) Delete(ctx context.Context, key client.ObjectKey, opts ...client.DeleteOption) error {
	o := client.ApplyDeleteOptions(opts...)
	r, err := c.resource(o.GVK, key.Namespace)
	if err != nil {
		return err
	}
	return r.Delete(ctx, key.Name, o.DeleteOptions)
}

func (c *dynamicClient) DeleteAllOf(ctx context.Context, opts ...client.DeleteAllOfOption) error {
	o := client.ApplyDeleteAllOfOptions(opts...)
	r, err := c.resource(o.GVK, o.Namespace)
	if err != nil {
		return err
	}
	return r.DeleteCollection(ctx, o.DeleteOptions, o.ListOptions.ListOptions)
}

func (c *dynamicClient) SubResource(subresource string) client.SubResourceClient {
	return &dynamicSubResourceClient{c: c, subresource: subresource}
}

type dynamicSubResourceClient struct {
	c           *dynamicClient
	subresource string
}

func (s *dynamicSubResourceClient) Get(ctx context.Context, key client.ObjectKey, opts ...client.GetOption) (*unstructured.Unstructured, error) {
	return s.c.get(ctx, key, client.ApplyGetOptions(opts...), s.subresource)
}

func (s *dynamicSubResourceClient) Update(ctx context.Context, obj *unstructured.Unstructured, opts ...client.UpdateOption) (*unstructured.Unstructured, error) {
	return s.c.update(ctx, obj, client.ApplyUpdateOptions(opts...), s.subresource)
}

func (s *dynamicSubResourceClient) Patch(ctx context.Context, key client.ObjectKey, patch client.Patch, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	return s.c.patch(ctx, key, client.PatchFor(patch, s.subresource), client.ApplyPatchOptions(opts...), s.subresource)
}

func (s *dynamicSubResourceClient) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	return s.c.apply(ctx, ac, client.ApplyPatchOptions(opts...), s.subresource)
}

func (s *dynamicSubResourceClient) Bodies() client.SubResourceBodyClient {
	return &dynamicBodyClient{c: s.c, subresource: s.subresource}
}

// dynamicBodyClient is a client of a subresource whose requests and
// responses are objects of another kind than the object's.
type dynamicBodyClient struct {
	c           *dynamicClient
	subresource string
}

func (s *dynamicBodyClient) Scheme() *schemes.Composite { return s.c.scheme }

func (s *dynamicBodyClient) Get(ctx context.Context, key client.ObjectKey, opts ...client.GetOption) (*unstructured.Unstructured, error) {
	return s.c.get(ctx, key, client.ApplyGetOptions(opts...), s.subresource)
}

func (s *dynamicBodyClient) Create(ctx context.Context, key client.ObjectKey, body *unstructured.Unstructured, opts ...client.CreateOption) (*unstructured.Unstructured, error) {
	o := client.ApplyCreateOptions(opts...)
	r, u, err := s.request(key, o.GVK, body)
	if err != nil {
		return nil, err
	}
	return r.Create(ctx, u, o.CreateOptions, s.subresource)
}

func (s *dynamicBodyClient) Update(ctx context.Context, key client.ObjectKey, body *unstructured.Unstructured, opts ...client.UpdateOption) (*unstructured.Unstructured, error) {
	o := client.ApplyUpdateOptions(opts...)
	r, u, err := s.request(key, o.GVK, body)
	if err != nil {
		return nil, err
	}
	return r.Update(ctx, u, o.UpdateOptions, s.subresource)
}

func (s *dynamicBodyClient) Patch(ctx context.Context, key client.ObjectKey, patch client.Patch, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	return s.c.patch(ctx, key, patch, client.ApplyPatchOptions(opts...), s.subresource)
}

func (s *dynamicBodyClient) Apply(ctx context.Context, key client.ObjectKey, ac runtime.ApplyConfiguration, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	o := client.ApplyPatchOptions(opts...)
	data, _, _, err := encodeApply(ac, o)
	if err != nil {
		return nil, err
	}
	r, err := s.c.resource(o.GVK, key.Namespace)
	if err != nil {
		return nil, err
	}
	return sendApply(ctx, r, key.Name, ac, data, o, s.subresource)
}

// request returns the resource of a subresource's object, and a copy of a
// body, of the key's name and namespace if it has none, as the API server
// requires of a subresource's body.
func (s *dynamicBodyClient) request(key client.ObjectKey, gvk schema.GroupVersionKind, body *unstructured.Unstructured) (k8sdynamic.ResourceInterface, *unstructured.Unstructured, error) {
	if body == nil {
		return nil, nil, fmt.Errorf("dynamic: a nil body can't be sent")
	}
	r, err := s.c.resource(gvk, key.Namespace)
	if err != nil {
		return nil, nil, err
	}
	u := body.DeepCopy()
	if u.GetName() == "" {
		u.SetName(key.Name)
	}
	if u.GetNamespace() == "" {
		u.SetNamespace(key.Namespace)
	}
	return r, u, nil
}
