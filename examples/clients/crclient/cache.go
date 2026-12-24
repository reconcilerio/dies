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
	"errors"
	"fmt"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	toolscache "k8s.io/client-go/tools/cache"
	crcache "sigs.k8s.io/controller-runtime/pkg/cache"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"

	"reconciler.io/dies/client/v2"
	diecache "reconciler.io/dies/client/v2/cache"
)

// Cache is a dies cache as controller-runtime's cache, for a manager's
// controllers' watches and its client's reads: an informer of a kind is
// started of the dies cache when it is first asked for, by a watch or a
// read, as controller-runtime's are, and lives until the cache is stopped,
// or it's removed. Its informers' handlers are told of objects of the type
// they were asked for: a Go type, a mutable die, or, of
// GetInformerForKind, an unstructured object. Reads are of the objects
// informed of, as the dies cache serves them, by its indexes for a field
// selector of an indexed field.
//
// Of controller-runtime's cache options, it takes SyncPeriod,
// ReaderFailOnMissingInformer, DefaultNamespaces and ByObject's Namespaces
// of one namespace, their label and field selectors, and transforms. An
// informer's own indexers, which controller-runtime's informers have, aren't
// kept: index fields of the cache, by IndexField.
type Cache struct {
	dies   *diecache.Client
	reader *Client
	opts   crcache.Options

	// ctx is the context informers live in, which Start's ends
	ctx    context.Context
	cancel context.CancelFunc

	mu        sync.Mutex
	informers map[informerKey]*informer
}

var _ crcache.Cache = (*Cache)(nil)

type informerKey struct {
	gvk      schema.GroupVersionKind
	metadata bool
}

type informer struct {
	inf    *diecache.Informer
	cancel context.CancelFunc
}

