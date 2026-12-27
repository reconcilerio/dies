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
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var podKind = schema.GroupVersionKind{Version: "v1", Kind: "Pod"}

// gated is a client whose watches' events are held while a gate says so.
type gated struct {
	client.Client
	mu   sync.Mutex
	hold func(client.ListOptions, client.Event[*unstructured.Unstructured]) bool
}

func (g *gated) Untyped() client.Client { return g }

func (g *gated) set(h func(client.ListOptions, client.Event[*unstructured.Unstructured]) bool) {
	g.mu.Lock()
	g.hold = h
	g.mu.Unlock()
}

func (g *gated) Watch(ctx context.Context, opts ...client.ListOption) (client.Watcher[*unstructured.Unstructured], error) {
	w, err := g.Client.Watch(ctx, opts...)
	if err != nil {
		return nil, err
	}
	o := client.ApplyListOptions(opts...)
	return client.NewWatcher(w.ResultChan(), w.Stop, func(e client.Event[*unstructured.Unstructured]) client.Event[*unstructured.Unstructured] {
		for ctx.Err() == nil {
			g.mu.Lock()
			h := g.hold
			g.mu.Unlock()
			if h == nil || !h(o, e) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		return e
	}), nil
}

func nodePod(ns, name string, l map[string]string) *corev1.Pod {
	return &corev1.Pod{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}, ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Labels: l}, Spec: corev1.PodSpec{NodeName: "node-1", Containers: []corev1.Container{{Name: "app", Image: "app:1"}}}}
}

func gatedCache(opts ...Option) (*fake.Client, *gated, *Client) {
	f := fake.New(schemes.Default(), fake.WithObjects(nodePod("a", "web", nil), nodePod("b", "web", nil)))
	g := &gated{Client: f.Client}
	return f, g, New(g, opts...)
}

func informed(t *testing.T, ctx context.Context, c *Client, opts ...InformOption) *Informer {
	t.Helper()
	i, err := c.Inform(ctx, podKind, opts...)
	dietesting.NoError(t, err)
	s, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	dietesting.NoError(t, i.WaitForSync(s))
	return i
}

// events are what a watch or a handler was told of.
type events struct {
	mu sync.Mutex
	l  []string
}

func (l *events) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.l = append(l.l, s)
}

func (l *events) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.l)
}

// follow records what a watch tells of.
func (l *events) follow(w client.Watcher[*unstructured.Unstructured]) {
	go func() {
		for e := range w.ResultChan() {
			l.add(fmt.Sprintf("%s %s/%s", e.Type, e.Object.GetNamespace(), e.Object.GetName()))
		}
	}()
}

// state is what there is, as the watch told of it.
func (l *events) state() map[string]bool {
	m := map[string]bool{}
	for _, s := range l.get() {
		typ, key, _ := strings.Cut(s, " ")
		if typ == string(watch.Deleted) {
			delete(m, key)
		} else {
			m[key] = true
		}
	}
	return m
}

func createPod(t *testing.T, f *fake.Client, p *corev1.Pod) {
	t.Helper()
	_, err := client.For[*corev1.Pod](f).Create(context.Background(), p)
	dietesting.NoError(t, err)
}

// within waits for a condition, and reports whether it came to be.
func within(d time.Duration, cond func() bool) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}

// Once no informer of a kind is registered, its reads go to the server, as
// before any was.
func TestReadsOnceInformersStop(t *testing.T) {
	_, _, c := gatedCache()
	ctx, cancel := context.WithCancel(context.Background())
	i := informed(t, ctx, c)
	cancel()
	<-i.Done()
	time.Sleep(50 * time.Millisecond)
	if _, err := c.Get(context.Background(), client.ObjectKey{Namespace: "a", Name: "web"}, client.OfKind(podKind)); err != nil {
		t.Errorf("get once no longer informed: %v", err)
	}
}

