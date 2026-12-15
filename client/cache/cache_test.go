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

package cache_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	clienttesting "k8s.io/client-go/testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var podGVK = schema.GroupVersionKind{Version: "v1", Kind: "Pod"}

var errBoom = errors.New("boom")

func pod(t *testing.T, namespace, name string) *diecorev1.PodDie {
	t.Helper()
	stamped, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set(namespace),
			m.Metadata().Name().Set(name),
			m.Spec().NodeName().Set("node-1"),
		)
	})
	dietesting.NoError(t, err)
	return stamped

}

func newCache(t *testing.T, opts ...cache.Option) (*fake.Client, *cache.Client) {
	t.Helper()
	f := fake.New(schemes.Default(), fake.WithObjects(pod(t, "a", "web"), pod(t, "b", "web")))
	return f, cache.New(f, opts...)
}

// failGets makes the server fail gets of pods, so that only gets the cache
// serves succeed.
func failGets(f *fake.Client) { f.InduceFailure("get", podGVK, errBoom) }

// failReads makes the server fail gets and lists of pods, so that only
// reads the cache serves succeed, and informers that start can't sync.
func failReads(f *fake.Client) {
	failGets(f)
	f.InduceFailure("list", podGVK, errBoom)
}

// open returns how many watches of pods of a namespace, or "" all, are open.
func open(f *fake.Client, namespace string) int {
	return f.OpenWatches(podGVK, fake.InNamespace(namespace))
}

func inform(t *testing.T, ctx context.Context, c *cache.Client, opts ...cache.InformOption) *cache.Informer {
	t.Helper()
	i, err := c.Inform(ctx, podGVK, opts...)
	dietesting.NoError(t, err)
	sync, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dietesting.NoError(t, i.WaitForSync(sync))
	return i
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func next(t *testing.T, w client.Watcher[*diecorev1.PodDie]) client.Event[*diecorev1.PodDie] {
	t.Helper()
	select {
	case e := <-w.ResultChan():
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
		return client.Event[*diecorev1.PodDie]{}
	}
}

func quiet(t *testing.T, w client.Watcher[*diecorev1.PodDie]) {
	t.Helper()
	select {
	case e := <-w.ResultChan():
		t.Fatalf("an event %s %s/%s", e.Type, e.Object.GetNamespace(), e.Object.GetName())
	case <-time.After(200 * time.Millisecond):
	}
}

// Reads of an informed kind are served from the cache.
func TestServedFromCache(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, c := newCache(t)
	pods := client.For[*diecorev1.PodDie](c)
	_, err := cache.Inform(ctx, pods)
	dietesting.NoError(t, err)
	inform(t, ctx, c)
	f.Dynamic.ClearActions()
	failReads(f)

	got, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "web"})
	dietesting.NoError(t, err)
	if got.Spec().NodeName().Get() != "node-1" {
		t.Errorf("got %s", die.Intent(got))
	}
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "missing"}); !apierrors.IsNotFound(err) {
		t.Errorf("a missing pod: %v", err)
	}
	all, err := pods.List(ctx)
	dietesting.NoError(t, err)
	inA, err := pods.List(ctx, client.InNamespace("a"))
	dietesting.NoError(t, err)
	if len(all.Items) != 2 || len(inA.Items) != 1 {
		t.Errorf("listed %d, %d in a", len(all.Items), len(inA.Items))
	}
	none, err := pods.List(ctx, client.MatchingLabels{"app": "other"})
	dietesting.NoError(t, err)
	if len(none.Items) != 0 {
		t.Errorf("selected %d", len(none.Items))
	}
	w, err := pods.Watch(ctx, client.InNamespace("a"))
	dietesting.NoError(t, err)
	defer w.Stop()
	if e := next(t, w); e.Type != watch.Added || e.Object.GetName() != "web" {
		t.Errorf("event %s %v", e.Type, e.Object)
	}
	if n := len(f.Dynamic.Actions()); n != 0 {
		t.Errorf("%d requests of the server: %v", n, f.Dynamic.Actions())
	}

	// unless they ask for the server; what the cache can't answer is an
	// error, of reading from the server, rather than a read of it, as
	// controller-runtime's cache has it
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "web"}, client.Uncached); !errors.Is(err, errBoom) {
		t.Errorf("an uncached get: %v", err)
	}
	if _, err := pods.List(ctx, client.Uncached); !errors.Is(err, errBoom) {
		t.Errorf("an uncached list: %v", err)
	}
	if _, err := pods.List(ctx, client.ListOptions{GVK: podGVK, ListOptions: metav1.ListOptions{FieldSelector: "spec.nodeName=node-1"}}); !cache.IsNotCached(err) {
		t.Errorf("a list by a field not indexed: %v", err)
	}
	if _, err := pods.List(ctx, client.ListOptions{GVK: podGVK, ListOptions: metav1.ListOptions{Continue: "next"}}); !cache.IsNotCached(err) {
		t.Errorf("a list continued: %v", err)
	}
	if _, err := pods.Watch(ctx, client.ListOptions{GVK: podGVK, ListOptions: metav1.ListOptions{ResourceVersion: "1"}}); !cache.IsNotCached(err) {
		t.Errorf("a watch from a resource version: %v", err)
	}
	// a resource version is ignored, as only the server honors it, and a
	// limit is the first items, which can't be continued
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "web"}, client.GetOptions{GVK: podGVK, GetOptions: metav1.GetOptions{ResourceVersion: "1"}}); err != nil {
		t.Errorf("a get of a resource version: %v", err)
	}
	first, err := pods.List(ctx, client.ListOptions{GVK: podGVK, ListOptions: metav1.ListOptions{Limit: 1}})
	dietesting.NoError(t, err)
	if len(first.Items) != 1 || first.Continue != "continue-not-supported" {
		t.Errorf("a list of a limit: %d items, continue %q", len(first.Items), first.Continue)
	}
	if n := len(f.Dynamic.Actions()); n != 2 {
		t.Errorf("%d requests of the server, of 2 uncached: %v", n, f.Dynamic.Actions())
	}

	// writes reach the cache by its watch
	_, err = pods.Create(ctx, pod(t, "a", "api"))
	dietesting.NoError(t, err)
	if e := next(t, w); e.Type != watch.Added || e.Object.GetName() != "api" {
		t.Errorf("event %s %v", e.Type, e.Object)
	}
	eventually(t, "the created pod is cached", func() bool {
		_, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "api"})
		return err == nil
	})
}

