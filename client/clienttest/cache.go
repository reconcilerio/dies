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

package clienttest

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
)

var _ = register("Informers", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	_, err := client.For[*corev1.ConfigMap](s.Client).Create(ctx, s.configMap("web", nil, nil))
	s.noError(err)
	c := cache.New(s.Client)
	cms := client.For[*corev1.ConfigMap](c)
	ictx, cancel := context.WithCancel(ctx)
	defer cancel()
	i, err := cache.Inform(ictx, cms, cache.Namespace(s.namespace()))
	s.noError(err)
	s.noError(i.WaitForSync(ctx))
	if _, err := cms.Get(ctx, s.key("web")); err != nil {
		t.Errorf("get from the cache: %v", err)
	}
	w, err := cms.Watch(ctx, client.InNamespace(s.namespace()))
	s.noError(err)
	defer w.Stop()
	s.expectEvent(w, watch.Added, "web")
	_, err = cms.Create(ctx, s.configMap("api", nil, nil))
	s.noError(err)
	s.expectEvent(w, watch.Added, "api")
	s.eventually("the cache has it", func() bool {
		_, err := cms.Get(ctx, s.key("api"))
		return err == nil
	})
})

// A watch served from the cache continues from the server once its informers
// stop, and from the cache once it's informed again, told of each change once.
var _ = register("WatchOutlivesInformers", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	writer := client.For[*corev1.ConfigMap](s.Client)
	_, err := writer.Create(ctx, s.configMap("before", nil, nil))
	s.noError(err)
	c := cache.New(s.Client)
	cms := client.For[*corev1.ConfigMap](c)
	inform := func() (*cache.Informer, context.CancelFunc) {
		ictx, cancel := context.WithCancel(ctx)
		i, err := cache.Inform(ictx, cms, cache.Namespace(s.namespace()))
		s.noError(err)
		s.noError(i.WaitForSync(ctx))
		return i, cancel
	}
	i, cancel := inform()
	w, err := cms.Watch(ctx, client.InNamespace(s.namespace()))
	s.noError(err)
	defer w.Stop()
	s.expectEvent(w, watch.Added, "before")

	cancel()
	<-i.Done()
	_, err = writer.Create(ctx, s.configMap("without", nil, nil))
	s.noError(err)
	s.expectEvent(w, watch.Added, "without")
	if _, err := cms.Get(ctx, s.key("without")); err != nil {
		t.Errorf("get without an informer: %v", err)
	}
	s.noError(writer.Delete(ctx, s.key("before")))
	s.expectEvent(w, watch.Deleted, "before")

	_, cancel = inform()
	defer cancel()
	_, err = writer.Patch(ctx, s.key("without"), client.RawPatch(types.MergePatchType, []byte(`{"data":{"a":"1"}}`)))
	s.noError(err)
	s.expectEvent(w, watch.Modified, "without")
})

var _ = register("InformerSelectorsAndHandlers", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	writer := client.For[*corev1.ConfigMap](s.Client)
	for name, app := range map[string]string{"web": "web", "api": "api", "db": "db"} {
		_, err := writer.Create(ctx, s.configMap(name, map[string]string{"app": app}, nil))
		s.noError(err)
	}
	c := cache.New(s.Client)
	cms := client.For[*corev1.ConfigMap](c)
	ictx, cancel := context.WithCancel(ctx)
	defer cancel()
	var informers []*cache.Informer
	for _, app := range []string{"web", "api"} {
		i, err := cache.Inform(ictx, cms, cache.Namespace(s.namespace()), cache.Labels(labels.SelectorFromSet(labels.Set{"app": app})))
		s.noError(err)
		s.noError(i.WaitForSync(ctx))
		informers = append(informers, i)
	}
	l, err := cms.List(ctx, client.InNamespace(s.namespace()), client.MatchingLabels{"app": "web"})
	s.noError(err)
	if len(l.Items) != 1 || l.Items[0].Name != "web" {
		t.Errorf("web: %v", l.Items)
	}
	// an object not selected isn't the cache's, as controller-runtime's
	// cache has it, but the server's, asked for
	if _, err := cms.Get(ctx, s.key("db")); !apierrors.IsNotFound(err) {
		t.Errorf("a get of an object not selected, from the cache: %v", err)
	}
	if _, err := cms.Get(ctx, s.key("db"), client.Uncached); err != nil {
		t.Errorf("a get of an object not selected, from the server: %v", err)
	}
	added := make(chan string, 10)
	remove, err := cache.AddTypedHandler(informers[0], cache.TypedHandler[*corev1.ConfigMap]{
		OnAdd: func(cm *corev1.ConfigMap, _ bool) { added <- cm.Name },
	})
	s.noError(err)
	defer remove()
	select {
	case name := <-added:
		if name != "web" {
			t.Errorf("the handler of app=web was told of %s", name)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the handler wasn't told of web")
	}
	_, err = writer.Create(ctx, s.configMap("web2", map[string]string{"app": "web"}, nil))
	s.noError(err)
	select {
	case name := <-added:
		if name != "web2" {
			t.Errorf("the handler of app=web was told of %s", name)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the handler wasn't told of web2")
	}
})