// A watch is told of the changes its informers saw, though they stop before
// it is told of them.
func TestSlowWatchOnceInformersStop(t *testing.T) {
	f, _, c := gatedCache()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	informed(t, ctx, c)
	w, err := c.Watch(context.Background(), client.OfKind(podKind))
	dietesting.NoError(t, err)
	defer w.Stop()
	var l events
	l.follow(w)
	within(time.Second, func() bool { return len(l.get()) == 2 })
	kc := c.informed(podKind)
	kc.mu.Lock()
	v := slices.Collect(maps.Keys(kc.views))[0]
	src := v.sources()[0]
	// the watch is told of nothing while its mu is held
	v.mu.Lock()
	const n = 200
	for i := range n {
		createPod(t, f, nodePod("a", fmt.Sprintf("new-%d", i), nil))
	}
	if !within(5*time.Second, func() bool { return len(src.inf.GetStore().ListKeys()) == n+2 }) {
		t.Fatal("the informer didn't see the pods")
	}
	moved := make(chan struct{})
	go func() {
		v.bind(nil)
		close(moved)
	}()
	time.Sleep(20 * time.Millisecond)
	v.mu.Unlock()
	<-moved
	kc.mu.Unlock()
	if !within(5*time.Second, func() bool { return len(l.state()) == n+2 }) {
		t.Errorf("told of %d pods, of %d", len(l.state()), n+2)
	}
}

// lagging holds the end of a source's initial events until synced is
// closed, and its events of late until caughtUp is.
func lagging(source func(client.ListOptions) bool, synced, caughtUp chan struct{}) func(client.ListOptions, client.Event[*unstructured.Unstructured]) bool {
	open := func(c chan struct{}) bool {
		select {
		case <-c:
			return true
		default:
			return false
		}
	}
	return func(o client.ListOptions, e client.Event[*unstructured.Unstructured]) bool {
		switch {
		case !source(o) || e.Object == nil:
			return false
		case e.Type == watch.Bookmark:
			return !open(synced)
		case e.Object.GetName() == "late":
			return !open(caughtUp)
		}
		return false
	}
}

// A watch continued from the server returns to a cache only once that has what
// the server told the watch of: before, an object it was told of isn't there,
// and would be told as deleted.
func TestReturnToACacheThatLags(t *testing.T) {
	f, g, c := gatedCache()
	ctx, cancel := context.WithCancel(context.Background())
	i := informed(t, ctx, c)
	w, err := c.Watch(context.Background(), client.OfKind(podKind))
	dietesting.NoError(t, err)
	defer w.Stop()
	var l events
	l.follow(w)
	within(time.Second, func() bool { return len(l.get()) == 2 })
	cancel()
	<-i.Done()
	within(time.Second, func() bool { return f.OpenWatches(podKind) == 1 })
	time.Sleep(100 * time.Millisecond)
	synced, caughtUp := make(chan struct{}), make(chan struct{})
	g.set(lagging(func(o client.ListOptions) bool { return o.SendInitialEvents != nil }, synced, caughtUp))
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	_, err = c.Inform(ctx2, podKind)
	dietesting.NoError(t, err)
	time.Sleep(100 * time.Millisecond)
	createPod(t, f, nodePod("a", "late", nil))
	if !within(time.Second, func() bool { return l.state()["a/late"] }) {
		t.Fatalf("the server didn't tell of late: %v", l.get())
	}
	close(synced)
	time.Sleep(300 * time.Millisecond)
	close(caughtUp)
	time.Sleep(300 * time.Millisecond)
	if got := l.get(); !l.state()["a/late"] || len(got) != 3 {
		t.Errorf("events %v", got)
	}
}

// Nor does a watch move from a source to one that lags behind it.
func TestHandoverToASourceThatLags(t *testing.T) {
	f, g, c := gatedCache()
	ctx := context.Background()
	informed(t, ctx, c, Namespace("a"))
	w, err := c.Watch(ctx, client.OfKind(podKind), client.InNamespace("a"))
	dietesting.NoError(t, err)
	defer w.Stop()
	var l events
	l.follow(w)
	within(time.Second, func() bool { return len(l.get()) == 1 })
	synced, caughtUp := make(chan struct{}), make(chan struct{})
	g.set(lagging(func(o client.ListOptions) bool { return o.Namespace == "" }, synced, caughtUp))
	_, err = c.Inform(ctx, podKind)
	dietesting.NoError(t, err)
	time.Sleep(100 * time.Millisecond)
	createPod(t, f, nodePod("a", "late", nil))
	if !within(time.Second, func() bool { return l.state()["a/late"] }) {
		t.Fatalf("not told of late: %v", l.get())
	}
	close(synced)
	time.Sleep(300 * time.Millisecond)
	close(caughtUp)
	time.Sleep(300 * time.Millisecond)
	if got := l.get(); !l.state()["a/late"] || len(got) != 2 {
		t.Errorf("events %v", got)
	}
}

