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

package cache

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/watch"
	toolscache "k8s.io/client-go/tools/cache"

	"reconciler.io/dies/client/v2"
)

// A view is of what a watch served from the cache, or a handler, sees: of
// the sources that serve its query, whose changes it passes on, telling of
// each object once, as a watch of the server would. A handover moves it to
// other sources, once they have caught up with what it told of, of which it
// passes on only what changed. When no source serves it any more, as when its
// informers stop, it continues from the server, listing what changed since it
// was last told, and back to the cache if a source serves it again.

// viewEvent is a change a view passes on: an object, and as it was before.
type viewEvent struct {
	typ     watch.EventType
	obj     *unstructured.Unstructured
	old     *unstructured.Unstructured
	initial bool
}

// sink is where a view passes changes on to.
type sink interface {
	// deliver passes on a change, or reports false if the view is done.
	deliver(e viewEvent, done <-chan struct{}) bool
	close()
}

type view struct {
	k      *kindCache
	q      query
	sink   sink
	resync time.Duration

	mu    sync.Mutex
	bound map[*source]toolscache.ResourceEventHandlerRegistration
	known map[string]*unstructured.Unstructured
	queue []viewEvent
	// emitted and delivered count the changes queued, and those passed on
	emitted, delivered int
	// initial is how many changes to pass on for the view to be synced, once
	// its sources have told it of what they held, or -1 until then
	initial  int
	told     bool
	fallback context.CancelFunc
	signal   chan struct{}
	// newest is the newest resource version of the changes the view passed
	// on, or passed over as it had, of each namespace. A source whose store
	// is older is behind the view: moved to it, the view would go back.
	newest map[string]uint64

	done chan struct{}
	once sync.Once
}

func newView(k *kindCache, q query, s sink, resync time.Duration) *view {
	v := &view{
		k:       k,
		q:       q,
		sink:    s,
		resync:  resync,
		bound:   map[*source]toolscache.ResourceEventHandlerRegistration{},
		known:   map[string]*unstructured.Unstructured{},
		initial: -1,
		newest:  map[string]uint64{},
		signal:  make(chan struct{}, 1),
		done:    make(chan struct{}),
	}
	go v.pump()
	if resync > 0 {
		go v.resyncing()
	}
	return v
}

func (v *view) Stop() {
	v.once.Do(func() {
		close(v.done)
		v.k.unview(v)
		v.mu.Lock()
		defer v.mu.Unlock()
		v.unbindAll()
		if v.fallback != nil {
			v.fallback()
			v.fallback = nil
		}
	})
}

func (v *view) unbindAll() {
	for s, reg := range v.bound {
		_ = s.inf.RemoveEventHandler(reg)
		delete(v.bound, s)
	}
}

// bind moves the view to the sources that serve it, telling of the objects
// it told of that they don't hold as deleted, or, if there are none, to
// the server. It is called with the kind cache's mu held.
func (v *view) bind(srcs []*source) {
	v.mu.Lock()
	defer v.mu.Unlock()
	select {
	case <-v.done:
		return
	default:
	}
	if len(srcs) == 0 {
		if v.fallback != nil {
			return
		}
		// what the sources saw, but haven't told the view of, isn't told
		// once it leaves them, so it lists what it hasn't been told of
		v.unbindAll()
		v.serve()
		return
	}
	moved := false
	if v.fallback != nil {
		v.fallback()
		v.fallback = nil
		moved = true
	}
	want := map[*source]bool{}
	for _, s := range srcs {
		want[s] = true
	}
	for s, reg := range v.bound {
		if !want[s] {
			_ = s.inf.RemoveEventHandler(reg)
			delete(v.bound, s)
			moved = true
		}
	}
	for _, s := range srcs {
		if _, ok := v.bound[s]; ok {
			continue
		}
		reg, err := s.inf.AddEventHandler(v.handler(s))
		if err != nil {
			continue
		}
		v.bound[s] = reg
	}
	if !moved {
		return
	}
	// what the sources moved from held, and those moved to don't
	for key, prev := range v.known {
		held := false
		for s := range v.bound {
			if obj, ok, _ := s.inf.GetIndexer().GetByKey(key); ok && v.k.matches(v.q, s.fields, obj.(*unstructured.Unstructured)) {
				held = true
				break
			}
		}
		if !held {
			delete(v.known, key)
			v.emit(viewEvent{typ: watch.Deleted, obj: prev})
		}
	}
}