// NewCache returns a controller-runtime cache of a dies cache, with
// controller-runtime's cache options, of which it takes those [Cache]
// says. The dies cache's transforms are given it when it's made: see
// [CacheOptions].
func NewCache(dies *diecache.Client, opts crcache.Options) (*Cache, error) {
	if len(opts.DefaultNamespaces) > 1 {
		return nil, fmt.Errorf("crclient: a cache of %d default namespaces: a dies informer is of one namespace, or all", len(opts.DefaultNamespaces))
	}
	for obj, by := range opts.ByObject {
		if len(by.Namespaces) > 1 {
			return nil, fmt.Errorf("crclient: a cache of %T of %d namespaces: a dies informer is of one namespace, or all", obj, len(by.Namespaces))
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Cache{dies: dies, reader: New(dies), opts: opts, ctx: ctx, cancel: cancel, informers: map[informerKey]*informer{}}, nil
}

// CacheOptions returns the dies cache's options of controller-runtime's
// cache options: its transforms, of every kind and of each kind ByObject.
func CacheOptions(scheme client.Retypeable, opts crcache.Options) ([]diecache.Option, error) {
	var out []diecache.Option
	if opts.DefaultTransform != nil {
		out = append(out, diecache.WithDefaultTransform(transform(opts.DefaultTransform)))
	}
	for obj, by := range opts.ByObject {
		if by.Transform == nil {
			continue
		}
		gvk, err := client.KindOf(scheme.Untyped().Scheme(), obj)
		if err != nil {
			return nil, err
		}
		out = append(out, diecache.WithTransform(gvk, transform(by.Transform)))
	}
	return out, nil
}

// transform is a transform of controller-runtime's of unstructured objects.
func transform(fn toolscache.TransformFunc) func(*unstructured.Unstructured) (*unstructured.Unstructured, error) {
	return func(u *unstructured.Unstructured) (*unstructured.Unstructured, error) {
		out, err := fn(u)
		if err != nil {
			return nil, err
		}
		t, ok := out.(*unstructured.Unstructured)
		if !ok {
			return nil, fmt.Errorf("crclient: a transform returned a %T, of an unstructured object", out)
		}
		return t, nil
	}
}

// Dies returns the dies cache.
func (c *Cache) Dies() *diecache.Client { return c.dies }

// informOptions are the options of an informer of a kind, of the cache's
// options and its ByObject's.
func (c *Cache) informOptions(gvk schema.GroupVersionKind, metadata bool) ([]diecache.InformOption, error) {
	var opts []diecache.InformOption
	if metadata {
		opts = append(opts, diecache.MetadataOnly)
	}
	ns, sel, fsel, sync := c.opts.DefaultNamespaces, c.opts.DefaultLabelSelector, c.opts.DefaultFieldSelector, c.opts.SyncPeriod
	for obj, by := range c.opts.ByObject {
		og, err := client.KindOf(c.dies.Scheme(), obj)
		if err != nil {
			return nil, err
		}
		if og != gvk {
			continue
		}
		if by.Namespaces != nil {
			ns = by.Namespaces
		}
		if by.Label != nil {
			sel = by.Label
		}
		if by.Field != nil {
			fsel = by.Field
		}
		if by.SyncPeriod != nil {
			sync = by.SyncPeriod
		}
	}
	for name, cfg := range ns {
		if name != "" {
			opts = append(opts, diecache.Namespace(name))
		}
		if cfg.LabelSelector != nil {
			sel = cfg.LabelSelector
		}
		if cfg.FieldSelector != nil {
			fsel = cfg.FieldSelector
		}
	}
	if sel != nil {
		opts = append(opts, diecache.Labels(sel))
	}
	if fsel != nil {
		opts = append(opts, diecache.Fields(fsel))
	}
	if sync != nil && *sync > 0 {
		opts = append(opts, diecache.Resync(*sync))
	}
	return opts, nil
}

// informerOf returns the informer of a kind, started if it's new, and
// whether it was.
func (c *Cache) informerOf(gvk schema.GroupVersionKind, metadata bool) (*diecache.Informer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := informerKey{gvk, metadata}
	if i, ok := c.informers[k]; ok {
		return i.inf, nil
	}
	opts, err := c.informOptions(gvk, metadata)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(c.ctx)
	inf, err := c.dies.Inform(ctx, gvk, opts...)
	if err != nil {
		cancel()
		return nil, err
	}
	c.informers[k] = &informer{inf: inf, cancel: cancel}
	return inf, nil
}

func (c *Cache) GetInformer(ctx context.Context, obj crclient.Object, opts ...crcache.InformerGetOption) (crcache.Informer, error) {
	gvk, err := c.reader.GroupVersionKindFor(obj)
	if err != nil {
		return nil, err
	}
	return c.getInformer(ctx, gvk, client.IsMetadataOnly(obj), obj, opts)
}

func (c *Cache) GetInformerForKind(ctx context.Context, gvk schema.GroupVersionKind, opts ...crcache.InformerGetOption) (crcache.Informer, error) {
	return c.getInformer(ctx, gvk, false, &unstructured.Unstructured{}, opts)
}

func (c *Cache) getInformer(ctx context.Context, gvk schema.GroupVersionKind, metadata bool, like crclient.Object, opts []crcache.InformerGetOption) (crcache.Informer, error) {
	o := &crcache.InformerGetOptions{}
	for _, opt := range opts {
		opt(o)
	}
	inf, err := c.informerOf(gvk, metadata)
	if err != nil {
		return nil, err
	}
	if o.BlockUntilSynced == nil || *o.BlockUntilSynced {
		if err := inf.WaitForSync(ctx); err != nil {
			return nil, err
		}
	}
	return &Informer{c: c, inf: inf, like: like}, nil
}

func (c *Cache) RemoveInformer(_ context.Context, obj crclient.Object) error {
	gvk, err := c.reader.GroupVersionKindFor(obj)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	k := informerKey{gvk, client.IsMetadataOnly(obj)}
	if i, ok := c.informers[k]; ok {
		i.cancel()
		delete(c.informers, k)
	}
	return nil
}

// Start runs the cache until ctx is done, when its informers stop.
func (c *Cache) Start(ctx context.Context) error {
	<-ctx.Done()
	c.cancel()
	return nil
}

// WaitForCacheSync waits for the informers started to sync.
func (c *Cache) WaitForCacheSync(ctx context.Context) bool {
	c.mu.Lock()
	infs := make([]*diecache.Informer, 0, len(c.informers))
	for _, i := range c.informers {
		infs = append(infs, i.inf)
	}
	c.mu.Unlock()
	for _, inf := range infs {
		if err := inf.WaitForSync(ctx); err != nil {
			return false
		}
	}
	return true
}

// IndexField indexes the objects of obj's kind by a field, which a list of
// a field selector of it is served by, as the dies cache's IndexField does.
func (c *Cache) IndexField(_ context.Context, obj crclient.Object, field string, extract crclient.IndexerFunc) error {
	gvk, err := c.reader.GroupVersionKindFor(obj)
	if err != nil {
		return err
	}
	return c.dies.IndexField(gvk, field, func(u *unstructured.Unstructured) []string {
		o, err := c.reader.decode(u, obj)
		if err != nil {
			return nil
		}
		return extract(o)
	})
}

// Get reads an object from its kind's informer, started if it's new and
// waited on, unless ReaderFailOnMissingInformer.
func (c *Cache) Get(ctx context.Context, key crclient.ObjectKey, obj crclient.Object, opts ...crclient.GetOption) error {
	gvk, err := c.reader.GroupVersionKindFor(obj)
	if err != nil {
		return err
	}
	metadata := client.IsMetadataOnly(obj)
	if err := c.ensure(ctx, gvk, metadata); err != nil {
		return err
	}
	var extra []client.GetOption
	if metadata {
		extra = append(extra, client.MetadataOnly)
	}
	return c.reader.get(ctx, key, obj, extra, opts...)
}

// List lists objects from their kind's informer, as Get reads them.
func (c *Cache) List(ctx context.Context, list crclient.ObjectList, opts ...crclient.ListOption) error {
	proto, err := c.reader.itemOf(list)
	if err != nil {
		return err
	}
	gvk, err := c.reader.GroupVersionKindFor(proto)
	if err != nil {
		return err
	}
	metadata := client.IsMetadataOnly(proto)
	if err := c.ensure(ctx, gvk, metadata); err != nil {
		return err
	}
	var extra []client.ListOption
	if metadata {
		extra = append(extra, client.MetadataOnly)
	}
	return c.reader.list(ctx, list, extra, opts...)
}

// ensure starts the informer of a kind, if it's new, and waits for it to
// sync.
func (c *Cache) ensure(ctx context.Context, gvk schema.GroupVersionKind, metadata bool) error {
	if c.opts.ReaderFailOnMissingInformer {
		c.mu.Lock()
		_, ok := c.informers[informerKey{gvk, metadata}]
		c.mu.Unlock()
		if !ok {
			return &crcache.ErrResourceNotCached{GVK: gvk}
		}
	}
	inf, err := c.informerOf(gvk, metadata)
	if err != nil {
		return err
	}
	return inf.WaitForSync(ctx)
}

// Informer is a dies informer as controller-runtime's, whose handlers are
// told of objects of the type it was asked for.
type Informer struct {
	c    *Cache
	inf  *diecache.Informer
	like crclient.Object
}

var _ crcache.Informer = (*Informer)(nil)

// object returns an object the cache holds as the informer's type.
func (i *Informer) object(u *unstructured.Unstructured) (runtime.Object, bool) {
	if _, ok := i.like.(*unstructured.Unstructured); ok {
		return u, true
	}
	o, err := i.c.reader.decode(u, i.like)
	return o, err == nil
}

func (i *Informer) AddEventHandler(h toolscache.ResourceEventHandler) (toolscache.ResourceEventHandlerRegistration, error) {
	return i.AddEventHandlerWithOptions(h, toolscache.HandlerOptions{})
}

func (i *Informer) AddEventHandlerWithResyncPeriod(h toolscache.ResourceEventHandler, resync time.Duration) (toolscache.ResourceEventHandlerRegistration, error) {
	return i.AddEventHandlerWithOptions(h, toolscache.HandlerOptions{ResyncPeriod: &resync})
}

// handler tells a controller-runtime handler of the objects that convert to
// the informer's type, as [diecache.AddTypedHandler] does: of one that didn't
// as added once it does, and of the deletion of any it was told of.
type handler struct {
	i *Informer
	h toolscache.ResourceEventHandler
	// last is what the handler was last told of each object that no longer
	// converts
	last map[client.ObjectKey]runtime.Object
}

func (h *handler) OnAdd(u *unstructured.Unstructured, initial bool) {
	if o, ok := h.i.object(u); ok {
		h.h.OnAdd(o, initial)
	}
}

func (h *handler) OnUpdate(oldU, u *unstructured.Unstructured) {
	key := client.KeyOf(u)
	old, told := h.last[key]
	if !told {
		old, told = h.i.object(oldU)
	}
	o, ok := h.i.object(u)
	if !ok {
		if told {
			h.last[key] = old
		}
		return
	}
	delete(h.last, key)
	if told {
		h.h.OnUpdate(old, o)
	} else {
		h.h.OnAdd(o, false)
	}
}

func (h *handler) OnDelete(u *unstructured.Unstructured) {
	key := client.KeyOf(u)
	o, ok := h.i.object(u)
	if !ok {
		o, ok = h.last[key]
	}
	delete(h.last, key)
	if ok {
		h.h.OnDelete(o)
	}
}

// AddEventHandlerWithOptions adds a handler, resynced each period of its
// options, if it has one, as well as of the informer's sync period.
func (i *Informer) AddEventHandlerWithOptions(h toolscache.ResourceEventHandler, opts toolscache.HandlerOptions) (toolscache.ResourceEventHandlerRegistration, error) {
	r, err := i.inf.Handle(&handler{i: i, h: h, last: map[client.ObjectKey]runtime.Object{}})
	if err != nil {
		return nil, err
	}
	reg := &registration{r: r, done: make(chan struct{})}
	if opts.ResyncPeriod != nil && *opts.ResyncPeriod > 0 {
		go reg.resync(i, h, *opts.ResyncPeriod)
	}
	return reg, nil
}

func (i *Informer) RemoveEventHandler(handle toolscache.ResourceEventHandlerRegistration) error {
	reg, ok := handle.(*registration)
	if !ok {
		return fmt.Errorf("crclient: a %T isn't a handler of a dies informer", handle)
	}
	reg.remove()
	return nil
}

// AddIndexers isn't supported: index fields of the cache, by IndexField.
func (i *Informer) AddIndexers(toolscache.Indexers) error {
	return errors.New("crclient: an informer's own indexers aren't supported: index fields of the cache, by IndexField")
}

func (i *Informer) HasSynced() bool { return i.inf.HasSynced() }

// HasSyncedChecker returns a checker of HasSynced, done when it is.
func (i *Informer) HasSyncedChecker() toolscache.DoneChecker {
	return syncedChecker{"dies informer of " + i.inf.Kind().String(), whenSynced(i.inf.HasSynced, i.inf.Done())}
}

func (i *Informer) IsStopped() bool {
	select {
	case <-i.inf.Done():
		return true
	default:
		return false
	}
}

// registration is a handler's registration with a dies informer.
type registration struct {
	r    *diecache.Registration
	once sync.Once
	done chan struct{}

	checkOnce sync.Once
	synced    chan struct{}
}

func (r *registration) remove() {
	r.once.Do(func() {
		r.r.Remove()
		close(r.done)
	})
}

// HasSynced reports whether the handler has been told of every object
// there when it was added.
func (r *registration) HasSynced() bool { return r.r.HasSynced() }

// HasSyncedChecker returns a checker of HasSynced, done when it is.
func (r *registration) HasSyncedChecker() toolscache.DoneChecker {
	r.checkOnce.Do(func() { r.synced = whenSynced(r.r.HasSynced, r.done) })
	return syncedChecker{"dies informer handler", r.synced}
}

// whenSynced returns a channel closed when synced reports true, unless stop
// is closed first.
func whenSynced(synced func() bool, stop <-chan struct{}) chan struct{} {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(10 * time.Millisecond)
		defer t.Stop()
		for !synced() {
			select {
			case <-stop:
				return
			case <-t.C:
			}
		}
		close(done)
	}()
	return done
}

type syncedChecker struct {
	name string
	done chan struct{}
}

func (s syncedChecker) Name() string          { return s.name }
func (s syncedChecker) Done() <-chan struct{} { return s.done }

// resync tells a handler of each object the informer holds, as updated,
// unchanged, each period, until the handler is removed or the informer
// stops.
func (r *registration) resync(i *Informer, h toolscache.ResourceEventHandler, period time.Duration) {
	t := time.NewTicker(period)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-i.inf.Done():
			return
		case <-t.C:
		}
		l, err := i.c.dies.List(i.c.ctx, client.OfKind(i.inf.Kind()))
		if err != nil {
			continue
		}
		for _, u := range l.Items {
			if o, ok := i.object(u); ok {
				h.OnUpdate(o, o)
			}
		}
	}
}
