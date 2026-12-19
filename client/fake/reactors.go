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
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	clienttesting "k8s.io/client-go/testing"

	"reconciler.io/dies/client/v2"
)

// The helpers below react to the requests the fake is sent, by their kind,
// rather than the resource the fake dynamic client's reactors match: of
// each version of the kind, unless the kind has a version; of a kind the
// scheme registers, or one declared, or one a custom resource definition
// written defines. Each is prepended to the fake dynamic client's
// reactors, so the last added reacts first, before the fake serves the
// request; a request it doesn't react to is passed on.
//
// The requests a cache serves aren't sent to the fake, so these don't see
// them: a test of a read the server fails reads with client.Uncached.

// MatchOption narrows the requests a reaction reacts to.
type MatchOption func(*matcher)

// Named reacts to the requests of an object of a name, in a namespace, or
// "" of a cluster-scoped kind. A list, watch or collection delete names no
// object, so it isn't reacted to.
func Named(namespace, name string) MatchOption {
	return func(m *matcher) {
		m.namespace, m.hasNamespace = namespace, true
		m.name = name
	}
}

// InNamespace reacts to the requests in a namespace: of an object in it,
// or of the objects in it.
func InNamespace(namespace string) MatchOption {
	return func(m *matcher) { m.namespace, m.hasNamespace = namespace, true }
}

// Subresource reacts to the requests of a subresource, such as "status",
// rather than of the main resource.
func Subresource(subresource string) MatchOption {
	return func(m *matcher) { m.subresource = subresource }
}

// Times reacts to the first n requests that match, and passes on the rest.
func Times(n int) MatchOption {
	return func(m *matcher) { m.times = int64(n) }
}

// matcher matches requests of a verb, or "*" any, of a kind.
type matcher struct {
	c            *Client
	verb         string
	gvk          schema.GroupVersionKind
	namespace    string
	hasNamespace bool
	name         string
	subresource  string
	times        int64
	reacted      atomic.Int64
}

