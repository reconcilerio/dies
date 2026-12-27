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
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	discoveryfake "k8s.io/client-go/discovery/fake"
	clienttesting "k8s.io/client-go/testing"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/stream"
)

// engine is the fake's untyped client: the dynamic client of the fake
// dynamic client, which also serves streams, of the fake's handlers, and
// discovers its kinds, for every typed client of it.
type engine struct {
	client.Client
	c *Client
}

var (
	_ stream.Server     = (*engine)(nil)
	_ client.Discoverer = (*engine)(nil)
)

func (e *engine) Untyped() client.Client { return e }

// streamHandlers are the handlers a test serves streams by.
type streamHandlers struct {
	mu          sync.Mutex
	logs        func(ctx context.Context, key client.ObjectKey, opts *corev1.PodLogOptions) (io.ReadCloser, error)
	exec        func(ctx context.Context, req stream.ExecRequest, streams stream.Streams) error
	portForward func(ctx context.Context, key client.ObjectKey, port uint16, conn net.Conn) error
	proxy       func(ctx context.Context, req stream.ProxyRequest) (io.ReadCloser, error)
}

// ReactLogs serves the logs of pods, which reconciler.io/dies/client/v2/stream's
// Logs reads, of a pod that exists. Without it, a pod's logs aren't served.
func (c *Client) ReactLogs(fn func(ctx context.Context, key client.ObjectKey, opts *corev1.PodLogOptions) (io.ReadCloser, error)) {
	c.streams.mu.Lock()
	defer c.streams.mu.Unlock()
	c.streams.logs = fn
}

// ReactExec serves execs and attaches, which stream's Exec and Attach send,
// to pods that exist, writing what the command would to the streams, and
// reading its stdin. Without it, they aren't served.
func (c *Client) ReactExec(fn func(ctx context.Context, req stream.ExecRequest, streams stream.Streams) error) {
	c.streams.mu.Lock()
	defer c.streams.mu.Unlock()
	c.streams.exec = fn
}

// ReactPortForward serves the connections stream's PortForward forwards to
// ports of pods that exist, as the pod's port would. Without it, they
// aren't served.
func (c *Client) ReactPortForward(fn func(ctx context.Context, key client.ObjectKey, port uint16, conn net.Conn) error) {
	c.streams.mu.Lock()
	defer c.streams.mu.Unlock()
	c.streams.portForward = fn
}

// ReactProxy serves the requests of the proxies of objects that exist,
// which stream's Proxy sends. Without it, they aren't served.
func (c *Client) ReactProxy(fn func(ctx context.Context, req stream.ProxyRequest) (io.ReadCloser, error)) {
	c.streams.mu.Lock()
	defer c.streams.mu.Unlock()
	c.streams.proxy = fn
}

// exists returns an error if an object doesn't exist.
func (e *engine) exists(ctx context.Context, gvk schema.GroupVersionKind, key client.ObjectKey) error {
	_, err := e.Get(ctx, key, client.OfKind(gvk))
	return err
}

func unserved(what string, key client.ObjectKey, react string) error {
	return apierrors.NewMethodNotSupported(corev1.Resource("pods/"+what), fmt.Sprintf("%s of %s (the fake has no handler of it: add one with %s)", what, key, react))
}

var podGVK = corev1.SchemeGroupVersion.WithKind("Pod")

func (e *engine) Logs(ctx context.Context, key client.ObjectKey, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
	if err := e.exists(ctx, podGVK, key); err != nil {
		return nil, err
	}
	e.c.streams.mu.Lock()
	fn := e.c.streams.logs
	e.c.streams.mu.Unlock()
	if fn == nil {
		return nil, unserved("log", key, "ReactLogs")
	}
	return fn(ctx, key, opts)
}

func (e *engine) Exec(ctx context.Context, req stream.ExecRequest, streams stream.Streams) error {
	if err := e.exists(ctx, podGVK, req.Key); err != nil {
		return err
	}
	e.c.streams.mu.Lock()
	fn := e.c.streams.exec
	e.c.streams.mu.Unlock()
	if fn == nil {
		return unserved(req.Subresource, req.Key, "ReactExec")
	}
	return fn(ctx, req, streams)
}

