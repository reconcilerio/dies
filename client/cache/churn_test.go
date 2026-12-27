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
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// follower checks that what it is told of objects is a history each could
// have, and keeps what it was told of last.
type follower struct {
	name string
	mu   sync.Mutex
	held map[string]string
	errs []string
}

func newFollower(name string) *follower { return &follower{name: name, held: map[string]string{}} }

func (f *follower) told(typ watch.EventType, u *unstructured.Unstructured) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key, rv := u.GetNamespace()+"/"+u.GetName(), u.GetResourceVersion()
	last, had := f.held[key]
	bad := func(why string) { f.errs = append(f.errs, fmt.Sprintf("%s: %s %s@%s: %s", f.name, typ, key, rv, why)) }
	switch {
	case typ == watch.Added && had:
		bad("had it @" + last)
	case typ != watch.Added && !had:
		bad("hadn't it")
	}
	was, _ := strconv.Atoi(last)
	if is, _ := strconv.Atoi(rv); typ == watch.Modified && is < was {
		bad("went back from @" + last)
	}
	if typ == watch.Deleted {
		delete(f.held, key)
		return
	}
	f.held[key] = rv
}

func (f *follower) state() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.held)
}

// Whatever informers start and stop while objects change, each watch and
// handler is told of a history each object could have, and ends with what the
// server holds.
func TestChurn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := fake.New(schemes.Default())
	c := cache.New(f)
	dietesting.NoError(t, c.IndexField(podGVK, "app", func(u *unstructured.Unstructured) []string { return []string{u.GetLabels()["app"]} }))
	namespaces, apps := []string{"a", "b", "c"}, []string{"web", "api"}

	type scope struct {
		name  string
		opts  []cache.InformOption
		query []client.ListOption
	}
	var scopes []scope
	for _, ns := range append([]string{""}, namespaces...) {
		for _, app := range append([]string{""}, apps...) {
			for _, node := range []string{"", "node-1"} {
				for _, meta := range []bool{false, true} {
					s := scope{name: fmt.Sprintf("ns=%s app=%s node=%s meta=%v", ns, app, node, meta), query: []client.ListOption{client.OfKind(podGVK)}}
					if ns != "" {
						s.opts, s.query = append(s.opts, cache.Namespace(ns)), append(s.query, client.InNamespace(ns))
					}
					if app != "" {
						sel := labels.SelectorFromSet(labels.Set{"app": app})
						s.opts, s.query = append(s.opts, cache.Labels(sel)), append(s.query, client.MatchingLabelsSelector{Selector: sel})
					}
					if node != "" {
						sel := fields.OneTermEqualSelector("spec.nodeName", node)
						s.opts, s.query = append(s.opts, cache.Fields(sel)), append(s.query, client.MatchingFieldsSelector{Selector: sel})
					}
					if meta {
						s.opts, s.query = append(s.opts, cache.MetadataOnly), append(s.query, client.MetadataOnly)
					}
					scopes = append(scopes, s)
				}
			}
		}
	}

	stop := time.Now().Add(3 * time.Second)
	var wg sync.WaitGroup
	pods := client.For[*corev1.Pod](f)
	for w := range 3 {
		wg.Go(func() {
			for i := 0; time.Now().Before(stop); i++ {
				key := client.ObjectKey{Namespace: namespaces[rand.IntN(3)], Name: fmt.Sprintf("p%d-%d", w, rand.IntN(6))}
				app := apps[rand.IntN(2)]
				switch rand.IntN(4) {
				case 0:
					_ = pods.Delete(ctx, key)
				case 1:
					_, _ = pods.Create(ctx, &corev1.Pod{
						TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
						ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name, Labels: map[string]string{"app": app}},
						Spec:       corev1.PodSpec{NodeName: fmt.Sprintf("node-%d", rand.IntN(2)), Containers: []corev1.Container{{Name: "app", Image: "app:1"}}},
					})
				default:
					_, _ = pods.Patch(ctx, key, client.RawPatch(types.MergePatchType, fmt.Appendf(nil, `{"metadata":{"labels":{"app":%q,"i":"%d"}}}`, app, i)))
				}
				time.Sleep(time.Duration(rand.IntN(3)) * time.Millisecond)
			}
		})
	}

	var mu sync.Mutex
	type following struct {
		*follower
		query []client.ListOption
	}
	var followers []following
	var ended []*follower
	for range 6 {
		wg.Go(func() {
			for time.Now().Before(stop) {
				s := scopes[rand.IntN(len(scopes))]
				ictx, stopInformer := context.WithCancel(ctx)
				i, err := c.Inform(ictx, podGVK, s.opts...)
				if err != nil {
					t.Error(err)
				}
				h := newFollower("handler of " + s.name)
				r, err := i.Handle(cache.HandlerFuncs{
					AddFunc:    func(u *unstructured.Unstructured, _ bool) { h.told(watch.Added, u) },
					UpdateFunc: func(_, u *unstructured.Unstructured) { h.told(watch.Modified, u) },
					DeleteFunc: func(u *unstructured.Unstructured) { h.told(watch.Deleted, u) },
				})
				if err != nil {
					t.Error(err)
				}
				time.Sleep(time.Duration(rand.IntN(150)) * time.Millisecond)
				if rand.IntN(3) == 0 {
					if w, err := c.Watch(ctx, s.query...); err == nil {
						wf := newFollower("watch of " + s.name)
						go func() {
							for e := range w.ResultChan() {
								wf.told(e.Type, e.Object)
							}
						}()
						mu.Lock()
						followers = append(followers, following{wf, s.query})
						mu.Unlock()
					} else if !cache.IsNotCached(err) {
						t.Error(err)
					}
				}
				if time.Now().After(stop) && rand.IntN(2) == 0 {
					// some informers outlast the churn
					mu.Lock()
					followers = append(followers, following{h, s.query})
					mu.Unlock()
					t.Cleanup(stopInformer)
					return
				}
				r.Remove()
				stopInformer()
				mu.Lock()
				ended = append(ended, h)
				mu.Unlock()
			}
		})
	}
	wg.Wait()

	for _, fw := range followers {
		l, err := f.List(ctx, fw.query...)
		dietesting.NoError(t, err)
		want := map[string]string{}
		for _, u := range l.Items {
			want[u.GetNamespace()+"/"+u.GetName()] = u.GetResourceVersion()
		}
		deadline := time.Now().Add(5 * time.Second)
		for !maps.Equal(want, fw.state()) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := fw.state(); !maps.Equal(want, got) {
			t.Errorf("%s: ended with %v, want %v", fw.name, got, want)
		}
		ended = append(ended, fw.follower)
	}
	for _, e := range ended {
		e.mu.Lock()
		if n := len(e.errs); n > 0 {
			t.Errorf("%d: %v", n, slices.Clone(e.errs[:min(n, 5)]))
		}
		e.mu.Unlock()
	}
	t.Logf("%d followers, %d ended", len(followers), len(ended))
}
