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

package client

import (
	"context"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"

	"reconciler.io/dies/v2/die/lists"
	"reconciler.io/dies/v2/die/schemes"
)

// Wrapper is a client that wraps another, such as a cache, or one of
// [WithHooks], whose capabilities beyond the client's methods, such as
// discovery and streaming, are those of the client it wraps.
type Wrapper interface {
	Unwrap() Client
}

// Capable returns the first client of a chain of wrappers, from c, that
// has a capability: an implementation of an interface, such as
// interface{ Discovery() discovery.DiscoveryInterface }.
func Capable[X any](c Retypeable) (X, bool) {
	var zero X
	u := c.Untyped()
	for u != nil {
		if x, ok := u.(X); ok {
			return x, true
		}
		w, ok := u.(Wrapper)
		if !ok {
			break
		}
		next := w.Unwrap()
		if next == u {
			break
		}
		u = next
	}
	return zero, false
}

// Discoverer is a client that discovers the server's APIs.
type Discoverer interface {
	Discovery() discovery.DiscoveryInterface
}

// DiscoveryOf returns the discovery client of a client, or of the client a
// wrapper wraps: a dynamic client's of its config, or a fake's of its
// kinds.
func DiscoveryOf(c Retypeable) (discovery.DiscoveryInterface, error) {
	d, ok := Capable[Discoverer](c)
	if !ok || d.Discovery() == nil {
		return nil, fmt.Errorf("client: %T has no discovery client", c.Untyped())
	}
	return d.Discovery(), nil
}

// Request is a request a client sends, as hooks are told of it.
type Request struct {
	// Verb is the request's verb: get, list, watch, create, update, patch,
	// apply, delete or deletecollection.
	Verb        string
	GVK         schema.GroupVersionKind
	Namespace   string
	Name        string
	Subresource string
}

// Outcome is how a request went.
type Outcome struct {
	// Err is the request's error, or nil.
	Err error
	// Duration is how long the request took: of a watch, until it was
	// established.
	Duration time.Duration
}

// Hooks are told of the requests of a client [WithHooks] wraps, such as for
// metrics or tracing: Before of each request before it is sent, of a
// context it is then sent with, such as of a span; After once it returns.
type Hooks interface {
	Before(ctx context.Context, r Request) context.Context
	After(ctx context.Context, r Request, o Outcome)
}

// WithHooks returns a client that tells hooks of each request of a client
// before sending it: of an engine, such as a dynamic client, the requests
// sent to the server; of a cache, every request, of those it serves too.
func WithHooks(c Retypeable, h Hooks) Client {
	return &hooked{c: c.Untyped(), h: h}
}

type hooked struct {
	c Client
	h Hooks
}

var _ Client = (*hooked)(nil)

func (c *hooked) Unwrap() Client                { return c.c }
func (c *hooked) Kind() schema.GroupVersionKind { return schema.GroupVersionKind{} }
func (c *hooked) Untyped() Client               { return c }
func (c *hooked) Scheme() *schemes.Composite    { return c.c.Scheme() }
func (c *hooked) RESTMapper() meta.RESTMapper   { return c.c.RESTMapper() }

// observe tells the hooks of a request around do.
func observe[X any](ctx context.Context, h Hooks, r Request, do func(context.Context) (X, error)) (X, error) {
	ctx = h.Before(ctx, r)
	start := time.Now()
	x, err := do(ctx)
	h.After(ctx, r, Outcome{Err: err, Duration: time.Since(start)})
	return x, err
}

func nameOf(u *unstructured.Unstructured) (string, string) {
	if u == nil {
		return "", ""
	}
	return u.GetNamespace(), u.GetName()
}

func (c *hooked) Get(ctx context.Context, key ObjectKey, opts ...GetOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "get", GVK: ApplyGetOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name}
	return observe(ctx, c.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) { return c.c.Get(ctx, key, opts...) })
}

func (c *hooked) List(ctx context.Context, opts ...ListOption) (*lists.List[*unstructured.Unstructured], error) {
	o := ApplyListOptions(opts...)
	r := Request{Verb: "list", GVK: o.GVK, Namespace: o.Namespace}
	return observe(ctx, c.h, r, func(ctx context.Context) (*lists.List[*unstructured.Unstructured], error) {
		return c.c.List(ctx, opts...)
	})
}

func (c *hooked) Watch(ctx context.Context, opts ...ListOption) (Watcher[*unstructured.Unstructured], error) {
	o := ApplyListOptions(opts...)
	r := Request{Verb: "watch", GVK: o.GVK, Namespace: o.Namespace}
	return observe(ctx, c.h, r, func(ctx context.Context) (Watcher[*unstructured.Unstructured], error) { return c.c.Watch(ctx, opts...) })
}

func (c *hooked) Create(ctx context.Context, obj *unstructured.Unstructured, opts ...CreateOption) (*unstructured.Unstructured, error) {
	ns, name := nameOf(obj)
	r := Request{Verb: "create", GVK: kindOr(ApplyCreateOptions(opts...).GVK, obj), Namespace: ns, Name: name}
	return observe(ctx, c.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) { return c.c.Create(ctx, obj, opts...) })
}