// A watch continued from the server is of what the cache's was: by an indexed
// field, which the server doesn't have, of objects as the kind's transform
// makes them.
func TestIndexAndTransformOnceInformersStop(t *testing.T) {
	f, _, c := gatedCache(WithTransform(podKind, func(u *unstructured.Unstructured) (*unstructured.Unstructured, error) {
		u.SetAnnotations(map[string]string{"transformed": "yes"})
		return u, nil
	}))
	dietesting.NoError(t, c.IndexField(podKind, "spec.owner", func(u *unstructured.Unstructured) []string { return []string{"own-" + u.GetNamespace()} }))
	ctx, cancel := context.WithCancel(context.Background())
	i := informed(t, ctx, c)
	w, err := c.Watch(context.Background(), client.OfKind(podKind), client.MatchingFields{"spec.owner": "own-a"})
	dietesting.NoError(t, err)
	defer w.Stop()
	<-w.ResultChan()
	cancel()
	<-i.Done()
	time.Sleep(100 * time.Millisecond)
	createPod(t, f, nodePod("a", "late", nil))
	select {
	case e := <-w.ResultChan():
		if e.Object.GetAnnotations()["transformed"] != "yes" {
			t.Errorf("not transformed: %v", e.Object.GetAnnotations())
		}
	case <-time.After(3 * time.Second):
		t.Error("no event of an indexed field, once informers stopped")
	}
}

// An informer of metadata selected by a field that metadata doesn't have, which
// the server selected by, has what it selected.
func TestMetadataSelectedByFields(t *testing.T) {
	_, _, c := gatedCache()
	sel := fields.OneTermEqualSelector("spec.nodeName", "node-1")
	i := informed(t, context.Background(), c, MetadataOnly, Fields(sel))
	l, err := c.List(context.Background(), client.OfKind(podKind), client.MetadataOnly, client.MatchingFieldsSelector{Selector: sel})
	dietesting.NoError(t, err)
	if len(l.Items) != 2 {
		t.Errorf("listed %d", len(l.Items))
	}
	var h events
	_, err = i.AddHandler(HandlerFuncs{AddFunc: func(o *unstructured.Unstructured, _ bool) { h.add(o.GetName()) }})
	dietesting.NoError(t, err)
	if !within(time.Second, func() bool { return len(h.get()) == 2 }) {
		t.Errorf("handler told of %v", h.get())
	}
}

// Informers of a field that share a source of every object, and lists from one of
// a looser selector, select objects without the field by the value the server has
// of it.
func TestSelectedByAbsentFields(t *testing.T) {
	_, _, c := gatedCache()
	ctx := context.Background()
	guest := fields.OneTermEqualSelector("spec.hostNetwork", "false")
	informed(t, ctx, c)
	for want, sel := range map[int]fields.Selector{
		2: guest,
		0: fields.OneTermNotEqualSelector("spec.hostNetwork", "false"),
	} {
		var h events
		r, err := informed(t, ctx, c, Fields(sel)).Handle(HandlerFuncs{AddFunc: func(o *unstructured.Unstructured, _ bool) { h.add(o.GetNamespace()) }})
		dietesting.NoError(t, err)
		if !within(time.Second, r.HasSynced) || len(h.get()) != want {
			t.Errorf("the handler of %s was told of %v, want %d", sel, h.get(), want)
		}
	}

	_, _, c = gatedCache()
	informed(t, ctx, c, Fields(fields.OneTermNotEqualSelector("spec.hostNetwork", "true")))
	l, err := c.List(ctx, client.OfKind(podKind), client.MatchingFieldsSelector{Selector: guest})
	dietesting.NoError(t, err)
	if len(l.Items) != 2 {
		t.Errorf("listed %d by %s", len(l.Items), guest)
	}
}

