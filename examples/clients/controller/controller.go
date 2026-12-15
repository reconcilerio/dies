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

// Package controller is an example of a controller written with the dies
// client: it informs of Deployments, by a cache, and reconciles each as its
// handler is told of it, reporting its replicas in an annotation, by a
// patch of the difference, locked to the Deployment as it was read, which
// it retries on a conflict, and records an event of each report.
package controller

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/cache"
	"reconciler.io/dies/client/v2/events"
)

// Annotation is the annotation of a Deployment's replicas.
const Annotation = "example.dev/replicas"

// Controller reports the replicas of Deployments.
type Controller struct {
	deployments client.TypedClient[*dieappsv1.DeploymentDie]
	recorder    *events.Recorder
	queue       chan client.ObjectKey

	mu      sync.Mutex
	queued  map[client.ObjectKey]bool
	retries map[client.ObjectKey]int
}

// New returns a controller of Deployments, by a cache.
func New(ctx context.Context, c *cache.Client) *Controller {
	return &Controller{
		deployments: client.For[*dieappsv1.DeploymentDie](c),
		recorder:    events.New(ctx, c, "replica-reporter"),
		queue:       make(chan client.ObjectKey, 100),
		queued:      map[client.ObjectKey]bool{},
		retries:     map[client.ObjectKey]int{},
	}
}

// Run informs of Deployments, and reconciles each it is told of, until ctx
// is done.
func (c *Controller) Run(ctx context.Context) error {
	i, err := cache.Inform(ctx, c.deployments)
	if err != nil {
		return err
	}
	if err := i.WaitForSync(ctx); err != nil {
		return err
	}
	enqueue := func(d *dieappsv1.DeploymentDie) { c.enqueue(client.KeyOf(d)) }
	if _, err := cache.AddTypedHandler(i, cache.TypedHandler[*dieappsv1.DeploymentDie]{
		OnAdd:    func(d *dieappsv1.DeploymentDie, _ bool) { enqueue(d) },
		OnUpdate: func(_, d *dieappsv1.DeploymentDie) { enqueue(d) },
	}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case key := <-c.queue:
			c.mu.Lock()
			delete(c.queued, key)
			c.mu.Unlock()
			if err := c.Reconcile(ctx, key); err != nil {
				c.retry(ctx, key)
				continue
			}
			c.mu.Lock()
			delete(c.retries, key)
			c.mu.Unlock()
		}
	}
}

func (c *Controller) enqueue(key client.ObjectKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.queued[key] {
		return
	}
	c.queued[key] = true
	c.queue <- key
}

// retry reconciles a key again, after a backoff.
func (c *Controller) retry(ctx context.Context, key client.ObjectKey) {
	c.mu.Lock()
	c.retries[key]++
	delay := time.Duration(c.retries[key]) * 10 * time.Millisecond
	c.mu.Unlock()
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(delay):
			c.enqueue(key)
		}
	}()
}

// Reconcile reports a Deployment's replicas, if they aren't already: read
// from the cache, and patched by the difference, locked to the Deployment
// as it was read, so that a change since conflicts, to be retried.
func (c *Controller) Reconcile(ctx context.Context, key client.ObjectKey) error {
	d, err := c.deployments.Get(ctx, key)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	replicas := strconv.Itoa(int(d.Spec().Replicas().Get()))
	if d.Metadata().Annotations().At(Annotation) == replicas {
		return nil
	}
	reported, err := d.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Metadata().Annotations().Set(Annotation, replicas)
	})
	if err != nil {
		return fmt.Errorf("annotating %s: %w", key, err)
	}
	if _, err := c.deployments.Patch(ctx, key, client.MergeFrom(d, reported), client.OptimisticLockOf(d), client.FieldOwner("replica-reporter")); err != nil {
		return fmt.Errorf("reporting the replicas of %s: %w", key, err)
	}
	c.recorder.Eventf(d, nil, corev1.EventTypeNormal, "Reported", "Report", "reported %s replicas", replicas)
	return nil
}
