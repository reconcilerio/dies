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

// Package cache is a client that reads informed kinds from informers'
// caches, of any client, such as reconciler.io/dies/client/v2/dynamic's
// or reconciler.io/dies/client/v2/fake's:
//
//	c := cache.New(dynamic.New(dyn, mapper, schemes.Default()))
//	pods := client.For[*diecorev1.PodDie](c)
//	informer, err := cache.Inform(ctx, pods, cache.Namespace("default"))
//	err = informer.WaitForSync(ctx)
//	pod, err := pods.Get(ctx, key) // from the cache
//
// An informer informs while the context it was started with lasts. Every
// Get, List and Watch of a kind it informs is the cache's, unless it asks
// for [client.Uncached]: the cache answers it, or, if it can't, returns an
// [ErrNotCached], never asking the server itself, as controller-runtime's
// cache doesn't (see [Client]). Every other request goes to the client. Its objects are held as
// unstructured objects, which a typed client converts, as it would the
// client's.
//
// Informers share their watches. Informers of the same kind, namespace and
// representation share one watch of the server, which is stopped when the
// last of them is. The cache holds each object once: an informer of a
// namespace yields to one of all namespaces, and an informer of objects'
// metadata ([MetadataOnly]) to one of whole objects, which serve their
// reads, and resumes when that informer is stopped, each change made before
// the watch it replaces is stopped. An interrupted watch resumes, with a
// backoff, until its informers are stopped.
//
// Informers narrow what they inform of by [Namespace], [MetadataOnly],
// [Labels] and [Fields]: informers of selectors share a source of the
// tightest selector all of theirs imply, the server's lists and watches
// selecting by one only, and each sees only what its own selects. Indexes,
// [WithIndex] or [Client.IndexField], serve client.MatchingFields of a
// field from the cache; transforms, [WithTransform], change objects before
// they are held, such as [StripManagedFields]. Handlers, [Informer.AddHandler]
// and [AddTypedHandler], are told of each object and change, resynced by
// [Resync].
//
// Versions of a kind are cached separately, as only the API server converts
// between them: informing a second version of a kind holds its objects
// once more, and logs a warning.
package cache

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/wait"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die/lists"
	"reconciler.io/dies/v2/die/schemes"
)

// Client is a client that reads the kinds it informs from its cache. A
// read is routed before it's made, as controller-runtime's client routes
// it: a Get, List or Watch is sent to the client it caches for when its kind
// isn't informed, or it asks for [client.Uncached]; otherwise it's the
// cache's. The cache answers it, or returns an [ErrNotCached] saying why it
// can't, for the caller to read it Uncached, as controller-runtime's cache
// does, rather than read from the server behind the caller's back:
//
//   - no informer covers its namespace and representation: a read of whole
//     objects isn't answered by an informer of their metadata, nor a read of
//     all namespaces by informers of some, nor a List or Watch of all by
//     informers of selectors
//   - it asks for what the cache can't do: a field selector of a field it
//     has no index of, a continue token, an exact resource version of a
//     List, or a Watch from a resource version other than "" or "0", or of
//     initial events
//
// A read of the cache waits for its informers to sync, while its context
// lasts. A Get's resource version is ignored, as controller-runtime's cache
// ignores it. A List's limit is its first items, with a continue token of
// "continue-not-supported", as controller-runtime's cache's. A Get of an
// object the informers don't hold is NotFound, even of informers of
// selectors, which it may be outside of, as controller-runtime's cache has
// it. A field selector is answered of the fields every kind has, those
// indexed, and those its sources were selected by.
// client.NoDeepCopy reads the cache's own objects. A Watch
// served from the cache starts with an ADDED event of each object, as a
// watch from no resource version does; once no informer serves it, it
// continues from the server, telling of what changed since the cache last
// told it. A Get of the status
// subresource is served from the cache, of an informer of whole objects.
type Client struct {
	c      client.Client
	logger *logr.Logger
	// transforms are the transforms of each kind, and of any, of key the
	// empty kind, which change objects before they are held
	transforms map[schema.GroupVersionKind]func(*unstructured.Unstructured) (*unstructured.Unstructured, error)

	mu    sync.Mutex
	kinds map[schema.GroupVersionKind]*kindCache
	// indexes are the indexes of each kind's fields
	indexes map[schema.GroupVersionKind]map[string]IndexFunc
}

var _ client.Client = (*Client)(nil)

// Option configures a client.
type Option func(*Client)

// WithLogger logs by a logger, rather than the logger of the context of
// each informer, by logr.FromContextOrDiscard. The requests of an
// informer's watches are of a context of the logger, of the informer that
// first informed of the kind, so that the server's warnings of them are
// logged.
func WithLogger(l logr.Logger) Option {
	return func(c *Client) { c.logger = &l }
}

