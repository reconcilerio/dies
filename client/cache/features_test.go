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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	clienttesting "k8s.io/client-go/testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

func labelled(t *testing.T, namespace, name string, l map[string]string) *diecorev1.PodDie {
	stamped := pod(t, namespace, name).DieStamp(func(m *diecorev1.PodDieMut) {
		for k, v := range l {
			m.Metadata().Labels().Set(k, v)
		}
	})
	return stamped
}

// Informers of selectors share a source of the selector both imply, and
// each sees only what its own selects.
func TestSelectors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := fake.New(schemes.Default(), fake.WithObjects(
		labelled(t, "a", "web", map[string]string{"app": "web"}),
		labelled(t, "a", "api", map[string]string{"app": "api"}),
		labelled(t, "a", "db", map[string]string{"app": "db"}),
	))
	c := cache.New(f)
	pods := client.For[*diecorev1.PodDie](c)
	for _, app := range []string{"web", "api"} {
		inform(t, ctx, c, cache.Labels(labels.SelectorFromSet(labels.Set{"app": app})))
	}
	// the source of the first selector stops once that of both has synced
	eventually(t, "one watch", func() bool { return f.OpenWatches(podGVK) == 1 })
	watches := f.ActionsOf(podGVK, "watch")
	last := watches[len(watches)-1].(clienttesting.WatchAction)
	if got := last.GetWatchRestrictions().Labels.String(); got != "app in (api,web)" {
		t.Errorf("watched by %q", got)
	}
	failGets(f)
	f.InduceFailure("list", podGVK, errBoom)
	web, err := pods.List(ctx, client.MatchingLabels{"app": "web"})
	dietesting.NoError(t, err)
	if len(web.Items) != 1 || web.Items[0].GetName() != "web" {
		t.Errorf("web %v", web.Items)
	}
	both, err := pods.List(ctx, client.MatchingLabelsSelector{Selector: mustLabels(t, "app in (web,api)")})
	dietesting.NoError(t, err)
	if len(both.Items) != 2 {
		t.Errorf("both %v", both.Items)
	}
	// a list the source doesn't hold all of isn't the cache's
	if _, err := pods.List(ctx); !cache.IsNotCached(err) {
		t.Errorf("a list of all: %v", err)
	}
	// a get of an object held is served, one not held is not found, as it
	// isn't informed of, though the server may have it
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "api"}); err != nil {
		t.Errorf("a get of an object held: %v", err)
	}
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "db"}); !apierrors.IsNotFound(err) {
		t.Errorf("a get of an object not held: %v", err)
	}
}

func mustLabels(t *testing.T, s string) labels.Selector {
	t.Helper()
	sel, err := labels.Parse(s)
	dietesting.NoError(t, err)
	return sel
}

// An index serves a list of a field's value.
func TestIndex(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, c := newCache(t)
	byNode := func(u *unstructured.Unstructured) []string {
		n, _, _ := unstructured.NestedString(u.Object, "spec", "nodeName")
		return []string{n}
	}
	dietesting.NoError(t, c.IndexField(podGVK, "spec.nodeName", byNode))
	inform(t, ctx, c)
	dietesting.NoError(t, c.IndexField(podGVK, "spec.owner", func(u *unstructured.Unstructured) []string { return []string{u.GetNamespace() + "-owner"} }))
	failReads(f)
	pods := client.For[*diecorev1.PodDie](c)
	l, err := pods.List(ctx, client.MatchingFields{"spec.nodeName": "node-1"})
	dietesting.NoError(t, err)
	if len(l.Items) != 2 {
		t.Errorf("on node-1: %d", len(l.Items))
	}
	l, err = pods.List(ctx, client.InNamespace("b"), client.MatchingFields{"spec.nodeName": "node-1"})
	dietesting.NoError(t, err)
	if len(l.Items) != 1 {
		t.Errorf("on node-1 in b: %d", len(l.Items))
	}
	// an index added once informing serves too
	l, err = pods.List(ctx, client.MatchingFields{"spec.owner": "a-owner"})
	dietesting.NoError(t, err)
	if len(l.Items) != 1 || l.Items[0].GetNamespace() != "a" {
		t.Errorf("owned by a: %v", l.Items)
	}
	// a field neither indexed nor selected by isn't the cache's
	if _, err := pods.List(ctx, client.MatchingFields{"status.phase": "Running"}); !cache.IsNotCached(err) {
		t.Errorf("a list by another field: %v", err)
	}
	if err := c.IndexField(podGVK, "spec.nodeName", byNode); err == nil {
		t.Error("indexed a field twice")
	}
}