// Metadata doesn't tell of a field it hasn't, so a read of it by one the server
// didn't select by isn't served, nor is an informer synced by it.
func TestMetadataNotSelectedByFields(t *testing.T) {
	_, g, c := gatedCache()
	ctx := context.Background()
	informed(t, ctx, c, MetadataOnly, Fields(fields.OneTermNotEqualSelector("spec.nodeName", "node-2")))
	by := func(s string) (int, error) {
		sel, err := fields.ParseSelector(s)
		dietesting.NoError(t, err)
		l, err := c.List(ctx, client.OfKind(podKind), client.MetadataOnly, client.MatchingFieldsSelector{Selector: sel})
		if err != nil {
			return 0, err
		}
		return len(l.Items), nil
	}
	if n, err := by("spec.nodeName!=node-2"); err != nil || n != 2 {
		t.Errorf("listed %d by the server's selector: %v", n, err)
	}
	if n, err := by("spec.nodeName!=node-2,metadata.namespace=a"); err != nil || n != 1 {
		t.Errorf("listed %d by it, and a field of metadata: %v", n, err)
	}
	if n, err := by("spec.nodeName=node-1"); !IsNotCached(err) {
		t.Errorf("listed %d by a field metadata hasn't: %v", n, err)
	}

	// the source of whole objects, which tells, doesn't sync until it's let
	open := make(chan struct{})
	g.set(func(o client.ListOptions, _ client.Event[*unstructured.Unstructured]) bool {
		select {
		case <-open:
			return false
		default:
			return !o.MetadataOnly
		}
	})
	i, err := c.Inform(ctx, podKind, MetadataOnly, Fields(fields.OneTermEqualSelector("spec.nodeName", "node-1")))
	dietesting.NoError(t, err)
	if within(100*time.Millisecond, i.HasSynced) {
		t.Error("synced by metadata of a field it hasn't")
	}
	close(open)
	if !within(3*time.Second, i.HasSynced) {
		t.Fatal("never synced")
	}
	var h events
	r, err := i.Handle(HandlerFuncs{AddFunc: func(o *unstructured.Unstructured, _ bool) { h.add(o.GetNamespace()) }})
	dietesting.NoError(t, err)
	if !within(time.Second, r.HasSynced) || len(h.get()) != 2 {
		t.Errorf("the handler was told of %v", h.get())
	}
}

// An informer of labels that aren't valid is refused, rather than one of nothing
// that watches everything.
func TestInformerOfInvalidLabels(t *testing.T) {
	f, _, c := gatedCache()
	for _, set := range []labels.Set{{"app": "web,tier"}, {"app": "a b"}, {"": "web"}} {
		if _, err := c.Inform(context.Background(), podKind, Labels(labels.SelectorFromSet(set))); err == nil {
			t.Errorf("informed of %v", set)
		}
	}
	if n := len(f.ActionsOf(podKind, "watch")); n != 0 {
		t.Errorf("%d watches", n)
	}
}

// A handler added as its informer stops is removed, or refused.
func TestHandlerAddedAsItsInformerStops(t *testing.T) {
	_, _, c := gatedCache()
	ctx, cancel := context.WithCancel(context.Background())
	i := informed(t, ctx, c)
	kc := c.informed(podKind)
	kc.mu.Lock()
	cancel()
	time.Sleep(20 * time.Millisecond)
	errs := make(chan error)
	go func() {
		_, err := i.AddHandler(HandlerFuncs{})
		errs <- err
	}()
	time.Sleep(20 * time.Millisecond)
	kc.mu.Unlock()
	err := <-errs
	<-i.Done()
	time.Sleep(100 * time.Millisecond)
	kc.mu.Lock()
	n := len(kc.views)
	kc.mu.Unlock()
	if n != 0 {
		t.Errorf("%d views left of a stopped informer (AddHandler: %v)", n, err)
	}
}

// A handler that was told of what there was stays synced, whatever changes since.
func TestRegistrationStaysSynced(t *testing.T) {
	f, _, c := gatedCache()
	i := informed(t, context.Background(), c)
	block := make(chan struct{})
	r, err := i.Handle(HandlerFuncs{AddFunc: func(o *unstructured.Unstructured, _ bool) {
		if o.GetName() == "late" {
			<-block
		}
	}})
	dietesting.NoError(t, err)
	if !within(time.Second, r.HasSynced) {
		t.Fatal("never synced")
	}
	createPod(t, f, nodePod("a", "late", nil))
	time.Sleep(100 * time.Millisecond)
	if !r.HasSynced() {
		t.Error("no longer synced")
	}
	close(block)
}