func (c *hooked) Update(ctx context.Context, obj *unstructured.Unstructured, opts ...UpdateOption) (*unstructured.Unstructured, error) {
	ns, name := nameOf(obj)
	r := Request{Verb: "update", GVK: kindOr(ApplyUpdateOptions(opts...).GVK, obj), Namespace: ns, Name: name}
	return observe(ctx, c.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) { return c.c.Update(ctx, obj, opts...) })
}

func (c *hooked) Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "patch", GVK: ApplyPatchOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name}
	return observe(ctx, c.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) {
		return c.c.Patch(ctx, key, patch, opts...)
	})
}

func (c *hooked) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...PatchOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "apply", GVK: ApplyPatchOptions(opts...).GVK}
	return observe(ctx, c.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) { return c.c.Apply(ctx, ac, opts...) })
}

func (c *hooked) Delete(ctx context.Context, key ObjectKey, opts ...DeleteOption) error {
	r := Request{Verb: "delete", GVK: ApplyDeleteOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name}
	_, err := observe(ctx, c.h, r, func(ctx context.Context) (struct{}, error) { return struct{}{}, c.c.Delete(ctx, key, opts...) })
	return err
}

func (c *hooked) DeleteAllOf(ctx context.Context, opts ...DeleteAllOfOption) error {
	o := ApplyDeleteAllOfOptions(opts...)
	r := Request{Verb: "deletecollection", GVK: o.GVK, Namespace: o.Namespace}
	_, err := observe(ctx, c.h, r, func(ctx context.Context) (struct{}, error) { return struct{}{}, c.c.DeleteAllOf(ctx, opts...) })
	return err
}

func (c *hooked) SubResource(subresource string) SubResourceClient {
	return &hookedSub{c: c.c.SubResource(subresource), h: c.h, sub: subresource}
}

func kindOr(gvk schema.GroupVersionKind, obj *unstructured.Unstructured) schema.GroupVersionKind {
	if gvk.Empty() && obj != nil {
		return obj.GroupVersionKind()
	}
	return gvk
}

type hookedSub struct {
	c   SubResourceClient
	h   Hooks
	sub string
}

func (s *hookedSub) Get(ctx context.Context, key ObjectKey, opts ...GetOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "get", GVK: ApplyGetOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: s.sub}
	return observe(ctx, s.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) { return s.c.Get(ctx, key, opts...) })
}

func (s *hookedSub) Update(ctx context.Context, obj *unstructured.Unstructured, opts ...UpdateOption) (*unstructured.Unstructured, error) {
	ns, name := nameOf(obj)
	r := Request{Verb: "update", GVK: kindOr(ApplyUpdateOptions(opts...).GVK, obj), Namespace: ns, Name: name, Subresource: s.sub}
	return observe(ctx, s.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) { return s.c.Update(ctx, obj, opts...) })
}

func (s *hookedSub) Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "patch", GVK: ApplyPatchOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: s.sub}
	return observe(ctx, s.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) {
		return s.c.Patch(ctx, key, patch, opts...)
	})
}

func (s *hookedSub) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...PatchOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "apply", GVK: ApplyPatchOptions(opts...).GVK, Subresource: s.sub}
	return observe(ctx, s.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) { return s.c.Apply(ctx, ac, opts...) })
}

func (s *hookedSub) Bodies() SubResourceBodyClient {
	return &hookedBody{SubResourceBodyClient: s.c.Bodies(), h: s.h, sub: s.sub}
}

type hookedBody struct {
	SubResourceBodyClient
	h   Hooks
	sub string
}

func (b *hookedBody) Get(ctx context.Context, key ObjectKey, opts ...GetOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "get", GVK: ApplyGetOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: b.sub}
	return observe(ctx, b.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) {
		return b.SubResourceBodyClient.Get(ctx, key, opts...)
	})
}

func (b *hookedBody) Create(ctx context.Context, key ObjectKey, body *unstructured.Unstructured, opts ...CreateOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "create", GVK: ApplyCreateOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: b.sub}
	return observe(ctx, b.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) {
		return b.SubResourceBodyClient.Create(ctx, key, body, opts...)
	})
}

func (b *hookedBody) Update(ctx context.Context, key ObjectKey, body *unstructured.Unstructured, opts ...UpdateOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "update", GVK: ApplyUpdateOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: b.sub}
	return observe(ctx, b.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) {
		return b.SubResourceBodyClient.Update(ctx, key, body, opts...)
	})
}

func (b *hookedBody) Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "patch", GVK: ApplyPatchOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: b.sub}
	return observe(ctx, b.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) {
		return b.SubResourceBodyClient.Patch(ctx, key, patch, opts...)
	})
}

func (b *hookedBody) Apply(ctx context.Context, key ObjectKey, ac runtime.ApplyConfiguration, opts ...PatchOption) (*unstructured.Unstructured, error) {
	r := Request{Verb: "apply", GVK: ApplyPatchOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: b.sub}
	return observe(ctx, b.h, r, func(ctx context.Context) (*unstructured.Unstructured, error) {
		return b.SubResourceBodyClient.Apply(ctx, key, ac, opts...)
	})
}