func (c *Client) matcher(verb string, gvk schema.GroupVersionKind, opts []MatchOption) *matcher {
	m := &matcher{c: c, verb: verb, gvk: gvk}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// kindOf returns the kind of a resource requested.
func (c *Client) kindOf(gvr schema.GroupVersionResource) (schema.GroupVersionKind, bool) {
	gvk, err := c.RESTMapper().KindFor(gvr)
	return gvk, err == nil
}

// sameKind reports whether a kind is of another, of any version if it has
// none.
func sameKind(want, got schema.GroupVersionKind) bool {
	if want.Version == "" {
		return want.GroupKind() == got.GroupKind()
	}
	return want == got
}

// matches reports whether a request matches, without counting it.
func (m *matcher) matches(action clienttesting.Action) bool {
	if m.verb != "*" && action.GetVerb() != m.verb {
		return false
	}
	gvk, ok := m.c.kindOf(action.GetResource())
	if !ok || !sameKind(m.gvk, gvk) {
		return false
	}
	if action.GetSubresource() != m.subresource {
		return false
	}
	if m.hasNamespace && action.GetNamespace() != m.namespace {
		return false
	}
	if m.name != "" && nameOf(action) != m.name {
		return false
	}
	return true
}

// react reports whether to react to a request: one that matches, of the
// first times, if limited.
func (m *matcher) react(action clienttesting.Action) bool {
	if !m.matches(action) {
		return false
	}
	if m.times > 0 && m.reacted.Add(1) > m.times {
		return false
	}
	return true
}

// nameOf returns the name of the object a request is of: the name a get,
// patch or delete names, or of the object a create or update sends; or ""
// of a request of no object. The actions are matched by the methods they
// have, as several kinds of action have the same.
func nameOf(action clienttesting.Action) string {
	switch a := action.(type) {
	case interface{ GetName() string }:
		return a.GetName()
	case interface{ GetObject() runtime.Object }:
		if o, err := meta.Accessor(a.GetObject()); err == nil {
			return o.GetName()
		}
	}
	return ""
}

// InduceFailure fails the requests of a verb, or "*" any, of a kind, with
// an error, such as a conflict, one an API server's admission would
// return, or, of a watch, one of an interrupted connection, which an
// informer resumes from:
//
//	c.InduceFailure("update", podGVK, apierrors.NewConflict(...), fake.Named("default", "web"), fake.Times(1))
func (c *Client) InduceFailure(verb string, gvk schema.GroupVersionKind, err error, opts ...MatchOption) {
	m := c.matcher(verb, gvk, opts)
	c.Dynamic.PrependReactor("*", "*", func(action clienttesting.Action) (bool, runtime.Object, error) {
		if !m.react(action) {
			return false, nil, nil
		}
		return true, nil, err
	})
	if verb == "watch" || verb == "*" {
		c.Dynamic.PrependWatchReactor("*", func(action clienttesting.Action) (bool, watch.Interface, error) {
			if !m.react(action) {
				return false, nil, nil
			}
			return true, nil, err
		})
	}
}

// React reacts to the requests of a verb, or "*" any, of objects of type
// O, of the kind the scheme registers O as: it is given the object the
// request sends, as an O, or the zero O for a request that sends none, such
// as a get, a patch or a delete; and returns whether it handled the
// request, and if so, the object the request returns, or the zero O for
// none, and its error. A request it doesn't handle is passed on. It panics
// if the scheme doesn't register O; [ReactKind] reacts to a kind given.
//
//	fake.React(c, "create", func(_ clienttesting.Action, pod *diecorev1.PodDie) (bool, *diecorev1.PodDie, error) {
//		return false, nil, nil // observe, and pass on
//	})
func React[O client.Object](c *Client, verb string, fn func(action clienttesting.Action, obj O) (handled bool, out O, err error), opts ...MatchOption) {
	ReactKind(c, verb, client.For[O](c).Kind(), fn, opts...)
}

// ReactKind is [React], of a kind given, for a type the scheme doesn't
// register, such as an unstructured object or a duck type.
func ReactKind[O client.Object](c *Client, verb string, gvk schema.GroupVersionKind, fn func(action clienttesting.Action, obj O) (handled bool, out O, err error), opts ...MatchOption) {
	m := c.matcher(verb, gvk, opts)
	var zero O
	c.Dynamic.PrependReactor("*", "*", func(action clienttesting.Action) (bool, runtime.Object, error) {
		if !m.react(action) {
			return false, nil, nil
		}
		gvk, _ := c.kindOf(action.GetResource())
		in := zero
		// the object a create or update sends
		var sent runtime.Object
		if a, ok := action.(interface{ GetObject() runtime.Object }); ok {
			sent = a.GetObject()
		}
		if u, ok := sent.(*unstructured.Unstructured); ok {
			decoded, err := client.FromUnstructured(c.Scheme(), u, likeOf(zero))
			if err != nil {
				return true, nil, err
			}
			in = decoded.(O)
		}
		handled, out, err := fn(action, in)
		if !handled {
			return false, nil, nil
		}
		if err != nil || isNil(out) {
			return true, nil, err
		}
		u, err := client.ToUnstructured(c.Scheme(), out, gvk)
		if err != nil {
			return true, nil, err
		}
		return true, u, nil
	})
}

// InterruptWatches stops the open watches of a kind, as a connection
// dropped would, whose watchers see their results end, and returns how
// many it stopped.
func (c *Client) InterruptWatches(gvk schema.GroupVersionKind, opts ...MatchOption) int {
	m := c.matcher("watch", gvk, opts)
	stopped := 0
	for _, w := range c.watches.matching(c, m) {
		w.Stop()
		stopped++
	}
	return stopped
}

// OpenWatches returns how many watches of a kind are open: started, and
// not stopped by their watcher, or interrupted.
func (c *Client) OpenWatches(gvk schema.GroupVersionKind, opts ...MatchOption) int {
	return len(c.watches.matching(c, c.matcher("watch", gvk, opts)))
}

// ActionsOf returns the requests the fake was sent of a kind, of each verb
// given, or of any if none are.
func (c *Client) ActionsOf(gvk schema.GroupVersionKind, verbs ...string) []clienttesting.Action {
	var out []clienttesting.Action
	for _, a := range c.Dynamic.Actions() {
		got, ok := c.kindOf(a.GetResource())
		if !ok || !sameKind(gvk, got) {
			continue
		}
		if len(verbs) > 0 && !slices.Contains(verbs, a.GetVerb()) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// watchRegistry is the open watches the fake serves.
type watchRegistry struct {
	mu   sync.Mutex
	open map[*openWatch]struct{}
}

type openWatch struct {
	watch.Interface
	r         *watchRegistry
	gvr       schema.GroupVersionResource
	namespace string
	once      sync.Once
}

func (w *openWatch) Stop() {
	w.once.Do(func() {
		w.r.mu.Lock()
		delete(w.r.open, w)
		w.r.mu.Unlock()
		w.Interface.Stop()
	})
}

func (r *watchRegistry) add(gvr schema.GroupVersionResource, namespace string, w watch.Interface) watch.Interface {
	ow := &openWatch{Interface: w, r: r, gvr: gvr, namespace: namespace}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open[ow] = struct{}{}
	return ow
}

// matching returns the open watches a matcher matches: of its kind, and
// namespace, if it has one.
func (r *watchRegistry) matching(c *Client, m *matcher) []*openWatch {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*openWatch
	for w := range r.open {
		gvk, ok := c.kindOf(w.gvr)
		if !ok || !sameKind(m.gvk, gvk) {
			continue
		}
		if m.hasNamespace && w.namespace != m.namespace {
			continue
		}
		out = append(out, w)
	}
	return out
}

// likeOf returns a value of a type to decode as: the value, or a new value
// of its type if it is a nil pointer.
func likeOf[O client.Object](o O) client.Object {
	if !isNil(o) {
		return o
	}
	return reflectNew(o)
}

func isNil(o any) bool {
	if o == nil {
		return true
	}
	v := reflect.ValueOf(o)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

func reflectNew[O client.Object](o O) client.Object {
	return reflect.New(reflect.TypeOf(o).Elem()).Interface().(client.Object)
}