// sources returns the sources the view is bound to.
func (v *view) sources() []*source {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Collect(maps.Keys(v.bound))
}

// boundToAny reports whether the view is bound to any of sources, or to
// nothing yet.
func (v *view) boundToAny(sources map[*source]bool) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for s := range v.bound {
		if sources[s] {
			return true
		}
	}
	return len(v.bound) == 0 && v.fallback == nil
}

// behind reports whether any of sources hasn't yet seen a change the view
// passed on, which it would then take back: tell of an object added since as
// deleted, or of one deleted since as added.
func (v *view) behind(sources []*source) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for ns, newest := range v.newest {
		for _, s := range sources {
			if !s.spec.covers(ns, v.q.metadata) {
				continue
			}
			if rv, ok := s.version(); ok && rv < newest {
				return true
			}
		}
	}
	return false
}

// handler passes on a source's changes, while the view is bound to it.
func (v *view) handler(s *source) toolscache.ResourceEventHandler {
	return toolscache.ResourceEventHandlerDetailedFuncs{
		AddFunc:    func(obj any, initial bool) { v.observe(s, obj, false, initial) },
		UpdateFunc: func(_, obj any) { v.observe(s, obj, false, false) },
		DeleteFunc: func(obj any) { v.observe(s, obj, true, false) },
	}
}

// observe passes on a source's change to an object.
func (v *view) observe(s *source, obj any, deleted, initial bool) {
	if d, ok := obj.(toolscache.DeletedFinalStateUnknown); ok {
		obj, deleted = d.Obj, true
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.bound[s]; !ok {
		return
	}
	v.change(u, s.fields, deleted, initial, func(u *unstructured.Unstructured) *unstructured.Unstructured { return s.out(u, v.q.metadata, false) })
}

// change passes on a change to an object: as added, of one it hasn't told
// of; modified, of one whose resource version it hasn't; deleted, of one it
// told of that was deleted or is no longer selected. The object is one a
// field selector, selected, has selected already. It is called with mu held.
func (v *view) change(u *unstructured.Unstructured, selected fields.Selector, deleted, initial bool, out func(*unstructured.Unstructured) *unstructured.Unstructured) {
	key, err := toolscache.MetaNamespaceKeyFunc(u)
	if err != nil {
		return
	}
	prev, had := v.known[key]
	rv, versioned := versionOf(u)
	// a change older than what the view told of is passed over
	if versioned && had && !deleted {
		if prv, ok := versionOf(prev); ok && rv < prv {
			return
		}
	}
	matches := !deleted && v.k.matches(v.q, selected, u)
	if ns := u.GetNamespace(); versioned && (had || matches) && rv > v.newest[ns] {
		v.newest[ns] = rv
	}
	if !matches {
		if had {
			delete(v.known, key)
			v.emit(viewEvent{typ: watch.Deleted, obj: prev})
		}
		return
	}
	if had && prev.GetResourceVersion() == u.GetResourceVersion() {
		return
	}
	o := out(u)
	v.known[key] = o
	if had {
		v.emit(viewEvent{typ: watch.Modified, obj: o, old: prev})
	} else {
		v.emit(viewEvent{typ: watch.Added, obj: o, initial: initial})
	}
}

// emit queues a change. It is called with mu held.
func (v *view) emit(e viewEvent) {
	v.queue = append(v.queue, e)
	v.emitted++
	v.notify()
}

// synced reports whether the view has passed on what its sources held when
// it was bound to them. Once it has, it stays synced, whatever changes since.
func (v *view) synced() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.told {
		return true
	}
	if v.initial < 0 {
		for _, reg := range v.bound {
			if !reg.HasSynced() {
				return false
			}
		}
		v.initial = v.emitted
	}
	v.told = v.delivered >= v.initial
	return v.told
}

func (v *view) notify() {
	select {
	case v.signal <- struct{}{}:
	default:
	}
}

// pump passes on the changes queued, in order, until the view is stopped.
func (v *view) pump() {
	defer v.sink.close()
	for {
		select {
		case <-v.done:
			return
		case <-v.signal:
		}
		v.mu.Lock()
		queue := v.queue
		v.queue = nil
		v.mu.Unlock()
		for _, e := range queue {
			if !v.sink.deliver(e, v.done) {
				return
			}
			v.mu.Lock()
			v.delivered++
			v.mu.Unlock()
		}
	}
}

