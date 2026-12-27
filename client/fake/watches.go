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

package fake

import (
	"fmt"
	"strconv"
	"sync"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	clienttesting "k8s.io/client-go/testing"
)

// The fake watches as the API server does: a watch from no resource
// version, or "0", starts with an ADDED event of each object; one from a
// resource version replays what happened since, of a history of each
// resource's recent events, or is expired, if it is older than the
// history; one that sends initial events, a streaming list, ends them with
// a bookmark. A watch sees the objects its label and field selectors
// select: one a change makes them select is added, and one it makes them no
// longer select is deleted.

// historyLimit is how many of each resource's events the fake keeps, to
// watch from.
const historyLimit = 1000

// event is a change to an object, of its resource version, and the object
// before it, if it was held.
type event struct {
	rv  int64
	typ watch.EventType
	obj *unstructured.Unstructured
	old *unstructured.Unstructured
}

// selected returns the event as a watch of the objects a selector selects
// sees it, or false if it doesn't: a change of an object to one it selects is
// its addition, and to one it doesn't, its deletion, as it was.
func (e event) selected(selects func(*unstructured.Unstructured) bool) (watch.Event, bool) {
	typ, obj := e.typ, e.obj
	if typ == watch.Modified && e.old != nil {
		switch was, is := selects(e.old), selects(e.obj); {
		case was && !is:
			obj = e.old.DeepCopy()
			obj.SetResourceVersion(e.obj.GetResourceVersion())
			return watch.Event{Type: watch.Deleted, Object: obj}, true
		case !was && is:
			typ = watch.Added
		}
	}
	if !selects(obj) {
		return watch.Event{}, false
	}
	return watch.Event{Type: typ, Object: obj.DeepCopy()}, true
}

// history is a resource's recent events.
type history struct {
	events []event
	// truncated is whether events were dropped, older than the first held
	truncated bool
}

// recorder is the tracker of the objects held, which records each change
// in its resource's history, and passes it on to the watches of the
// resource.
type recorder struct {
	clienttesting.ObjectTracker
	nextRV func() string

	mu      sync.Mutex
	history map[schema.GroupVersionResource]*history
	watches map[schema.GroupVersionResource]map[*resourceWatch]struct{}
}

func newRecorder(base clienttesting.ObjectTracker, nextRV func() string) *recorder {
	return &recorder{
		ObjectTracker: base,
		nextRV:        nextRV,
		history:       map[schema.GroupVersionResource]*history{},
		watches:       map[schema.GroupVersionResource]map[*resourceWatch]struct{}{},
	}
}

// before returns the object held that a write of another will replace, or nil
// if there is none. It is called with mu held.
func (r *recorder) before(gvr schema.GroupVersionResource, obj runtime.Object, ns string) *unstructured.Unstructured {
	acc, err := meta.Accessor(obj)
	if err != nil {
		return nil
	}
	held, err := r.Get(gvr, ns, acc.GetName())
	if err != nil {
		return nil
	}
	u, ok := held.(*unstructured.Unstructured)
	if !ok {
		return nil
	}
	return u.DeepCopy()
}

// record records a change to an object, which was old, or nil, and passes it
// on. It is called with mu held.
func (r *recorder) record(gvr schema.GroupVersionResource, typ watch.EventType, obj runtime.Object, old *unstructured.Unstructured) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return
	}
	u = u.DeepCopy()
	rv, _ := strconv.ParseInt(u.GetResourceVersion(), 10, 64)
	h := r.history[gvr]
	if h == nil {
		h = &history{}
		r.history[gvr] = h
	}
	e := event{rv: rv, typ: typ, obj: u, old: old}
	h.events = append(h.events, e)
	if len(h.events) > historyLimit {
		h.events = h.events[len(h.events)-historyLimit:]
		h.truncated = true
	}
	for w := range r.watches[gvr] {
		w.observe(e)
	}
}

func (r *recorder) Add(obj runtime.Object) error {
	return fmt.Errorf("fake: objects are held by Create, not Add")
}

func (r *recorder) Create(gvr schema.GroupVersionResource, obj runtime.Object, ns string, opts ...metav1.CreateOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ObjectTracker.Create(gvr, obj, ns, opts...); err != nil {
		return err
	}
	r.record(gvr, watch.Added, obj, nil)
	return nil
}

func (r *recorder) Update(gvr schema.GroupVersionResource, obj runtime.Object, ns string, opts ...metav1.UpdateOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.before(gvr, obj, ns)
	if err := r.ObjectTracker.Update(gvr, obj, ns, opts...); err != nil {
		return err
	}
	r.record(gvr, watch.Modified, obj, old)
	return nil
}

func (r *recorder) Patch(gvr schema.GroupVersionResource, obj runtime.Object, ns string, opts ...metav1.PatchOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.before(gvr, obj, ns)
	if err := r.ObjectTracker.Patch(gvr, obj, ns, opts...); err != nil {
		return err
	}
	r.record(gvr, watch.Modified, obj, old)
	return nil
}

func (r *recorder) Delete(gvr schema.GroupVersionResource, ns, name string, opts ...metav1.DeleteOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	obj, err := r.Get(gvr, ns, name)
	if err != nil {
		return err
	}
	if err := r.ObjectTracker.Delete(gvr, ns, name, opts...); err != nil {
		return err
	}
	// the deleted object is of the resource version of its deletion, as
	// the API server's watches see it
	obj = obj.DeepCopyObject()
	if o, err := meta.Accessor(obj); err == nil {
		o.SetResourceVersion(r.nextRV())
	}
	r.record(gvr, watch.Deleted, obj, nil)
	return nil
}

