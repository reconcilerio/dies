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

package crclient_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	crc "sigs.k8s.io/controller-runtime/pkg/client"
	crfake "sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	dieclient "reconciler.io/dies/client/v2"
	diefake "reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/examples/clients/crclient"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A controller-runtime manager of dies: a controller of mutable deployment
// dies, which owns config map dies, reads and writes through the manager's
// client, of the dies cache, and lists, by a field index, Go types.
func TestManager(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := diefake.New(schemes.Default(), diefake.WithObjects(deployment(t)))
	mgr, err := crclient.NewManager(&rest.Config{Host: "https://fake.invalid"}, schemes.Default(), manager.Options{
		Metrics:                metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress: "0",
	}, crclient.WithEngine(func(*rest.Config) (dieclient.Client, error) { return f, nil }))
	dietesting.NoError(t, err)

	// config maps are indexed by the deployment they're of
	dietesting.NoError(t, mgr.GetFieldIndexer().IndexField(ctx, &diecorev1.ConfigMapDieMut{}, "of", func(o crc.Object) []string {
		return []string{o.GetLabels()["of"]}
	}))

	var reconciled atomic.Int32
	r := reconcile.Func(func(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
		c := mgr.GetClient()
		d := &dieappsv1.DeploymentDieMut{}
		if err := c.Get(ctx, req.NamespacedName, d); err != nil {
			return reconcile.Result{}, crc.IgnoreNotFound(err)
		}
		cm := diecorev1.ConfigMapDieBlank.DieMutable()
		cm.SetNamespace(req.Namespace)
		cm.SetName(req.Name + "-config")
		if _, err := controllerutil.CreateOrUpdate(ctx, c, cm, func() error {
			cm.Metadata().Labels().Set("of", req.Name)
			cm.Data().Set("replicas", "2")
			return controllerutil.SetControllerReference(d, cm, mgr.GetScheme())
		}); err != nil {
			return reconcile.Result{}, err
		}
		reconciled.Add(1)
		return reconcile.Result{}, nil
	})
	dietesting.NoError(t, builder.ControllerManagedBy(mgr).
		For(&dieappsv1.DeploymentDieMut{}).
		Owns(&diecorev1.ConfigMapDieMut{}).
		Complete(r))

	go func() { _ = mgr.Start(ctx) }()

	deadline := time.Now().Add(10 * time.Second)
	for reconciled.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if reconciled.Load() == 0 {
		t.Fatal("not reconciled")
	}

	// the config map was written, owned by the deployment
	cm, err := dieclient.For[*corev1.ConfigMap](f).Get(ctx, dieclient.ObjectKey{Namespace: "default", Name: "web-config"})
	dietesting.NoError(t, err)
	if cm.Data["replicas"] != "2" || len(cm.OwnerReferences) != 1 || cm.OwnerReferences[0].Kind != "Deployment" {
		t.Errorf("config map %+v", cm)
	}
	// and is listed from the cache by its index
	var listed *corev1.ConfigMapList
	for time.Now().Before(deadline) {
		listed = &corev1.ConfigMapList{}
		dietesting.NoError(t, mgr.GetClient().List(ctx, listed, crc.InNamespace("default"), crc.MatchingFields{"of": "web"}))
		if len(listed.Items) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(listed.Items) != 1 {
		t.Errorf("listed by index %d", len(listed.Items))
	}

	// the API reader reads from the server, never the cache, of any type
	gets := func() int {
		n := 0
		for _, a := range f.Dynamic.Actions() {
			if a.GetVerb() == "get" && a.GetResource().Resource == "deployments" {
				n++
			}
		}
		return n
	}
	before := gets()
	dietesting.NoError(t, mgr.GetClient().Get(ctx, key, &dieappsv1.DeploymentDieMut{}))
	if gets() != before {
		t.Error("the manager's client read a deployment from the server")
	}
	goType := &appsv1.Deployment{}
	dietesting.NoError(t, mgr.GetAPIReader().Get(ctx, key, goType))
	dietesting.NoError(t, mgr.GetAPIReader().Get(ctx, key, &dieappsv1.DeploymentDieMut{}))
	if gets() != before+2 || *goType.Spec.Replicas != 2 {
		t.Errorf("the API reader read %d deployments from the server, %+v", gets()-before, goType.Spec)
	}
	apiList := &appsv1.DeploymentList{}
	dietesting.NoError(t, mgr.GetAPIReader().List(ctx, apiList, crc.InNamespace("default")))
	if len(apiList.Items) != 1 {
		t.Errorf("the API reader listed %d", len(apiList.Items))
	}

	// the manager's dies client is its cache's: its reads are of the same
	// informers
	dies, err := crclient.DiesClient(mgr, schemes.Default())
	dietesting.NoError(t, err)
	if dies != mgr.GetCache().(*crclient.Cache).Dies() {
		t.Error("the dies client isn't the cache's")
	}
	byIndex, err := dieclient.For[*diecorev1.ConfigMapDie](dies).List(ctx, dieclient.InNamespace("default"), dieclient.MatchingFields{"of": "web"})
	dietesting.NoError(t, err)
	if len(byIndex.Items) != 1 || byIndex.Items[0].Data().At("replicas") != "2" {
		t.Errorf("dies listed by index %v", byIndex.Items)
	}
}

// A dies client reads from a controller-runtime cache, or any reader, of
// the Go types of its scheme, converted, and otherwise uses its engine.
func TestCachedReads(t *testing.T) {
	ctx := context.Background()
	reader := crfake.NewClientBuilder().WithObjects(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web", Labels: map[string]string{"app": "web"}},
		Spec:       appsv1.DeploymentSpec{Replicas: ptr.To[int32](3)},
	}).Build()
	engine := diefake.New(schemes.Default())
	dies := crclient.CachedReads(engine, reader, reader.Scheme())

	deployments := dieclient.For[*dieappsv1.DeploymentDie](dies)
	d, err := deployments.Get(ctx, key)
	dietesting.NoError(t, err)
	if d.Spec().Replicas().Get() != 3 || d.Kind().Get() != "Deployment" {
		t.Errorf("read %v", d)
	}
	l, err := deployments.List(ctx, dieclient.InNamespace("default"), dieclient.MatchingLabels{"app": "web"})
	dietesting.NoError(t, err)
	if len(l.Items) != 1 || l.Items[0].Metadata().Name().Get() != "web" {
		t.Errorf("listed %v", l.Items)
	}
	// an uncached read is the engine's, which has none
	if _, err := deployments.Get(ctx, key, dieclient.Uncached); !apierrors.IsNotFound(err) {
		t.Errorf("uncached: %v", err)
	}
}
