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

// Package stream streams the subresources of objects that aren't objects:
// a pod's logs, exec, attach and port forwarding, and the proxies of pods,
// services and nodes, by a dies client:
//
//	logs, err := stream.Logs(ctx, c, client.ObjectKey{Namespace: "default", Name: "web"}, &corev1.PodLogOptions{Follow: true})
//	err = stream.Exec(ctx, c, key, &corev1.PodExecOptions{Command: []string{"ls"}, Stdout: true}, stream.Streams{Stdout: os.Stdout})
//
// A client of a cluster streams by its config, as
// reconciler.io/dies/client/v2/dynamic's of NewForConfig, or of
// WithRESTConfig, does; exec and attach by websockets, or SPDY, if the
// server doesn't upgrade to them, and port forwarding by SPDY. A client that
// serves streams itself, as reconciler.io/dies/client/v2/fake's does of
// its handlers, is a [Server]. A client that wraps another, such as a cache,
// streams by the client it wraps.
package stream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/client-go/transport/spdy"
	"k8s.io/streaming/pkg/httpstream"

	"reconciler.io/dies/client/v2"
)

// Streams are the streams of an exec or attach: what of stdin, stdout and
// stderr the options ask for, and a TTY's terminal size.
type Streams struct {
	Stdin             io.Reader
	Stdout            io.Writer
	Stderr            io.Writer
	TerminalSizeQueue remotecommand.TerminalSizeQueue
}

// ExecRequest is an exec, or an attach, to a container of a pod.
type ExecRequest struct {
	Key client.ObjectKey
	// Subresource is "exec" or "attach".
	Subresource string
	Container   string
	// Command is an exec's command.
	Command []string
	Stdin   bool
	Stdout  bool
	Stderr  bool
	TTY     bool
}

// ProxyRequest is a request of an object's proxy: a pod's, service's or
// node's.
type ProxyRequest struct {
	GVK    schema.GroupVersionKind
	Key    client.ObjectKey
	Path   string
	Params url.Values
}

// Server is a client that serves streams itself, such as a fake's.
type Server interface {
	Logs(ctx context.Context, key client.ObjectKey, opts *corev1.PodLogOptions) (io.ReadCloser, error)
	Exec(ctx context.Context, req ExecRequest, streams Streams) error
	// PortForward serves a connection forwarded to a pod's port.
	PortForward(ctx context.Context, key client.ObjectKey, port uint16, conn net.Conn) error
	Proxy(ctx context.Context, req ProxyRequest) (io.ReadCloser, error)
}

// configured is a client of a cluster's config.
type configured interface {
	RESTConfig() *rest.Config
}

// parameters encodes options as query parameters.
var parameters = func() runtime.ParameterCodec {
	s := runtime.NewScheme()
	_ = corev1.AddToScheme(s)
	return runtime.NewParameterCodec(s)
}()

// restClient returns a REST client of a group version, of a client's config.
func restClient(c client.Retypeable, gv schema.GroupVersion) (*rest.Config, *rest.RESTClient, error) {
	cc, ok := client.Capable[configured](c)
	if !ok || cc.RESTConfig() == nil {
		return nil, nil, fmt.Errorf("stream: %T has no config to stream by, nor serves streams", c.Untyped())
	}
	cfg := cc.RESTConfig()
	cfg.GroupVersion = &gv
	cfg.APIPath = "/apis"
	if gv.Group == "" {
		cfg.APIPath = "/api"
	}
	cfg.NegotiatedSerializer = serializer.NewCodecFactory(runtime.NewScheme()).WithoutConversion()
	rc, err := rest.RESTClientFor(cfg)
	return cfg, rc, err
}