// WithIndex indexes the objects of a kind by the values of a field, as
// [Client.IndexField] does.
func WithIndex(gvk schema.GroupVersionKind, field string, fn IndexFunc) Option {
	return func(c *Client) {
		if c.indexes[gvk] == nil {
			c.indexes[gvk] = map[string]IndexFunc{}
		}
		c.indexes[gvk][field] = fn
	}
}

// WithTransform transforms the objects of a kind before they are held, such
// as to drop fields that aren't read, to hold less, as [StripManagedFields]
// does. The transform may change the object it is given, which only the
// cache holds, and returns the object to hold.
func WithTransform(gvk schema.GroupVersionKind, fn func(*unstructured.Unstructured) (*unstructured.Unstructured, error)) Option {
	return func(c *Client) { c.transforms[gvk] = fn }
}

// WithDefaultTransform transforms the objects of every kind without a
// transform of its own, as [WithTransform] does.
func WithDefaultTransform(fn func(*unstructured.Unstructured) (*unstructured.Unstructured, error)) Option {
	return func(c *Client) { c.transforms[schema.GroupVersionKind{}] = fn }
}

// IndexField indexes the objects of a kind by the values a function returns
// of each, by which a List or Watch of client.MatchingFields{field: value}
// of the field is served from the cache, as controller-runtime's cache
// does: of a field the server selects by, or of any other the function
// says. A field of each kind may be indexed once. The function is given what
// the cache holds: of informers of metadata only, objects' metadata.
func (c *Client) IndexField(gvk schema.GroupVersionKind, field string, fn IndexFunc) error {
	c.mu.Lock()
	if c.indexes[gvk] == nil {
		c.indexes[gvk] = map[string]IndexFunc{}
	}
	if _, ok := c.indexes[gvk][field]; ok {
		c.mu.Unlock()
		return fmt.Errorf("cache: %s is indexed by %s already", gvk, field)
	}
	c.indexes[gvk][field] = fn
	kc := c.kinds[gvk]
	c.mu.Unlock()
	if kc != nil {
		return kc.addIndex(field, fn)
	}
	return nil
}

// New returns a client that caches what its informers inform of, of a
// client, whose requests it otherwise sends. Typed clients of it, of
// [client.For] and [client.ForKind], share its cache.
func New(c client.Retypeable, opts ...Option) *Client {
	out := &Client{
		c:          c.Untyped(),
		kinds:      map[schema.GroupVersionKind]*kindCache{},
		indexes:    map[schema.GroupVersionKind]map[string]IndexFunc{},
		transforms: map[schema.GroupVersionKind]func(*unstructured.Unstructured) (*unstructured.Unstructured, error){},
	}
	for _, opt := range opts {
		opt(out)
	}
	return out
}

// InformOption configures an informer.
type InformOption interface{ applyToInform(*registration) }

// Namespace makes an informer of a namespace, rather than of all.
type Namespace string

func (n Namespace) applyToInform(r *registration) { r.namespace = string(n) }

// MetadataOnly makes an informer of objects' metadata, rather than of whole
// objects, which serves reads of [client.MetadataOnly], such as those of a
// typed client of *metav1.PartialObjectMetadata.
var MetadataOnly InformOption = metadataOnly{}

type metadataOnly struct{}

func (metadataOnly) applyToInform(r *registration) { r.metadata = true }

// Inform starts an informer of a kind, which informs until ctx is done.
// Its reads are served once it has synced; [Informer.WaitForSync] waits.
func (c *Client) Inform(ctx context.Context, gvk schema.GroupVersionKind, opts ...InformOption) (*Informer, error) {
	if gvk.Version == "" || gvk.Kind == "" {
		return nil, fmt.Errorf("cache: an informer needs a kind, not %q", gvk)
	}
	var r registration
	for _, opt := range opts {
		opt.applyToInform(&r)
	}
	if err := r.validate(); err != nil {
		return nil, fmt.Errorf("cache: can't inform of %s: %w", gvk, err)
	}
	kc, err := c.kindCache(ctx, gvk)
	if err != nil {
		return nil, err
	}
	if !kc.namespaced && r.namespace != "" {
		return nil, fmt.Errorf("cache: %s is cluster-scoped, so it isn't informed of a namespace", gvk)
	}
	kc.register(r)
	i := &Informer{kc: kc, r: r, done: make(chan struct{}), handlers: map[*view]struct{}{}}
	go func() {
		<-ctx.Done()
		i.mu.Lock()
		handlers := i.handlers
		i.handlers, i.stopped = nil, true
		i.mu.Unlock()
		for v := range handlers {
			v.Stop()
		}
		kc.release(r)
		close(i.done)
	}()
	return i, nil
}