// A transform changes objects before they are held.
func TestTransform(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := fake.New(schemes.Default(), fake.WithObjects(pod(t, "a", "web")))
	c := cache.New(f, cache.WithTransform(podGVK, cache.StripManagedFields), cache.WithDefaultTransform(func(u *unstructured.Unstructured) (*unstructured.Unstructured, error) {
		t.Error("the default transform of a kind with its own")
		return u, nil
	}))
	pods := client.For[*diecorev1.PodDie](c)
	_, err := client.For[*diecorev1.PodDie](f).Patch(ctx, client.ObjectKey{Namespace: "a", Name: "web"}, client.RawPatch(types.MergePatchType, []byte(`{"metadata":{"labels":{"a":"b"}}}`)), client.FieldOwner("x"))
	dietesting.NoError(t, err)
	inform(t, ctx, c)
	got, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "web"})
	dietesting.NoError(t, err)
	if len(got.GetManagedFields()) != 0 || got.GetLabels()["a"] != "b" {
		t.Errorf("managed fields %v, labels %v", got.GetManagedFields(), got.GetLabels())
	}
}

// Handlers are told of each object, and each change, and resynced.
func TestHandlers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, c := newCache(t)
	i := inform(t, ctx, c, cache.Namespace("a"), cache.Resync(100*time.Millisecond))
	var mu sync.Mutex
	var seen []string
	note := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, s)
	}
	remove, err := cache.AddTypedHandler(i, cache.TypedHandler[*corev1.Pod]{
		OnAdd: func(p *corev1.Pod, initial bool) { note("add " + p.Name + map[bool]string{true: " initial"}[initial]) },
		OnUpdate: func(old, p *corev1.Pod) {
			note("update " + p.Name + map[bool]string{true: " resync"}[old.ResourceVersion == p.ResourceVersion])
		},
		OnDelete: func(p *corev1.Pod) { note("delete " + p.Name) },
	})
	dietesting.NoError(t, err)
	has := func(s string) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, x := range seen {
			if x == s {
				return true
			}
		}
		return false
	}
	eventually(t, "the handler is told of web", func() bool { return has("add web initial") })
	pods := client.For[*diecorev1.PodDie](f)
	_, err = pods.Create(ctx, pod(t, "a", "api"))
	dietesting.NoError(t, err)
	eventually(t, "the handler is told of api", func() bool { return has("add api") })
	dietesting.NoError(t, pods.Delete(ctx, client.ObjectKey{Namespace: "a", Name: "api"}))
	eventually(t, "the handler is told api is deleted", func() bool { return has("delete api") })
	eventually(t, "the handler is resynced", func() bool { return has("update web resync") })
	if has("add web") || has("add b") {
		t.Errorf("seen %v", seen)
	}
	remove()
}

// garble is a transform that makes a pod labelled bad one that no Go type
// decodes, as of a version of its kind that isn't what the types are.
func garble(u *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	if u.GetLabels()["bad"] == "" {
		return u, nil
	}
	return u, unstructured.SetNestedField(u.Object, int64(1), "spec", "nodeName")
}

// A typed handler is told of an object once it converts, whatever it was
// before; of its next change that converts, from the last it was told of; and
// that it's deleted, if it was told of it, whether or not it converts by then.
func TestTypedHandlerOfObjectsThatDoNotConvert(t *testing.T) {
	t.Run("of a Go type", testTypedHandlerConverts[*corev1.Pod])
	t.Run("of a die", testTypedHandlerConverts[*diecorev1.PodDie])
}