// resyncing passes on each object the view told of as modified, unchanged,
// each period, as an informer's resync does.
func (v *view) resyncing() {
	t := time.NewTicker(v.resync)
	defer t.Stop()
	for {
		select {
		case <-v.done:
			return
		case <-t.C:
		}
		v.mu.Lock()
		for _, o := range v.known {
			v.emit(viewEvent{typ: watch.Modified, obj: o, old: o})
		}
		v.mu.Unlock()
	}
}

// The delays between a view's requests of the server that fail, or watches
// that end without an event, doubling from the first to the last.
const (
	minBackoff = 100 * time.Millisecond
	maxBackoff = 10 * time.Second
)

// serve continues the view from the server, until a source serves it again,
// or it is stopped: it lists, telling of what changed since what it told of,
// and watches from the list. A watch that ends is resumed from the last
// change it saw, or if that is too old, lists again. It is called with mu
// held.
func (v *view) serve() {
	ctx, cancel := context.WithCancel(logr.NewContext(context.Background(), v.k.logger))
	v.fallback = cancel
	r := v.k.request(v.q)
	go func() {
		rv := ""
		backoff := minBackoff
		// failed waits after a request that failed, or did nothing
		failed := func(err error) {
			if err != nil && ctx.Err() == nil {
				v.k.logger.Error(err, "continuing a watch from the server, which will be retried", "kind", v.k.gvk.String())
			}
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
			backoff = min(2*backoff, maxBackoff)
		}
		for ctx.Err() == nil {
			if rv == "" {
				var err error
				if rv, err = v.relist(ctx, r); err != nil || rv == "" {
					failed(err)
					continue
				}
			}
			start := time.Now()
			next, progressed, err := v.watch(ctx, r, rv)
			if progressed || time.Since(start) > maxBackoff {
				backoff = minBackoff
			}
			expired := err != nil && (apierrors.IsResourceExpired(err) || apierrors.IsGone(err))
			if rv = next; expired {
				rv = ""
				err = nil
			}
			if !progressed {
				failed(err)
			}
		}
	}()
}

// watch watches from the server from a resource version, telling of what
// changes, until the watch ends, or ctx does. It returns the resource
// version it saw last, to resume from, whether it saw any, and the error it
// ended with, if any.
func (v *view) watch(ctx context.Context, r serverRequest, rv string) (string, bool, error) {
	o := r.options
	o.ResourceVersion = rv
	o.AllowWatchBookmarks = true
	w, err := v.k.engine.Watch(ctx, o)
	if err != nil {
		return rv, false, err
	}
	defer w.Stop()
	// not every client's watch ends with its context
	defer context.AfterFunc(ctx, w.Stop)()
	progressed := false
	for e := range w.ResultChan() {
		if e.Err != nil {
			return rv, progressed, e.Err
		}
		if e.Object == nil {
			continue
		}
		if e.Type != watch.Bookmark {
			version := e.Object.GetResourceVersion()
			u, ok := r.held(e.Object)
			v.mu.Lock()
			if ctx.Err() != nil {
				v.mu.Unlock()
				return rv, progressed, nil
			}
			if ok {
				v.change(u, r.selected, e.Type == watch.Deleted, false, r.out)
			}
			v.mu.Unlock()
			rv, progressed = version, true
			continue
		}
		rv, progressed = e.Object.GetResourceVersion(), true
	}
	return rv, progressed, nil
}

