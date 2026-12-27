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

package stream_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"k8s.io/client-go/rest"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/client/v2/stream"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Forwarding that ends before its context does, as when it can't connect,
// leaves nothing waiting for the context.
func TestPortForwardThatFailsLeavesNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no such pod", http.StatusNotFound)
	}))
	defer srv.Close()
	c, err := dynamic.NewForConfig(&rest.Config{Host: srv.URL}, schemes.Default())
	dietesting.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	forward := func() {
		if err := stream.PortForward(ctx, c, client.ObjectKey{Namespace: "a", Name: "web"}, []string{":8080"}, nil); err == nil {
			t.Fatal("forwarded to nothing")
		}
	}
	forward()
	before := runtime.NumGoroutine()
	const n = 20
	for range n {
		forward()
	}
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() >= before+n && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after >= before+n {
		t.Errorf("%d goroutines, of %d before %d forwards", after, before, n)
	}
}
