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

// Package crmanager_test runs a controller-runtime manager, of its own
// cache, against a real API server, with a dies client beside its client,
// both of the manager's informers.
package crmanager_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/rest"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	crc "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/conformance/internal/harness"
	"reconciler.io/dies/examples/clients/crclient"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var config *rest.Config

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	cp, err := harness.StartControlPlane(context.Background())
	if err != nil {
		if errors.Is(err, harness.ErrNoDocker) && os.Getenv("CI") == "" {
			fmt.Fprintf(os.Stderr, "conformance: skipped: %v\n", err)
			return 0
		}
		fmt.Fprintf(os.Stderr, "conformance: %v\n", err)
		return 1
	}
	defer cp.Stop()
	config = cp.Config
	return m.Run()
}

// gets counts the requests of a single deployment, which reads from the
// cache don't send.
type gets struct {
	next http.RoundTripper
	n    atomic.Int32
}

func (g *gets) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/deployments/") && r.URL.Query().Get("watch") == "" {
		g.n.Add(1)
	}
	return g.next.RoundTrip(r)
}

// A controller of Go deployments, of controller-runtime's own manager and
// cache, reads each deployment with its client, as a Go type, and with a
// dies client, as a die, both from the manager's informer, and writes a
// config map by a die's apply.
func TestDiesBesideControllerRuntime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	counted := &gets{}
	cfg := rest.CopyConfig(config)
	cfg.Wrap(func(rt http.RoundTripper) http.RoundTripper {
		counted.next = rt
		return counted
	})
	mgr, err := manager.New(cfg, manager.Options{
		Metrics:                metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress: "0",
	})
	if err != nil {
		t.Fatal(err)
	}
	dies, err := crclient.DiesClient(mgr, schemes.Default())
	if err != nil {
		t.Fatal(err)
	}

	var reconciled atomic.Int32
	r := reconcile.Func(func(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
		d := &appsv1.Deployment{}
		if err := mgr.GetClient().Get(ctx, req.NamespacedName, d); err != nil {
			return reconcile.Result{}, crc.IgnoreNotFound(err)
		}
		die, err := client.For[*dieappsv1.DeploymentDie](dies).Get(ctx, req.NamespacedName)
		if err != nil {
			return reconcile.Result{}, err
		}
		if die.Spec().Replicas().Get() != *d.Spec.Replicas || die.Metadata().ResourceVersion().Get() != d.ResourceVersion {
			return reconcile.Result{}, fmt.Errorf("the clients read differently: %v and %v", die.Spec().Replicas().Get(), *d.Spec.Replicas)
		}
		cm, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
			_ = m.Metadata().Namespace().Set(req.Namespace)
			_ = m.Metadata().Name().Set(req.Name + "-replicas")
			_ = m.Data().Set("replicas", fmt.Sprint(*d.Spec.Replicas))
			return nil
		})
		dietesting.NoError(t, err)
		if _, err := client.For[*diecorev1.ConfigMapDie](dies).Apply(ctx, cm.DieMustReleaseApplyConfiguration(), client.FieldOwner("crmanager")); err != nil {
			return reconcile.Result{}, err
		}
		reconciled.Add(1)
		return reconcile.Result{}, nil
	})
	if err := builder.ControllerManagedBy(mgr).For(&appsv1.Deployment{}).Complete(r); err != nil {
		t.Fatal(err)
	}
	go func() { _ = mgr.Start(ctx) }()

	ns := fmt.Sprintf("crmanager-%d", time.Now().UnixNano())
	if _, err := client.For[*corev1.Namespace](dies).Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{"app": "web"}
	if _, err := client.For[*appsv1.Deployment](dies).Create(ctx, &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "web"},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr.To[int32](3),
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:1"}}},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(30 * time.Second)
	for reconciled.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if reconciled.Load() == 0 {
		t.Fatal("not reconciled")
	}
	cm, err := client.For[*diecorev1.ConfigMapDie](dies).Get(ctx, client.ObjectKey{Namespace: ns, Name: "web-replicas"}, client.Uncached)
	if err != nil {
		t.Fatal(err)
	}
	if cm.Data().At("replicas") != "3" {
		t.Errorf("config map %v", cm)
	}
	// neither client read a deployment from the server: both read the
	// manager's informer
	if n := counted.n.Load(); n != 0 {
		t.Errorf("%d reads of a deployment from the server", n)
	}
}

// A manager of dies reads from the server by its API reader, never its
// cache, of Go types, dies, unstructured objects and metadata alike, and
// from its cache by its client.
func TestDiesManagerAPIReader(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	counted := &gets{}
	cfg := rest.CopyConfig(config)
	cfg.Wrap(func(rt http.RoundTripper) http.RoundTripper {
		counted.next = rt
		return counted
	})
	mgr, err := crclient.NewManager(cfg, schemes.Default(), manager.Options{
		Metrics:                metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress: "0",
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = mgr.Start(ctx) }()

	ns := fmt.Sprintf("apireader-%d", time.Now().UnixNano())
	dies := mgr.GetCache().(*crclient.Cache).Dies()
	if _, err := client.For[*corev1.Namespace](dies).Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{"app": "web"}
	if _, err := client.For[*appsv1.Deployment](dies).Create(ctx, &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "web"},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr.To[int32](2),
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:1"}}},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	key := crc.ObjectKey{Namespace: ns, Name: "web"}

	// the client reads from the cache, once informed
	if err := mgr.GetClient().Get(ctx, key, &dieappsv1.DeploymentDieMut{}); err != nil {
		t.Fatal(err)
	}
	before := counted.n.Load()
	if err := mgr.GetClient().Get(ctx, key, &appsv1.Deployment{}); err != nil {
		t.Fatal(err)
	}
	if n := counted.n.Load() - before; n != 0 {
		t.Errorf("the client read %d deployments from the server", n)
	}

	// the API reader reads from the server, of every type
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(appsv1.SchemeGroupVersion.WithKind("Deployment"))
	m := &metav1.PartialObjectMetadata{}
	m.SetGroupVersionKind(appsv1.SchemeGroupVersion.WithKind("Deployment"))
	objs := []crc.Object{&appsv1.Deployment{}, &dieappsv1.DeploymentDieMut{}, u, m}
	before = counted.n.Load()
	for _, obj := range objs {
		if err := mgr.GetAPIReader().Get(ctx, key, obj); err != nil {
			t.Fatalf("API reader of %T: %v", obj, err)
		}
		if obj.GetName() != "web" {
			t.Errorf("API reader of %T read %q", obj, obj.GetName())
		}
	}
	if n := counted.n.Load() - before; n != int32(len(objs)) {
		t.Errorf("the API reader read %d deployments from the server, of %d reads", n, len(objs))
	}
	if d := objs[0].(*appsv1.Deployment); *d.Spec.Replicas != 2 {
		t.Errorf("API reader read %+v", d.Spec)
	}
	if md := objs[3].(*metav1.PartialObjectMetadata); md.ResourceVersion == "" || md.UID == "" {
		t.Errorf("metadata %+v", md.ObjectMeta)
	}
}