// Logs returns a stream of a pod's logs, of a container, and to follow
// them, as its options say.
func Logs(ctx context.Context, c client.Retypeable, key client.ObjectKey, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
	if opts == nil {
		opts = &corev1.PodLogOptions{}
	}
	if s, ok := client.Capable[Server](c); ok {
		return s.Logs(ctx, key, opts)
	}
	_, rc, err := restClient(c, corev1.SchemeGroupVersion)
	if err != nil {
		return nil, err
	}
	return rc.Get().Namespace(key.Namespace).Resource("pods").Name(key.Name).SubResource("log").VersionedParams(opts, parameters).Stream(ctx)
}

// Exec runs a command in a container of a pod, of the streams its options
// ask for, until it ends.
func Exec(ctx context.Context, c client.Retypeable, key client.ObjectKey, opts *corev1.PodExecOptions, streams Streams) error {
	if opts == nil {
		return errors.New("stream: an exec needs options, of its command")
	}
	if s, ok := client.Capable[Server](c); ok {
		return s.Exec(ctx, ExecRequest{Key: key, Subresource: "exec", Container: opts.Container, Command: opts.Command, Stdin: opts.Stdin, Stdout: opts.Stdout, Stderr: opts.Stderr, TTY: opts.TTY}, streams)
	}
	return connect(ctx, c, key, "exec", opts, opts.TTY, streams)
}

// Attach attaches to a container of a pod, of the streams its options ask
// for, until it ends.
func Attach(ctx context.Context, c client.Retypeable, key client.ObjectKey, opts *corev1.PodAttachOptions, streams Streams) error {
	if opts == nil {
		opts = &corev1.PodAttachOptions{Stdout: true}
	}
	if s, ok := client.Capable[Server](c); ok {
		return s.Exec(ctx, ExecRequest{Key: key, Subresource: "attach", Container: opts.Container, Stdin: opts.Stdin, Stdout: opts.Stdout, Stderr: opts.Stderr, TTY: opts.TTY}, streams)
	}
	return connect(ctx, c, key, "attach", opts, opts.TTY, streams)
}

// connect execs or attaches by websockets, or SPDY if the server doesn't
// upgrade to them.
func connect(ctx context.Context, c client.Retypeable, key client.ObjectKey, sub string, opts runtime.Object, tty bool, streams Streams) error {
	cfg, rc, err := restClient(c, corev1.SchemeGroupVersion)
	if err != nil {
		return err
	}
	u := rc.Post().Namespace(key.Namespace).Resource("pods").Name(key.Name).SubResource(sub).VersionedParams(opts, parameters).URL()
	ws, err := remotecommand.NewWebSocketExecutor(cfg, "GET", u.String())
	if err != nil {
		return err
	}
	sp, err := remotecommand.NewSPDYExecutor(cfg, "POST", u)
	if err != nil {
		return err
	}
	exec, err := remotecommand.NewFallbackExecutor(ws, sp, func(err error) bool {
		return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
	})
	if err != nil {
		return err
	}
	return exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin: streams.Stdin, Stdout: streams.Stdout, Stderr: streams.Stderr, Tty: tty, TerminalSizeQueue: streams.TerminalSizeQueue,
	})
}

// ForwardedPort is a local port forwarded to a pod's port.
type ForwardedPort struct {
	Local  uint16
	Remote uint16
}

// PortForward forwards local ports of localhost to ports of a pod, each of
// the form "local:remote", or "remote" or ":remote" of a free local port,
// until ctx is done. Once forwarding, ready, if not nil, is told of the
// ports forwarded.
func PortForward(ctx context.Context, c client.Retypeable, key client.ObjectKey, ports []string, ready func([]ForwardedPort)) error {
	if s, ok := client.Capable[Server](c); ok {
		return serveForwards(ctx, s, key, ports, ready)
	}
	cfg, rc, err := restClient(c, corev1.SchemeGroupVersion)
	if err != nil {
		return err
	}
	u := rc.Post().Namespace(key.Namespace).Resource("pods").Name(key.Name).SubResource("portforward").URL()
	rt, upgrader, err := spdy.RoundTripperFor(cfg)
	if err != nil {
		return err
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: rt}, "POST", u)
	stop, readyCh := make(chan struct{}), make(chan struct{})
	fw, err := portforward.NewOnAddresses(dialer, []string{"localhost"}, ports, stop, readyCh, io.Discard, io.Discard)
	if err != nil {
		return err
	}
	// forwarding may end first, as when it can't connect, or loses its
	// connection
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-ctx.Done()
		close(stop)
	}()
	go func() {
		select {
		case <-readyCh:
		case <-stop:
			return
		}
		if ready == nil {
			return
		}
		fps, err := fw.GetPorts()
		if err != nil {
			return
		}
		out := make([]ForwardedPort, len(fps))
		for i, p := range fps {
			out[i] = ForwardedPort{Local: p.Local, Remote: p.Remote}
		}
		ready(out)
	}()
	return fw.ForwardPorts()
}