// relist lists from the server what the view sees, tells of what changed
// since what it told of, and returns the list's resource version.
func (v *view) relist(ctx context.Context, r serverRequest) (string, error) {
	l, err := v.k.engine.List(ctx, r.options)
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	items := make([]*unstructured.Unstructured, 0, len(l.Items))
	for _, u := range l.Items {
		if key, err := toolscache.MetaNamespaceKeyFunc(u); err == nil {
			seen[key] = true
		}
		if u, ok := r.held(u); ok {
			items = append(items, u)
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if ctx.Err() != nil {
		return "", nil
	}
	for _, u := range items {
		v.change(u, r.selected, false, false, r.out)
	}
	for key, prev := range v.known {
		if !seen[key] {
			delete(v.known, key)
			v.emit(viewEvent{typ: watch.Deleted, obj: prev})
		}
	}
	return l.ResourceVersion, nil
}

// serverRequest is how a query is asked of the server, in place of the
// cache.
type serverRequest struct {
	options client.ListOptions
	// selected is the field selector the server selects by
	selected fields.Selector
	// held returns an object as the cache would hold it, transformed, or
	// false if its transform errs, when the cache would pass it over
	held func(*unstructured.Unstructured) (*unstructured.Unstructured, bool)
	// out returns an object held as the query sees it
	out func(*unstructured.Unstructured) *unstructured.Unstructured
}

// request returns how to ask the server for what a query selects. The
// server isn't asked to select by fields the cache indexes, which it may not
// know, or may have other values of: whole objects are asked for, for the
// index to select.
func (k *kindCache) request(q query) serverRequest {
	r := serverRequest{
		options:  client.ListOptions{GVK: k.gvk, Namespace: q.namespace, MetadataOnly: q.metadata},
		selected: fields.Everything(),
		held:     func(u *unstructured.Unstructured) (*unstructured.Unstructured, bool) { return u, true },
		out:      func(u *unstructured.Unstructured) *unstructured.Unstructured { return u },
	}
	if q.labels != nil {
		r.options.LabelSelector = q.labels.String()
	}
	if q.fields != nil {
		var asked []fields.Selector
		for _, req := range q.fields.Requirements() {
			if _, ok := k.index(req.Field); ok && !everyKindsField(req.Field) {
				r.options.MetadataOnly = false
				continue
			}
			asked = append(asked, fieldSelector(req))
		}
		r.selected = fields.AndSelectors(asked...)
		r.options.FieldSelector = r.selected.String()
	}
	if k.transform != nil {
		r.held = func(u *unstructured.Unstructured) (*unstructured.Unstructured, bool) {
			key := client.KeyOf(u)
			out, err := k.transform(u)
			if err != nil {
				k.logger.Error(err, "transforming an object, which is passed over", "kind", k.gvk.String(), "object", key.String())
				return nil, false
			}
			return out, true
		}
	}
	if q.metadata && !r.options.MetadataOnly {
		r.out = client.StripToMetadata
	}
	return r
}

// versionOf returns an object's resource version as a number, as an API
// server of etcd's are, which order its changes, or false if it isn't one,
// when the view doesn't order them.
func versionOf(u *unstructured.Unstructured) (uint64, bool) {
	return parseVersion(u.GetResourceVersion())
}

func parseVersion(rv string) (uint64, bool) {
	n, err := strconv.ParseUint(rv, 10, 64)
	return n, err == nil && n > 0
}

// channelSink passes a view's changes on to a watch's channel.
type channelSink struct {
	result chan client.Event[*unstructured.Unstructured]
}

func newChannelSink() *channelSink {
	return &channelSink{result: make(chan client.Event[*unstructured.Unstructured])}
}

func (c *channelSink) deliver(e viewEvent, done <-chan struct{}) bool {
	select {
	case c.result <- client.Event[*unstructured.Unstructured]{Type: e.typ, Object: e.obj.DeepCopy()}:
		return true
	case <-done:
		return false
	}
}

func (c *channelSink) close() { close(c.result) }

// watcher returns a view as a watch of its channel.
func (c *channelSink) watcher(v *view) client.Watcher[*unstructured.Unstructured] {
	return viewWatcher{v: v, c: c}
}

type viewWatcher struct {
	v *view
	c *channelSink
}

func (w viewWatcher) Stop() { w.v.Stop() }
func (w viewWatcher) ResultChan() <-chan client.Event[*unstructured.Unstructured] {
	return w.c.result
}

// handlerSink passes a view's changes on to a handler.
type handlerSink struct{ h Handler }

func (s handlerSink) deliver(e viewEvent, done <-chan struct{}) bool {
	select {
	case <-done:
		return false
	default:
	}
	switch e.typ {
	case watch.Added:
		s.h.OnAdd(e.obj.DeepCopy(), e.initial)
	case watch.Modified:
		s.h.OnUpdate(e.old.DeepCopy(), e.obj.DeepCopy())
	case watch.Deleted:
		s.h.OnDelete(e.obj.DeepCopy())
	}
	return true
}

func (handlerSink) close() {}