func testTypedHandlerConverts[O client.Object](t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	version := func(name, v string, bad bool) *diecorev1.PodDie {
		l := map[string]string{"v": v}
		if bad {
			l["bad"] = "true"
		}
		return labelled(t, "a", name, l)
	}
	f := fake.New(schemes.Default(), fake.WithObjects(version("web", "1", false), version("broken", "1", true), version("gone", "1", true)))
	i := inform(t, ctx, cache.New(f, cache.WithTransform(podGVK, garble)))
	seen := make(chan string, 100)
	is := func(o O) string { return o.GetName() + " " + o.GetLabels()["v"] }
	_, err := cache.AddTypedHandler(i, cache.TypedHandler[O]{
		OnAdd: func(o O, initial bool) {
			seen <- "add " + is(o) + map[bool]string{true: " initial"}[initial]
		},
		OnUpdate: func(old, o O) { seen <- "update " + is(old) + " to " + is(o) },
		OnDelete: func(o O) { seen <- "delete " + is(o) },
	})
	dietesting.NoError(t, err)
	told := func(want string) {
		t.Helper()
		select {
		case got := <-seen:
			if got != want {
				t.Fatalf("told %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("not told %q", want)
		}
	}
	pods := client.For[*diecorev1.PodDie](f)
	set := func(name, v string, bad bool) {
		t.Helper()
		label := "null"
		if bad {
			label = `"true"`
		}
		_, err := pods.Patch(ctx, client.ObjectKey{Namespace: "a", Name: name}, client.RawPatch(types.MergePatchType, []byte(`{"metadata":{"labels":{"v":"`+v+`","bad":`+label+`}}}`)))
		dietesting.NoError(t, err)
	}
	remove := func(name string) {
		t.Helper()
		dietesting.NoError(t, pods.Delete(ctx, client.ObjectKey{Namespace: "a", Name: name}))
	}
	told("add web 1 initial")

	// it never converted, then did
	set("broken", "2", true)
	set("broken", "3", false)
	told("add broken 3")
	set("broken", "4", false)
	told("update broken 3 to broken 4")

	// it did, then didn't for a while, and did
	set("web", "2", true)
	set("web", "3", true)
	set("web", "4", false)
	told("update web 1 to web 4")

	// it doesn't as it's deleted
	set("web", "5", true)
	set("web", "6", true)
	remove("web")
	told("delete web 4")

	// it never did, so it was never there
	remove("gone")

	// and one of the same name is new
	_, err = pods.Create(ctx, version("web", "7", false))
	dietesting.NoError(t, err)
	told("add web 7")
	remove("broken")
	told("delete broken 4")
}

// A watch served from the cache continues from the server once its
// informers stop, and back to the cache if one informs again.
func TestWatchOutlivesInformers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, c := newCache(t)
	pods := client.For[*diecorev1.PodDie](c)
	ictx, stop := context.WithCancel(ctx)
	i := inform(t, ictx, c, cache.Namespace("a"))
	w, err := pods.Watch(ctx, client.InNamespace("a"))
	dietesting.NoError(t, err)
	defer w.Stop()
	if e := next(t, w); e.Type != watch.Added || e.Object.GetName() != "web" {
		t.Fatalf("event %s %v", e.Type, e.Object)
	}
	stop()
	<-i.Done()
	eventually(t, "the server is watched", func() bool { return f.OpenWatches(podGVK, fake.InNamespace("a")) == 1 })
	writer := client.For[*diecorev1.PodDie](f)
	_, err = writer.Create(ctx, pod(t, "a", "api"))
	dietesting.NoError(t, err)
	if e := next(t, w); e.Type != watch.Added || e.Object.GetName() != "api" {
		t.Errorf("event %s %v", e.Type, e.Object)
	}
	quiet(t, w)
	// informed again, the watch moves back, without telling of what it has
	inform(t, ctx, c, cache.Namespace("a"))
	dietesting.NoError(t, writer.Delete(ctx, client.ObjectKey{Namespace: "a", Name: "api"}))
	if e := next(t, w); e.Type != watch.Deleted || e.Object.GetName() != "api" {
		t.Errorf("event %s %v", e.Type, e.Object)
	}
	quiet(t, w)
}

// NoDeepCopy reads the cache's own objects, and a status get is served
// from the cache.
func TestNoDeepCopyAndStatus(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, c := newCache(t)
	inform(t, ctx, c)
	failReads(f)
	key := client.ObjectKey{Namespace: "a", Name: "web"}
	a, err := c.Get(ctx, key, client.OfKind(podGVK), client.NoDeepCopy)
	dietesting.NoError(t, err)
	b, err := c.Get(ctx, key, client.OfKind(podGVK), client.NoDeepCopy)
	dietesting.NoError(t, err)
	if a != b {
		t.Error("NoDeepCopy returned copies")
	}
	cpy, err := c.Get(ctx, key, client.OfKind(podGVK))
	dietesting.NoError(t, err)
	if cpy == a {
		t.Error("a get returned the cache's object")
	}
	st, err := client.For[*diecorev1.PodDie](c).SubResource("status").Get(ctx, key)
	dietesting.NoError(t, err)
	if st.GetName() != "web" {
		t.Errorf("status of %s", st.GetName())
	}
}

// A handler's registration is synced once the handler has been told of the
// objects there when it was added: before then, it isn't.
func TestHandlerRegistrationSynced(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, c := newCache(t)
	i := inform(t, ctx, c, cache.Namespace("a"))
	dietesting.NoError(t, i.WaitForSync(ctx))
	release := make(chan struct{})
	var told atomic.Int32
	r, err := i.Handle(cache.HandlerFuncs{AddFunc: func(*unstructured.Unstructured, bool) {
		<-release
		told.Add(1)
	}})
	dietesting.NoError(t, err)
	time.Sleep(50 * time.Millisecond)
	if r.HasSynced() {
		t.Error("synced before the handler was told of the objects there")
	}
	close(release)
	eventually(t, "the registration syncs", r.HasSynced)
	if told.Load() == 0 {
		t.Error("synced without the handler told of web")
	}
	r.Remove()
}