// A selector of nothing selects nothing, to list, delete or inform of, though
// its string is that of a selector of everything.
func TestSelectorsOfNothing(t *testing.T) {
	f, _, c := gatedCache()
	ctx := context.Background()
	pods := client.For[*corev1.Pod](f)
	l, err := pods.List(ctx, client.MatchingLabelsSelector{Selector: labels.Nothing()})
	dietesting.NoError(t, err)
	if len(l.Items) != 0 {
		t.Errorf("listed %d of nothing by labels", len(l.Items))
	}
	l, err = pods.List(ctx, client.MatchingFieldsSelector{Selector: fields.Nothing()})
	dietesting.NoError(t, err)
	if len(l.Items) != 0 {
		t.Errorf("listed %d of nothing by fields", len(l.Items))
	}
	dietesting.NoError(t, pods.DeleteAllOf(ctx, client.InNamespace("a"), client.MatchingLabelsSelector{Selector: labels.Nothing()}))
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "a", Name: "web"}); err != nil {
		t.Errorf("deleted by a selector of nothing: %v", err)
	}
	i, err := c.Inform(ctx, podKind, Labels(labels.Nothing()))
	dietesting.NoError(t, err)
	dietesting.NoError(t, i.WaitForSync(ctx))
	cached, err := c.List(ctx, client.OfKind(podKind), client.MatchingLabelsSelector{Selector: labels.Nothing()})
	dietesting.NoError(t, err)
	if len(cached.Items) != 0 {
		t.Errorf("informed of %d by a selector of nothing", len(cached.Items))
	}
}

// The watch of an informer that stops ends, though another informer of the kind
// can't sync, as of a namespace it may not read.
func TestStoppedSourceBesideOneThatCannotSync(t *testing.T) {
	f, _, c := gatedCache()
	ctx, cancel := context.WithCancel(context.Background())
	i := informed(t, ctx, c, Namespace("a"))
	f.InduceFailure("watch", podKind, fmt.Errorf("forbidden"), fake.InNamespace("b"))
	f.InduceFailure("list", podKind, fmt.Errorf("forbidden"), fake.InNamespace("b"))
	_, err := c.Inform(context.Background(), podKind, Namespace("b"))
	dietesting.NoError(t, err)
	cancel()
	<-i.Done()
	if !within(time.Second, func() bool { return f.OpenWatches(podKind, fake.InNamespace("a")) == 0 }) {
		t.Error("a's watch is open, its informers stopped")
	}
}

// A watch continued from the server ends its request when it's stopped.
func TestWatchStoppedOnceInformersStop(t *testing.T) {
	f, _, c := gatedCache()
	ctx, cancel := context.WithCancel(context.Background())
	i := informed(t, ctx, c)
	w, err := c.Watch(context.Background(), client.OfKind(podKind))
	dietesting.NoError(t, err)
	<-w.ResultChan()
	<-w.ResultChan()
	cancel()
	<-i.Done()
	time.Sleep(200 * time.Millisecond)
	w.Stop()
	if !within(time.Second, func() bool { return f.OpenWatches(podKind) == 0 }) {
		t.Errorf("%d watches open", f.OpenWatches(podKind))
	}
}

// An object that an informer's selector no longer selects leaves the cache.
func TestObjectNoLongerSelected(t *testing.T) {
	f := fake.New(schemes.Default(), fake.WithObjects(nodePod("a", "web", map[string]string{"app": "web"})))
	c := New(f)
	ctx := context.Background()
	i, err := c.Inform(ctx, podKind, Labels(labels.SelectorFromSet(labels.Set{"app": "web"})))
	dietesting.NoError(t, err)
	dietesting.NoError(t, i.WaitForSync(ctx))
	_, err = client.For[*corev1.Pod](f).Patch(ctx, client.ObjectKey{Namespace: "a", Name: "web"}, client.RawPatch(types.MergePatchType, []byte(`{"metadata":{"labels":{"app":"other"}}}`)))
	dietesting.NoError(t, err)
	if !within(time.Second, func() bool {
		l, err := c.List(ctx, client.OfKind(podKind), client.MatchingLabels{"app": "web"})
		return err == nil && len(l.Items) == 0
	}) {
		t.Error("an object that no longer matches is still cached")
	}
}

type noHooks struct{}