// Inform starts an informer of a typed client's kind, of objects' metadata
// for a client of *metav1.PartialObjectMetadata or its die, of the cache the client
// is of.
func Inform[O client.Object](ctx context.Context, tc client.TypedClient[O], opts ...InformOption) (*Informer, error) {
	c, ok := tc.Untyped().(*Client)
	if !ok {
		return nil, fmt.Errorf("cache: a %T isn't of a cache, so it can't inform: make it of cache.New", tc.Untyped())
	}
	var zero O
	if client.IsMetadataOnly(any(zero)) {
		opts = append([]InformOption{MetadataOnly}, opts...)
	}
	return c.Inform(ctx, tc.Kind(), opts...)
}

// kindCache returns the cache of a kind, made when it is first informed,
// and warns of another version of its kind informed.
func (c *Client) kindCache(ctx context.Context, gvk schema.GroupVersionKind) (*kindCache, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for other, kc := range c.kinds {
		if other != gvk && other.GroupKind() == gvk.GroupKind() && kc.informed() {
			c.log(ctx).Info("warning: informing another version of a kind, whose objects are cached once per version", "kind", gvk.GroupKind().String(), "version", gvk.Version, "informed", other.Version)
		}
	}
	if kc, ok := c.kinds[gvk]; ok {
		return kc, nil
	}
	m, err := c.c.RESTMapper().RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return nil, err
	}
	transform, ok := c.transforms[gvk]
	if !ok {
		transform = c.transforms[schema.GroupVersionKind{}]
	}
	kc := newKindCache(c.c, c.log(ctx), gvk, m, c.indexes[gvk], transform)
	c.kinds[gvk] = kc
	return kc, nil
}

// informed returns the cache of a kind, if any informer informs of it.
func (c *Client) informed(gvk schema.GroupVersionKind) *kindCache {
	c.mu.Lock()
	kc := c.kinds[gvk]
	c.mu.Unlock()
	if kc == nil || !kc.informed() {
		return nil
	}
	return kc
}

func (c *Client) log(ctx context.Context) logr.Logger {
	if c.logger != nil {
		return *c.logger
	}
	return logr.FromContextOrDiscard(ctx)
}

// Informer is an informer of a kind, which informs until the context it was
// started with is done.
type Informer struct {
	kc   *kindCache
	r    registration
	done chan struct{}

	mu       sync.Mutex
	handlers map[*view]struct{}
	// stopped is set once its handlers have been, so that none are added
	stopped bool
}

// Kind is the kind the informer informs of.
func (i *Informer) Kind() schema.GroupVersionKind { return i.kc.gvk }

// HasSynced reports whether the cache has synced what the informer informs
// of, and so serves its reads.
func (i *Informer) HasSynced() bool { return i.kc.synced(i.r) }

// WaitForSync waits for the informer to sync, while ctx lasts.
func (i *Informer) WaitForSync(ctx context.Context) error {
	return wait.PollUntilContextCancel(ctx, syncPoll, true, func(context.Context) (bool, error) {
		select {
		case <-i.done:
			return false, fmt.Errorf("cache: the informer of %s was stopped", i.kc.gvk)
		default:
		}
		return i.HasSynced(), nil
	})
}

// Done is closed when the informer has stopped informing, once the context
// it was started with is done.
func (i *Informer) Done() <-chan struct{} { return i.done }

// Unwrap returns the client the cache is of, for its capabilities beyond the
// client's methods, such as discovery and streaming.
func (c *Client) Unwrap() client.Client { return c.c }

func (c *Client) Kind() schema.GroupVersionKind { return schema.GroupVersionKind{} }
func (c *Client) Untyped() client.Client        { return c }
func (c *Client) Scheme() *schemes.Composite    { return c.c.Scheme() }
func (c *Client) RESTMapper() meta.RESTMapper   { return c.c.RESTMapper() }

// A read is routed before it's made, as controller-runtime's client routes
// it: a read of a kind informed is the cache's, and a read of a kind not
// informed, or [client.Uncached], is the server's. The cache never asks the
// server what it can't answer itself, as controller-runtime's cache
// doesn't: a read of an informed kind it can't answer, such as of a
// namespace or a selector its informers don't hold all of, a page after the
// first, or a field it has no index of, is an [ErrNotCached], which says to
// read it Uncached; a Get of an object its informers don't hold is
// NotFound, even of informers of selectors, which the object may be outside
// of; a resource version, which only the server can honor, is ignored, but
// for an exact one, and a limit is the first items, as controller-runtime's
// cache lists them.

// ErrNotCached is the error of a read of an informed kind that the cache
// can't answer: it doesn't ask the server, as controller-runtime's cache
// doesn't, so the caller may, by [client.Uncached].
type ErrNotCached struct {
	GVK schema.GroupVersionKind
	// Reason is what the cache can't answer.
	Reason string
}

