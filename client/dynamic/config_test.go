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

package dynamic_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"io"
	"net/url"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery/cached/memory"
	discoveryfake "k8s.io/client-go/discovery/fake"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	clienttesting "k8s.io/client-go/testing"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/client/v2/stream"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// apiServer serves discovery of pods, and a pod, with a warning.
func apiServer(t *testing.T) *httptest.Server {
	t.Helper()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		dietesting.NoError(t, json.NewEncoder(w).Encode(v))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			write(w, metav1.APIVersions{TypeMeta: metav1.TypeMeta{Kind: "APIVersions"}, Versions: []string{"v1"}})
		case "/apis":
			write(w, metav1.APIGroupList{TypeMeta: metav1.TypeMeta{Kind: "APIGroupList", APIVersion: "v1"}})
		case "/api/v1":
			write(w, metav1.APIResourceList{TypeMeta: metav1.TypeMeta{Kind: "APIResourceList", APIVersion: "v1"}, GroupVersion: "v1", APIResources: []metav1.APIResource{
				{Name: "pods", Namespaced: true, Kind: "Pod", Verbs: metav1.Verbs{"get", "list"}},
				{Name: "services", Namespaced: true, Kind: "Service", Verbs: metav1.Verbs{"get", "list"}},
			}})
		case "/api/v1/namespaces/default/pods/web/log":
			_, _ = w.Write([]byte("logs of " + r.URL.Query().Get("container")))
		case "/api/v1/namespaces/default/services/web/proxy/healthz":
			_, _ = w.Write([]byte("ok " + r.URL.Query().Get("q")))
		case "/api/v1/namespaces/default/pods/web":
			w.Header().Add("Warning", `299 - "v1 Pod is going out of style"`)
			write(w, map[string]any{"apiVersion": "v1", "kind": "Pod", "metadata": map[string]any{"namespace": "default", "name": "web"}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The server's warnings are logged by the logger of the request's context,
// and passed on to the config's own handler.
func TestWarningsLogged(t *testing.T) {
	srv := apiServer(t)
	var mu sync.Mutex
	var logged, passed []string
	cfg := &rest.Config{Host: srv.URL, WarningHandler: rest.WarningHandler(handlerFunc(func(_ int, _ string, text string) {
		mu.Lock()
		defer mu.Unlock()
		passed = append(passed, text)
	}))}
	c, err := dynamic.NewForConfig(cfg, schemes.Default())
	dietesting.NoError(t, err)
	ctx := logr.NewContext(context.Background(), funcr.New(func(_, args string) {
		mu.Lock()
		defer mu.Unlock()
		logged = append(logged, args)
	}, funcr.Options{}))
	_, err = c.Get(ctx, client.ObjectKey{Namespace: "default", Name: "web"}, client.OfKind(schema.GroupVersionKind{Version: "v1", Kind: "Pod"}))
	dietesting.NoError(t, err)
	mu.Lock()
	defer mu.Unlock()
	if len(logged) != 1 || !strings.Contains(logged[0], "going out of style") {
		t.Errorf("logged %q", logged)
	}
	if len(passed) != 1 {
		t.Errorf("passed on %q", passed)
	}
	if cfg.WarningHandlerWithContext != nil {
		t.Error("the config given was changed")
	}
}

type handlerFunc func(code int, agent string, text string)

func (f handlerFunc) HandleWarningHeader(code int, agent string, text string) { f(code, agent, text) }

// A kind defined after the mapper first looked is found, once it
// rediscovers, at most once an interval.
func TestRefreshingRESTMapper(t *testing.T) {
	disco := &discoveryfake.FakeDiscovery{Fake: &clienttesting.Fake{Resources: []*metav1.APIResourceList{
		{GroupVersion: "v1", APIResources: []metav1.APIResource{{Name: "pods", Namespaced: true, Kind: "Pod"}}},
	}}}
	widgets := schema.GroupKind{Group: "acme.dev", Kind: "Widget"}
	install := func() {
		disco.Resources = append(disco.Resources, &metav1.APIResourceList{GroupVersion: "acme.dev/v1", APIResources: []metav1.APIResource{
			{Name: "widgets", Namespaced: true, Kind: "Widget"},
		}})
	}
	for name, tc := range map[string]struct {
		interval time.Duration
		found    bool
	}{
		"rediscovers":             {0, true},
		"not again so soon after": {time.Hour, false},
	} {
		m := dynamic.NewRefreshingRESTMapper(restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(disco)), tc.interval)
		if _, err := m.RESTMapping(widgets, "v1"); !meta.IsNoMatchError(err) {
			t.Fatalf("%s: before the definition: %v", name, err)
		}
		install()
		_, err := m.RESTMapping(widgets, "v1")
		if found := err == nil; found != tc.found {
			t.Errorf("%s: found %v: %v", name, found, err)
		}
		disco.Resources = disco.Resources[:1]
	}
}

// A client of a config streams by it, and discovers by it, of any client
// of it.
func TestStreamsAndDiscovery(t *testing.T) {
	ctx := context.Background()
	c, err := dynamic.NewForConfig(&rest.Config{Host: apiServer(t).URL}, schemes.Default())
	dietesting.NoError(t, err)
	cached := cache.New(c)
	key := client.ObjectKey{Namespace: "default", Name: "web"}
	logs, err := stream.Logs(ctx, cached, key, &corev1.PodLogOptions{Container: "app"})
	dietesting.NoError(t, err)
	if b, _ := io.ReadAll(logs); string(b) != "logs of app" {
		t.Errorf("logs %q", b)
	}
	body, err := stream.Proxy(ctx, cached, schema.GroupVersionKind{Version: "v1", Kind: "Service"}, key, "healthz", url.Values{"q": {"1"}})
	dietesting.NoError(t, err)
	if b, _ := io.ReadAll(body); string(b) != "ok 1" {
		t.Errorf("proxy %q", b)
	}
	d, err := client.DiscoveryOf(cached)
	dietesting.NoError(t, err)
	l, err := d.ServerResourcesForGroupVersion("v1")
	dietesting.NoError(t, err)
	if len(l.APIResources) != 2 {
		t.Errorf("resources %v", l.APIResources)
	}
	// a client without a config has neither
	plain := dynamic.New(nil, meta.NewDefaultRESTMapper(nil), schemes.Default())
	if _, err := stream.Logs(ctx, plain, key, nil); err == nil {
		t.Error("streamed without a config")
	}
	if _, err := client.DiscoveryOf(plain); err == nil {
		t.Error("discovered without a discovery client")
	}
}