func (e *engine) PortForward(ctx context.Context, key client.ObjectKey, port uint16, conn net.Conn) error {
	if err := e.exists(ctx, podGVK, key); err != nil {
		return err
	}
	e.c.streams.mu.Lock()
	fn := e.c.streams.portForward
	e.c.streams.mu.Unlock()
	if fn == nil {
		return unserved("portforward", key, "ReactPortForward")
	}
	return fn(ctx, key, port, conn)
}

func (e *engine) Proxy(ctx context.Context, req stream.ProxyRequest) (io.ReadCloser, error) {
	if err := e.exists(ctx, req.GVK, req.Key); err != nil {
		return nil, err
	}
	e.c.streams.mu.Lock()
	fn := e.c.streams.proxy
	e.c.streams.mu.Unlock()
	if fn == nil {
		return nil, unserved("proxy", req.Key, "ReactProxy")
	}
	return fn(ctx, req)
}

// Discovery returns a discovery client of the fake's kinds: those of its
// scheme's resources, those declared, and those of the custom resource
// definitions written, as of each request of it, as a server's is.
func (e *engine) Discovery() discovery.DiscoveryInterface {
	return &liveDiscovery{FakeDiscovery: &discoveryfake.FakeDiscovery{Fake: &clienttesting.Fake{}}, t: e.c.tracker}
}

// liveDiscovery is a fake discovery client of the kinds the fake serves as
// of each request.
type liveDiscovery struct {
	*discoveryfake.FakeDiscovery
	t  *managedTracker
	mu sync.Mutex
}

// refresh reads the kinds served, and holds them, for the request they're
// read for, until the function it returns is called.
func (d *liveDiscovery) refresh() func() {
	d.mu.Lock()
	d.Resources = d.t.apiResources()
	return d.mu.Unlock
}

func (d *liveDiscovery) ServerGroups() (*metav1.APIGroupList, error) {
	defer d.refresh()()
	return d.FakeDiscovery.ServerGroups()
}

func (d *liveDiscovery) ServerResourcesForGroupVersion(gv string) (*metav1.APIResourceList, error) {
	defer d.refresh()()
	return d.FakeDiscovery.ServerResourcesForGroupVersion(gv)
}

func (d *liveDiscovery) ServerGroupsAndResources() ([]*metav1.APIGroup, []*metav1.APIResourceList, error) {
	defer d.refresh()()
	return d.FakeDiscovery.ServerGroupsAndResources()
}

func (d *liveDiscovery) ServerPreferredResources() ([]*metav1.APIResourceList, error) {
	defer d.refresh()()
	return d.FakeDiscovery.ServerPreferredResources()
}

func (d *liveDiscovery) ServerPreferredNamespacedResources() ([]*metav1.APIResourceList, error) {
	defer d.refresh()()
	return d.FakeDiscovery.ServerPreferredNamespacedResources()
}

// apiResources returns the resources of the kinds the fake serves, by
// group version, as discovery returns them.
func (t *managedTracker) apiResources() []*metav1.APIResourceList {
	t.rmu.RLock()
	resources := maps.Clone(t.resources)
	t.rmu.RUnlock()
	byGV := map[string]*metav1.APIResourceList{}
	verbs := metav1.Verbs{"create", "delete", "deletecollection", "get", "list", "patch", "update", "watch"}
	for _, gvk := range slices.SortedFunc(maps.Keys(resources), func(a, b schema.GroupVersionKind) int {
		return strings.Compare(a.String(), b.String())
	}) {
		r := resources[gvk].Named(gvk)
		gv := gvk.GroupVersion().String()
		l := byGV[gv]
		if l == nil {
			l = &metav1.APIResourceList{GroupVersion: gv}
			byGV[gv] = l
		}
		l.APIResources = append(l.APIResources, metav1.APIResource{Name: r.Plural, SingularName: r.Singular, Namespaced: r.Namespaced, Kind: gvk.Kind, Verbs: verbs})
		for _, sub := range r.Subresources {
			l.APIResources = append(l.APIResources, metav1.APIResource{Name: r.Plural + "/" + sub, Namespaced: r.Namespaced, Kind: gvk.Kind, Verbs: metav1.Verbs{"get", "patch", "update"}})
		}
	}
	out := make([]*metav1.APIResourceList, 0, len(byGV))
	for _, gv := range slices.Sorted(maps.Keys(byGV)) {
		out = append(out, byGV[gv])
	}
	return out
}