func (e *ErrNotCached) Error() string {
	return fmt.Sprintf("cache: %s %s: read it from the server, client.Uncached", e.GVK, e.Reason)
}

// IsNotCached reports whether an error is an [ErrNotCached].
func IsNotCached(err error) bool {
	var e *ErrNotCached
	return errors.As(err, &e)
}

func (c *Client) Get(ctx context.Context, key client.ObjectKey, opts ...client.GetOption) (*unstructured.Unstructured, error) {
	o := client.ApplyGetOptions(opts...)
	kc := c.informed(o.GVK)
	if kc == nil || o.Uncached {
		return c.c.Get(ctx, key, opts...)
	}
	u, reason, err := kc.get(ctx, key, o.MetadataOnly, o.NoDeepCopy)
	if reason != "" {
		if !kc.informed() {
			// its informers stopped meanwhile
			return c.c.Get(ctx, key, opts...)
		}
		return nil, &ErrNotCached{GVK: o.GVK, Reason: reason}
	}
	return u, err
}

func (c *Client) List(ctx context.Context, opts ...client.ListOption) (*lists.List[*unstructured.Unstructured], error) {
	o := client.ApplyListOptions(opts...)
	kc := c.informed(o.GVK)
	if kc == nil || o.Uncached {
		return c.c.List(ctx, opts...)
	}
	q, reason, err := queryOf(o, false)
	if err != nil {
		return nil, err
	}
	if reason == "" {
		var l *lists.List[*unstructured.Unstructured]
		if l, reason, err = kc.list(ctx, q); reason == "" {
			return l, err
		}
	}
	if !kc.informed() {
		return c.c.List(ctx, opts...)
	}
	return nil, &ErrNotCached{GVK: o.GVK, Reason: reason}
}

func (c *Client) Watch(ctx context.Context, opts ...client.ListOption) (client.Watcher[*unstructured.Unstructured], error) {
	o := client.ApplyListOptions(opts...)
	kc := c.informed(o.GVK)
	if kc == nil || o.Uncached {
		return c.c.Watch(ctx, opts...)
	}
	q, reason, err := queryOf(o, true)
	if err != nil {
		return nil, err
	}
	if reason == "" {
		var w client.Watcher[*unstructured.Unstructured]
		var timeout time.Duration
		if o.TimeoutSeconds != nil {
			timeout = time.Duration(*o.TimeoutSeconds) * time.Second
		}
		if w, reason, err = kc.watch(ctx, q, timeout); reason == "" {
			return w, err
		}
	}
	if !kc.informed() {
		return c.c.Watch(ctx, opts...)
	}
	return nil, &ErrNotCached{GVK: o.GVK, Reason: reason}
}

func (c *Client) Create(ctx context.Context, obj *unstructured.Unstructured, opts ...client.CreateOption) (*unstructured.Unstructured, error) {
	return c.c.Create(ctx, obj, opts...)
}

func (c *Client) Update(ctx context.Context, obj *unstructured.Unstructured, opts ...client.UpdateOption) (*unstructured.Unstructured, error) {
	return c.c.Update(ctx, obj, opts...)
}

func (c *Client) Patch(ctx context.Context, key client.ObjectKey, patch client.Patch, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	return c.c.Patch(ctx, key, patch, opts...)
}

func (c *Client) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	return c.c.Apply(ctx, ac, opts...)
}

func (c *Client) Delete(ctx context.Context, key client.ObjectKey, opts ...client.DeleteOption) error {
	return c.c.Delete(ctx, key, opts...)
}

func (c *Client) DeleteAllOf(ctx context.Context, opts ...client.DeleteAllOfOption) error {
	return c.c.DeleteAllOf(ctx, opts...)
}

// SubResource returns the client's subresource client. A Get of the status
// subresource of a kind informed of whole objects is served from the
// cache, as the status is part of the object; every other request of a
// subresource is sent.
func (c *Client) SubResource(subresource string) client.SubResourceClient {
	sub := c.c.SubResource(subresource)
	if subresource != "status" {
		return sub
	}
	return statusClient{SubResourceClient: sub, c: c}
}

type statusClient struct {
	client.SubResourceClient
	c *Client
}

func (s statusClient) Get(ctx context.Context, key client.ObjectKey, opts ...client.GetOption) (*unstructured.Unstructured, error) {
	o := client.ApplyGetOptions(opts...)
	kc := s.c.informed(o.GVK)
	if kc == nil || o.Uncached {
		return s.SubResourceClient.Get(ctx, key, opts...)
	}
	u, reason, err := kc.get(ctx, key, false, o.NoDeepCopy)
	if reason != "" {
		if !kc.informed() {
			return s.SubResourceClient.Get(ctx, key, opts...)
		}
		return nil, &ErrNotCached{GVK: o.GVK, Reason: reason}
	}
	return u, err
}