func (noHooks) Before(ctx context.Context, _ client.Request) context.Context { return ctx }
func (noHooks) After(context.Context, client.Request, client.Outcome)        {}

// An informer syncs through a client with hooks whose engine doesn't stream
// lists, as it does through the engine.
func TestInformerOfAClientWithHooks(t *testing.T) {
	s := runtime.NewScheme()
	dietesting.NoError(t, corev1.AddToScheme(s))
	f, _, _ := gatedCache()
	plain := dynamic.New(dynamicfake.NewSimpleDynamicClient(s, nodePod("a", "web", nil)), f.RESTMapper(), schemes.Default())
	for name, engine := range map[string]client.Client{"plain": plain, "hooked": client.WithHooks(plain, noHooks{})} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			informed(t, ctx, New(engine))
		})
	}
}

// A cached watch ends by the time it was asked to, as one of the server does.
func TestCachedWatchTimesOut(t *testing.T) {
	_, _, c := gatedCache()
	informed(t, context.Background(), c)
	w, err := c.Watch(context.Background(), client.OfKind(podKind), client.TimeoutSeconds(1))
	dietesting.NoError(t, err)
	defer w.Stop()
	end := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-w.ResultChan():
			if !ok {
				return
			}
		case <-end:
			t.Fatal("the watch didn't end")
		}
	}
}

// A cached Get of a kind that has no namespaces is of the object, whatever
// namespace the key has, as the server's is.
func TestGetOfAClusterScopedKindInANamespace(t *testing.T) {
	kind := schema.GroupVersionKind{Version: "v1", Kind: "Node"}
	f := fake.New(schemes.Default(), fake.WithObjects(&corev1.Node{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Node"}, ObjectMeta: metav1.ObjectMeta{Name: "one"}}))
	c := New(f)
	i, err := c.Inform(context.Background(), kind)
	dietesting.NoError(t, err)
	dietesting.NoError(t, i.WaitForSync(context.Background()))
	for name, engine := range map[string]client.Client{"server": f, "cache": c} {
		if _, err := engine.Get(context.Background(), client.ObjectKey{Namespace: "a", Name: "one"}, client.OfKind(kind)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A handler that is removed isn't kept by its informer.
func TestRemovedHandlersAreLetGo(t *testing.T) {
	_, _, c := gatedCache()
	i := informed(t, context.Background(), c)
	for range 10 {
		r, err := i.Handle(HandlerFuncs{})
		dietesting.NoError(t, err)
		r.Remove()
	}
	kc := c.informed(podKind)
	kc.mu.Lock()
	views := len(kc.views)
	kc.mu.Unlock()
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.handlers) != 0 || views != 0 {
		t.Errorf("%d handlers and %d views left", len(i.handlers), views)
	}
}

// A watch of metadata by a field that metadata doesn't have isn't moved to a
// source of metadata the server didn't select by it, once its informer stops,
// which would tell it that every object is deleted. It continues from the server.
func TestWatchOfMetadataByFieldsOnceInformersStop(t *testing.T) {
	f, _, c := gatedCache()
	ctx := context.Background()
	sel := fields.OneTermEqualSelector("spec.nodeName", "node-1")
	ictx, stop := context.WithCancel(ctx)
	i := informed(t, ictx, c, MetadataOnly, Fields(sel))
	w, err := c.Watch(ctx, client.OfKind(podKind), client.MetadataOnly, client.MatchingFieldsSelector{Selector: sel})
	dietesting.NoError(t, err)
	defer w.Stop()
	var told events
	go told.follow(w)
	if !within(time.Second, func() bool { return len(told.state()) == 2 }) {
		t.Fatalf("told of %v", told.get())
	}
	informed(t, ctx, c, MetadataOnly)
	stop()
	<-i.Done()
	// the handover to metadata alone is done once it is all that is watched
	if !within(3*time.Second, func() bool {
		i.kc.mu.Lock()
		defer i.kc.mu.Unlock()
		for spec := range i.kc.sources {
			if !spec.metadata {
				return false
			}
		}
		return len(i.kc.sources) == 1
	}) {
		t.Fatal("never handed over")
	}
	createPod(t, f, nodePod("a", "new", nil))
	if !within(3*time.Second, func() bool { return len(told.state()) == 3 }) || len(told.get()) != 3 {
		t.Errorf("told of %v", told.get())
	}
}