// A kind not informed is read from the server.
func TestNotInformed(t *testing.T) {
	ctx := context.Background()
	f, c := newCache(t)
	failReads(f)
	if _, err := client.For[*diecorev1.PodDie](c).Get(ctx, client.ObjectKey{Namespace: "a", Name: "web"}); !errors.Is(err, errBoom) {
		t.Errorf("get: %v", err)
	}
	if _, err := cache.Inform(ctx, client.For[*diecorev1.PodDie](f)); err == nil {
		t.Error("informed by a client that isn't a cache")
	}
}

// Informers of the same kind share one watch, which stops with the last.
func TestShared(t *testing.T) {
	f, c := newCache(t)
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	first := inform(t, ctx1, c)
	inform(t, ctx2, c)
	// the informers stream their list, as the fake serves streaming lists
	if watches, lists := len(f.ActionsOf(podGVK, "watch")), len(f.ActionsOf(podGVK, "list")); watches != 1 || lists != 0 {
		t.Errorf("%d watches, %d lists", watches, lists)
	}

	cancel1()
	<-first.Done()
	pods := client.For[*diecorev1.PodDie](c)
	_, err := pods.Create(context.Background(), pod(t, "a", "api"))
	dietesting.NoError(t, err)
	eventually(t, "the created pod is cached", func() bool {
		l, err := pods.List(context.Background())
		return err == nil && len(l.Items) == 3
	})
	if n := open(f, ""); n != 1 {
		t.Errorf("%d watches open while an informer informs", n)
	}

	cancel2()
	eventually(t, "the watch stops", func() bool { return open(f, "") == 0 })
}

// An interrupted watch resumes.
func TestResume(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, c := newCache(t)
	f.InduceFailure("watch", podGVK, apierrors.NewServiceUnavailable("interrupted"), fake.Times(2))
	inform(t, ctx, c)
	eventually(t, "the watch resumes", func() bool { return open(f, "") == 1 })
	pods := client.For[*diecorev1.PodDie](c)
	_, err := pods.Create(ctx, pod(t, "a", "api"))
	dietesting.NoError(t, err)
	eventually(t, "the created pod is cached", func() bool {
		_, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "api"})
		return err == nil
	})
}

// An informer of a namespace yields to one of all, and resumes when it
// stops.
func TestNamespaceYields(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, c := newCache(t)
	pods := client.For[*diecorev1.PodDie](c)
	inform(t, ctx, c, cache.Namespace("a"))
	// all namespaces aren't informed, so a list of all isn't the cache's:
	// it is the server's, asked for
	f.Dynamic.ClearActions()
	if _, err := pods.List(ctx); !cache.IsNotCached(err) {
		t.Errorf("a list of all namespaces: %v", err)
	}
	all, err := pods.List(ctx, client.Uncached)
	dietesting.NoError(t, err)
	if acts := f.Dynamic.Actions(); len(acts) != 1 || acts[0].GetVerb() != "list" || len(all.Items) != 2 {
		t.Errorf("listed %d by %v", len(all.Items), acts)
	}
	w, err := pods.Watch(ctx, client.InNamespace("a"))
	dietesting.NoError(t, err)
	defer w.Stop()
	if e := next(t, w); e.Type != watch.Added || e.Object.GetName() != "web" {
		t.Errorf("event %s %v", e.Type, e.Object)
	}

	allCtx, cancelAll := context.WithCancel(ctx)
	inform(t, allCtx, c)
	eventually(t, "a's watch stops", func() bool { return open(f, "a") == 0 && open(f, "") == 1 })
	failGets(f)
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "b", Name: "web"}); err != nil {
		t.Errorf("get in b: %v", err)
	}
	// the watch of a moved without an event, and goes on
	quiet(t, w)
	_, err = pods.Create(ctx, pod(t, "a", "api"))
	dietesting.NoError(t, err)
	if e := next(t, w); e.Type != watch.Added || e.Object.GetName() != "api" {
		t.Errorf("event %s %v", e.Type, e.Object)
	}

	cancelAll()
	eventually(t, "a's watch resumes, and the cluster's stops", func() bool { return open(f, "a") == 1 && open(f, "") == 0 })
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "api"}); err != nil {
		t.Errorf("get in a: %v", err)
	}
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "b", Name: "web"}); !cache.IsNotCached(err) {
		t.Errorf("get in b, no longer informed: %v", err)
	}
	quiet(t, w)
}