// serveForwards forwards local ports to a server's handlers of a pod's
// ports, as a server that serves streams itself serves port forwarding.
func serveForwards(ctx context.Context, s Server, key client.ObjectKey, ports []string, ready func([]ForwardedPort)) error {
	var listeners []net.Listener
	var forwarded []ForwardedPort
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	for _, spec := range ports {
		local, remote, err := parsePorts(spec)
		if err != nil {
			return err
		}
		var lc net.ListenConfig
		l, err := lc.Listen(ctx, "tcp", net.JoinHostPort("localhost", strconv.Itoa(int(local))))
		if err != nil {
			return err
		}
		listeners = append(listeners, l)
		forwarded = append(forwarded, ForwardedPort{Local: uint16(l.Addr().(*net.TCPAddr).Port), Remote: remote})
	}
	if ready != nil {
		ready(forwarded)
	}
	var wg sync.WaitGroup
	for i, l := range listeners {
		remote := forwarded[i].Remote
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					defer func() { _ = conn.Close() }()
					_ = s.PortForward(ctx, key, remote, conn)
				}()
			}
		}()
	}
	<-ctx.Done()
	for _, l := range listeners {
		_ = l.Close()
	}
	wg.Wait()
	return nil
}

// parsePorts parses a port forward's ports: "local:remote", "remote" or
// ":remote".
func parsePorts(spec string) (local, remote uint16, err error) {
	l, r, found := strings.Cut(spec, ":")
	if !found {
		// "remote" forwards the same local port
		r = l
	}
	rp, err := strconv.ParseUint(r, 10, 16)
	if err != nil || rp == 0 {
		return 0, 0, fmt.Errorf("stream: invalid remote port %q", spec)
	}
	var lp uint64
	if l != "" && found {
		if lp, err = strconv.ParseUint(l, 10, 16); err != nil {
			return 0, 0, fmt.Errorf("stream: invalid local port %q", spec)
		}
	} else if !found {
		lp = rp
	}
	return uint16(lp), uint16(rp), nil
}

// Proxy returns the response of a request of an object's proxy, at a
// path, of a pod, service or node.
func Proxy(ctx context.Context, c client.Retypeable, gvk schema.GroupVersionKind, key client.ObjectKey, path string, params url.Values) (io.ReadCloser, error) {
	if s, ok := client.Capable[Server](c); ok {
		return s.Proxy(ctx, ProxyRequest{GVK: gvk, Key: key, Path: path, Params: params})
	}
	m, err := c.Untyped().RESTMapper().RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return nil, err
	}
	_, rc, err := restClient(c, gvk.GroupVersion())
	if err != nil {
		return nil, err
	}
	req := rc.Get().Resource(m.Resource.Resource).Name(key.Name).SubResource("proxy")
	if m.Scope.Name() == meta.RESTScopeNameNamespace {
		req = req.Namespace(key.Namespace)
	}
	if path = strings.TrimPrefix(path, "/"); path != "" {
		req = req.Suffix(path)
	}
	for k, vs := range params {
		for _, v := range vs {
			req = req.Param(k, v)
		}
	}
	return req.Stream(ctx)
}
