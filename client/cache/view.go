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
	"strconv"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/watch"
	toolscache "k8s.io/client-go/tools/cache"

	"reconciler.io/dies/client/v2"
)

// A view is of what a watch served from the cache, or a handler, sees: of
// the sources that serve its query, whose changes it passes on, telling of
// each object once, as a watch of the server would. A handover moves it to
// other sources, of which it passes on only what changed. When no source
// serves it any more, as when its informers stop, it continues from the
// server, watching from where its sources were, and back to the cache if a
// source serves it again.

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
	// pending counts the changes queued, or being passed on
	pending  int
	fallback context.CancelFunc
	signal   chan struct{}
	// seen is the newest resource version the view saw of the server, while
	// it continued from it; floor is it as of the view's move back to the
	// cache, whose sources may lag behind it, of which a change that old
	// is passed over, so that the view never goes back
	seen  uint64
	floor uint64

	done chan struct{}
	once sync.Once
}

func newView(k *kindCache, q query, s sink, resync time.Duration) *view {
	v := &view{
		k:      k,
		q:      q,
		sink:   s,
		resync: resync,
		bound:  map[*source]toolscache.ResourceEventHandlerRegistration{},
		known:  map[string]*unstructured.Unstructured{},
		signal: make(chan struct{}, 1),
		done:   make(chan struct{}),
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
		rv := ""
		for s := range v.bound {
			rv = s.inf.LastSyncResourceVersion()
		}
		v.unbindAll()
		v.serve(rv)
		return
	}
	moved := false
	if v.fallback != nil {
		v.fallback()
		v.fallback = nil
		v.floor = v.seen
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
			if obj, ok, _ := s.inf.GetIndexer().GetByKey(key); ok && v.k.matches(v.q, obj.(*unstructured.Unstructured)) {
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
	v.change(u, deleted, initial, func(u *unstructured.Unstructured) *unstructured.Unstructured { return s.out(u, v.q.metadata, false) })
}

// change passes on a change to an object: as added, of one it hasn't told
// of; modified, of one whose resource version it hasn't; deleted, of one it
// told of that was deleted or is no longer selected. It is called with mu
// held.
func (v *view) change(u *unstructured.Unstructured, deleted, initial bool, out func(*unstructured.Unstructured) *unstructured.Unstructured) {
	key, err := toolscache.MetaNamespaceKeyFunc(u)
	if err != nil {
		return
	}
	prev, had := v.known[key]
	// a change older than what the view told of is passed over, as of a
	// source behind the server the view continued from: an object it hasn't
	// told of, of a version it saw past, was deleted since
	if rv, ok := versionOf(u); ok && !deleted {
		if had {
			if prv, ok := versionOf(prev); ok && rv < prv {
				return
			}
		} else if rv <= v.floor {
			return
		}
	}
	if deleted || !v.k.matches(v.q, u) {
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
	v.pending++
	v.notify()
}

// synced reports whether the view has passed on what its sources held
// when it was bound to them: each has told it of them, and the changes
// queued have been passed on.
func (v *view) synced() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pending > 0 {
		return false
	}
	for _, reg := range v.bound {
		if !reg.HasSynced() {
			return false
		}
	}
	return true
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
			v.pending--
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

// serve continues the view from the server, watching from a resource
// version, until a source serves it again, or it is stopped. A watch that
// ends is resumed from the last change it saw; one too old to resume lists,
// telling of what changed since, and watches from the list. It is called
// with mu held.
func (v *view) serve(rv string) {
	ctx, cancel := context.WithCancel(context.Background())
	v.fallback = cancel
	opts := func(rv string) client.ListOptions {
		o := client.ListOptions{GVK: v.k.gvk, Namespace: v.q.namespace, MetadataOnly: v.q.metadata}
		if v.q.labels != nil {
			o.LabelSelector = v.q.labels.String()
		}
		if v.q.fields != nil {
			o.FieldSelector = v.q.fields.String()
		}
		o.ResourceVersion = rv
		return o
	}
	same := func(u *unstructured.Unstructured) *unstructured.Unstructured { return u }
	go func() {
		backoff := 100 * time.Millisecond
		for ctx.Err() == nil {
			if rv == "" {
				rv = v.relist(ctx, opts(""))
				continue
			}
			o := opts(rv)
			o.AllowWatchBookmarks = true
			w, err := v.k.engine.Watch(ctx, o)
			if err != nil {
				if apierrors.IsResourceExpired(err) || apierrors.IsGone(err) {
					rv = ""
					continue
				}
				select {
				case <-ctx.Done():
				case <-time.After(backoff):
				}
				backoff = min(2*backoff, 10*time.Second)
				continue
			}
			for e := range w.ResultChan() {
				if e.Err != nil {
					if apierrors.IsResourceExpired(e.Err) || apierrors.IsGone(e.Err) {
						rv = ""
					}
					break
				}
				if e.Object == nil {
					continue
				}
				rv = e.Object.GetResourceVersion()
				v.mu.Lock()
				if n, ok := versionOf(e.Object); ok && n > v.seen {
					v.seen = n
				}
				v.mu.Unlock()
				if e.Type == watch.Bookmark {
					continue
				}
				v.mu.Lock()
				if ctx.Err() == nil {
					v.change(e.Object, e.Type == watch.Deleted, false, same)
				}
				v.mu.Unlock()
			}
			w.Stop()
		}
	}()
}

// relist lists from the server what the view sees, tells of what changed
// since what it told of, and returns the list's resource version, or "" if
// it couldn't list.
func (v *view) relist(ctx context.Context, o client.ListOptions) string {
	l, err := v.k.engine.List(ctx, o)
	if err != nil {
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
		return ""
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if ctx.Err() != nil {
		return ""
	}
	seen := map[string]bool{}
	for _, u := range l.Items {
		if key, err := toolscache.MetaNamespaceKeyFunc(u); err == nil {
			seen[key] = true
		}
		v.change(u, false, false, func(u *unstructured.Unstructured) *unstructured.Unstructured { return u })
	}
	for key, prev := range v.known {
		if !seen[key] {
			delete(v.known, key)
			v.emit(viewEvent{typ: watch.Deleted, obj: prev})
		}
	}
	if n, err := strconv.ParseUint(l.ResourceVersion, 10, 64); err == nil && n > v.seen {
		v.seen = n
	}
	return l.ResourceVersion
}

// versionOf returns an object's resource version as a number, as an API
// server of etcd's are, which order its changes, or false if it isn't one,
// when the view doesn't order them.
func versionOf(u *unstructured.Unstructured) (uint64, bool) {
	n, err := strconv.ParseUint(u.GetResourceVersion(), 10, 64)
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

var _ = metav1.Now