// An informer of metadata yields to one of whole objects.
func TestMetadataYields(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, c := newCache(t)
	metas := client.ForKind[*metav1.PartialObjectMetadata](c, podGVK)
	pods := client.For[*diecorev1.PodDie](c)
	if _, err := cache.Inform(ctx, metas); err != nil {
		t.Fatal(err)
	}
	inform(t, ctx, c, cache.MetadataOnly)
	inform(t, ctx, c, cache.Namespace("a"))
	// the source of metadata that excludes a replaces that of all once it
	// starts, which a handover does as it can, so it's waited for
	eventually(t, "a watch of metadata excludes a", func() bool {
		for _, a := range f.ActionsOf(podGVK, "watch") {
			if wa, ok := a.(clienttesting.WatchAction); ok && wa.GetWatchRestrictions().Fields.String() == "metadata.namespace!=a" {
				return true
			}
		}
		return false
	})
	failGets(f)

	m, err := metas.Get(ctx, client.ObjectKey{Namespace: "a", Name: "web"})
	dietesting.NoError(t, err)
	if m.Name != "web" || m.Kind != "Pod" || m.UID == "" {
		t.Errorf("metadata %+v", m)
	}
	if _, err := metas.Get(ctx, client.ObjectKey{Namespace: "b", Name: "web"}); err != nil {
		t.Errorf("metadata in b: %v", err)
	}
	ms, err := metas.List(ctx)
	dietesting.NoError(t, err)
	if len(ms.Items) != 2 {
		t.Errorf("listed metadata of %d", len(ms.Items))
	}
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "web"}); err != nil {
		t.Errorf("a pod in a: %v", err)
	}
	// a whole pod in b isn't cached
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "b", Name: "web"}); !cache.IsNotCached(err) {
		t.Errorf("a pod in b: %v", err)
	}
	u, err := c.Get(ctx, client.ObjectKey{Namespace: "b", Name: "web"}, client.OfKind(podGVK), client.MetadataOnly)
	dietesting.NoError(t, err)
	if _, ok := u.Object["spec"]; ok {
		t.Errorf("metadata has a spec: %v", u.Object)
	}

	inform(t, ctx, c)
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "b", Name: "web"}); err != nil {
		t.Errorf("a pod in b, all informed: %v", err)
	}
}

// Informing another version of a kind warns.
func TestVersions(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gk := schema.GroupKind{Group: "acme.dev", Kind: "Thing"}
	thing := func(version string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		u.SetGroupVersionKind(gk.WithVersion(version))
		u.SetNamespace("a")
		u.SetName("web-" + version)
		return u
	}
	f := fake.New(schemes.NewComposite(),
		fake.WithKind(gk.WithVersion("v1"), schemes.Resource{Namespaced: true}),
		fake.WithKind(gk.WithVersion("v2"), schemes.Resource{Namespaced: true}),
		fake.WithObjects(thing("v1"), thing("v2")),
	)
	var mu sync.Mutex
	var logged []string
	c := cache.New(f, cache.WithLogger(funcr.New(func(prefix, args string) {
		mu.Lock()
		defer mu.Unlock()
		logged = append(logged, args)
	}, funcr.Options{})))
	for _, v := range []string{"v1", "v2"} {
		i, err := c.Inform(ctx, gk.WithVersion(v))
		dietesting.NoError(t, err)
		dietesting.NoError(t, i.WaitForSync(ctx))
	}
	mu.Lock()
	warned := len(logged) == 1 && strings.Contains(logged[0], "another version")
	mu.Unlock()
	if !warned {
		t.Errorf("logged %q", logged)
	}
	for _, v := range []string{"v1", "v2"} {
		l, err := client.ForKind[*unstructured.Unstructured](c, gk.WithVersion(v)).List(ctx)
		dietesting.NoError(t, err)
		if len(l.Items) != 1 {
			t.Errorf("%s: %d items", v, len(l.Items))
		}
	}
}

// A cluster-scoped kind isn't informed of a namespace.
func TestClusterScoped(t *testing.T) {
	_, c := newCache(t)
	if _, err := c.Inform(context.Background(), schema.GroupVersionKind{Version: "v1", Kind: "Namespace"}, cache.Namespace("a")); err == nil {
		t.Error("informed of namespaces in a namespace")
	}
}