// Watch watches a resource's objects from now, of a namespace, or "" all.
func (r *recorder) Watch(gvr schema.GroupVersionResource, ns string, opts ...metav1.ListOptions) (watch.Interface, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.subscribe(gvr, func(u *unstructured.Unstructured) bool { return ns == "" || u.GetNamespace() == ns }, nil), nil
}

// subscribe returns a watch of a resource's changes an object selects,
// after initial events. It is called with mu held.
func (r *recorder) subscribe(gvr schema.GroupVersionResource, selects func(*unstructured.Unstructured) bool, initial []watch.Event) *resourceWatch {
	w := &resourceWatch{r: r, gvr: gvr, selects: selects, queue: initial, signal: make(chan struct{}, 1), result: make(chan watch.Event), done: make(chan struct{})}
	if r.watches[gvr] == nil {
		r.watches[gvr] = map[*resourceWatch]struct{}{}
	}
	r.watches[gvr][w] = struct{}{}
	w.notify()
	go w.pump()
	return w
}

// serveWatch serves a watch request, as the API server does.
func (t *managedTracker) serveWatch(a clienttesting.WatchActionImpl) (watch.Interface, error) {
	gvr, ns := a.GetResource(), a.GetNamespace()
	gvk, err := t.mapper.KindFor(gvr)
	if err != nil {
		return nil, err
	}
	ls, fs := a.WatchRestrictions.Labels, a.WatchRestrictions.Fields
	if err := t.checkFields(gvk, fs); err != nil {
		return nil, err
	}
	return t.watchFrom(gvr, gvk, ns, ls, fs, a.ListOptions)
}

func (t *managedTracker) watchFrom(gvr schema.GroupVersionResource, gvk schema.GroupVersionKind, ns string, ls labels.Selector, fs fields.Selector, opts metav1.ListOptions) (watch.Interface, error) {
	selects := func(u *unstructured.Unstructured) bool {
		return (ns == "" || u.GetNamespace() == ns) && t.selects(gvk, u, ls, fs)
	}
	r := t.recorder
	r.mu.Lock()
	defer r.mu.Unlock()
	current := func() ([]watch.Event, error) {
		obj, err := r.List(gvr, gvk, ns)
		if err != nil {
			return nil, err
		}
		l, ok := obj.(*unstructured.UnstructuredList)
		if !ok {
			return nil, fmt.Errorf("fake: listed a %T", obj)
		}
		var out []watch.Event
		for i := range l.Items {
			if u := &l.Items[i]; selects(u) {
				out = append(out, watch.Event{Type: watch.Added, Object: u.DeepCopy()})
			}
		}
		return out, nil
	}
	var initial []watch.Event
	switch {
	case opts.SendInitialEvents != nil && *opts.SendInitialEvents:
		if initial, err := current(); err != nil {
			return nil, err
		} else if opts.AllowWatchBookmarks {
			bookmark := &unstructured.Unstructured{}
			bookmark.SetGroupVersionKind(gvk)
			bookmark.SetResourceVersion(strconv.FormatInt(t.rv.Load(), 10))
			bookmark.SetAnnotations(map[string]string{metav1.InitialEventsAnnotationKey: "true"})
			return r.subscribe(gvr, selects, append(initial, watch.Event{Type: watch.Bookmark, Object: bookmark})), nil
		} else {
			return r.subscribe(gvr, selects, initial), nil
		}
	case opts.ResourceVersion == "" || opts.ResourceVersion == "0":
		var err error
		if initial, err = current(); err != nil {
			return nil, err
		}
	default:
		from, err := strconv.ParseInt(opts.ResourceVersion, 10, 64)
		if err != nil {
			return nil, apierrors.NewBadRequest(fmt.Sprintf("invalid resource version %q", opts.ResourceVersion))
		}
		h := r.history[gvr]
		if h != nil && h.truncated && len(h.events) > 0 && from < h.events[0].rv-1 {
			return nil, apierrors.NewResourceExpired(fmt.Sprintf("too old resource version: %d (%d)", from, h.events[0].rv-1))
		}
		if h != nil {
			for _, e := range h.events {
				if e.rv <= from {
					continue
				}
				if we, ok := e.selected(selects); ok {
					initial = append(initial, we)
				}
			}
		}
	}
	return r.subscribe(gvr, selects, initial), nil
}

// resourceWatch is a watch of a resource's changes, which it queues, so
// that a write is never held up by a watcher.
type resourceWatch struct {
	r       *recorder
	gvr     schema.GroupVersionResource
	selects func(*unstructured.Unstructured) bool

	mu     sync.Mutex
	queue  []watch.Event
	signal chan struct{}

	result chan watch.Event
	done   chan struct{}
	once   sync.Once
}

func (w *resourceWatch) ResultChan() <-chan watch.Event { return w.result }

func (w *resourceWatch) Stop() {
	w.once.Do(func() {
		close(w.done)
		w.r.mu.Lock()
		delete(w.r.watches[w.gvr], w)
		w.r.mu.Unlock()
	})
}

// observe queues a change, if the watch sees it. It is called with the
// recorder's mu held.
func (w *resourceWatch) observe(e event) {
	we, ok := e.selected(w.selects)
	if !ok {
		return
	}
	w.mu.Lock()
	w.queue = append(w.queue, we)
	w.mu.Unlock()
	w.notify()
}

func (w *resourceWatch) notify() {
	select {
	case w.signal <- struct{}{}:
	default:
	}
}

func (w *resourceWatch) pump() {
	defer close(w.result)
	for {
		select {
		case <-w.done:
			return
		case <-w.signal:
		}
		w.mu.Lock()
		queue := w.queue
		w.queue = nil
		w.mu.Unlock()
		for _, e := range queue {
			select {
			case w.result <- e:
			case <-w.done:
				return
			}
		}
	}
}
