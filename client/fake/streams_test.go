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

package fake_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-api/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/client/v2/stream"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// The fake serves a pod's streams of its handlers, of any client of it.
func TestStreams(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f := fake.New(scheme(t), fake.WithObjects(pod(t, "web")))
	key := client.ObjectKey{Namespace: "default", Name: "web"}
	missing := client.ObjectKey{Namespace: "default", Name: "missing"}
	// a cache of the fake streams by it
	c := cache.New(f)

	if _, err := stream.Logs(ctx, c, key, nil); !apierrors.IsMethodNotSupported(err) {
		t.Errorf("logs without a handler: %v", err)
	}
	f.ReactLogs(func(_ context.Context, key client.ObjectKey, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("logs of " + key.Name + " " + opts.Container)), nil
	})
	logs, err := stream.Logs(ctx, c, key, &corev1.PodLogOptions{Container: "app"})
	dietesting.NoError(t, err)
	if b, _ := io.ReadAll(logs); string(b) != "logs of web app" {
		t.Errorf("logs %q", b)
	}
	if _, err := stream.Logs(ctx, c, missing, nil); !apierrors.IsNotFound(err) {
		t.Errorf("logs of a missing pod: %v", err)
	}

	f.ReactExec(func(_ context.Context, req stream.ExecRequest, s stream.Streams) error {
		in, _ := io.ReadAll(s.Stdin)
		_, err := io.WriteString(s.Stdout, req.Subresource+" "+strings.Join(req.Command, " ")+" "+string(in))
		return err
	})
	var out bytes.Buffer
	dietesting.NoError(t, stream.Exec(ctx, f, key, &corev1.PodExecOptions{Command: []string{"cat"}, Stdin: true, Stdout: true}, stream.Streams{Stdin: strings.NewReader("hi"), Stdout: &out}))
	if out.String() != "exec cat hi" {
		t.Errorf("exec %q", out.String())
	}
	out.Reset()
	dietesting.NoError(t, stream.Attach(ctx, f, key, nil, stream.Streams{Stdin: strings.NewReader(""), Stdout: &out}))
	if out.String() != "attach  " {
		t.Errorf("attach %q", out.String())
	}

	f.ReactPortForward(func(_ context.Context, _ client.ObjectKey, port uint16, conn net.Conn) error {
		buf := make([]byte, 4)
		if _, err := io.ReadFull(conn, buf); err != nil {
			return err
		}
		_, err := conn.Write(append([]byte("echo "), buf...))
		return err
	})
	fctx, stop := context.WithCancel(ctx)
	ready := make(chan []stream.ForwardedPort, 1)
	done := make(chan error, 1)
	go func() {
		done <- stream.PortForward(fctx, c, key, []string{":8080"}, func(p []stream.ForwardedPort) { ready <- p })
	}()
	ports := <-ready
	if len(ports) != 1 || ports[0].Remote != 8080 || ports[0].Local == 0 {
		t.Fatalf("ports %v", ports)
	}
	conn, err := net.Dial("tcp", net.JoinHostPort("localhost", itoa(ports[0].Local)))
	dietesting.NoError(t, err)
	_, err = conn.Write([]byte("ping"))
	dietesting.NoError(t, err)
	reply, _ := io.ReadAll(conn)
	if string(reply) != "echo ping" {
		t.Errorf("forwarded %q", reply)
	}
	stop()
	dietesting.NoError(t, <-done)

	f.ReactProxy(func(_ context.Context, req stream.ProxyRequest) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(req.GVK.Kind + " " + req.Path + " " + req.Params.Get("q"))), nil
	})
	body, err := stream.Proxy(ctx, c, schema.GroupVersionKind{Version: "v1", Kind: "Pod"}, key, "/healthz", map[string][]string{"q": {"1"}})
	dietesting.NoError(t, err)
	if b, _ := io.ReadAll(body); string(b) != "Pod /healthz 1" {
		t.Errorf("proxy %q", b)
	}
}

func itoa(p uint16) string { return strconv.Itoa(int(p)) }

// The fake discovers its kinds, of the custom resource definitions written
// too, of any client of it.
func TestDiscovery(t *testing.T) {
	ctx := context.Background()
	f := fake.New(scheme(t))
	_, err := client.For[*apiextensionsv1.CustomResourceDefinition](f).Create(ctx, gadgetCRD())
	dietesting.NoError(t, err)
	d, err := client.DiscoveryOf(cache.New(f))
	dietesting.NoError(t, err)
	resources, err := d.ServerResourcesForGroupVersion("acme.dev/v1")
	dietesting.NoError(t, err)
	var names []string
	for _, r := range resources.APIResources {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "gadgetry,gadgetry/scale,gadgetry/status" {
		t.Errorf("acme.dev/v1: %v", names)
	}
	core, err := d.ServerResourcesForGroupVersion("v1")
	dietesting.NoError(t, err)
	found := false
	for _, r := range core.APIResources {
		found = found || (r.Name == "pods" && r.Namespaced && r.Kind == "Pod")
	}
	if !found {
		t.Error("no pods")
	}
}
