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
	"strings"
	"sync"

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	toolscache "k8s.io/client-go/tools/cache"

	"reconciler.io/dies/client/v2"
)

// source is an informer of a kind, of what a sourceSpec says, of
// unstructured objects, which lists and watches by the client, and resumes
// an interrupted watch with a backoff, as client-go's reflector does,
// until it is stopped, which stops its watch.
type source struct {
	spec sourceSpec
	// fields is the spec's field selector, which the server selected the
	// objects the source holds by
	fields fields.Selector
	inf    toolscache.SharedIndexInformer
	cancel context.CancelFunc
}

func (k *kindCache) start(spec sourceSpec) *source {
	engine, gvk := k.engine, k.gvk
	// a source lists and watches by its selectors, and excludes the
	// namespaces sources of their own watch
	options := func(opts metav1.ListOptions) client.ListOptions {
		var fieldSelectors []string
		for _, sel := range []string{opts.FieldSelector, spec.fields} {
			if sel != "" {
				fieldSelectors = append(fieldSelectors, sel)
			}
		}
		for _, ns := range spec.excluded() {
			fieldSelectors = append(fieldSelectors, "metadata.namespace!="+ns)
		}
		opts.FieldSelector = strings.Join(fieldSelectors, ",")
		if spec.labels != "" {
			if opts.LabelSelector != "" {
				opts.LabelSelector += ","
			}
			opts.LabelSelector += spec.labels
		}
		return client.ListOptions{GVK: gvk, Namespace: spec.namespace, MetadataOnly: spec.metadata, ListOptions: opts}
	}
	lw := &toolscache.ListWatch{
		ListWithContextFunc: func(ctx context.Context, opts metav1.ListOptions) (runtime.Object, error) {
			l, err := engine.List(ctx, options(opts))
			if err != nil {
				return nil, err
			}
			ul := &unstructured.UnstructuredList{Items: make([]unstructured.Unstructured, len(l.Items))}
			ul.SetGroupVersionKind(gvk.GroupVersion().WithKind(gvk.Kind + "List"))
			ul.SetResourceVersion(l.ResourceVersion)
			ul.SetContinue(l.Continue)
			for i, item := range l.Items {
				ul.Items[i] = *item
			}
			return ul, nil
		},
		WatchFuncWithContext: func(ctx context.Context, opts metav1.ListOptions) (watch.Interface, error) {
			w, err := engine.Watch(ctx, options(opts))
			if err != nil {
				return nil, err
			}
			return toWatch(w), nil
		},
	}
	example := &unstructured.Unstructured{}
	example.SetGroupVersionKind(gvk)
	indexers := toolscache.Indexers{toolscache.NamespaceIndex: toolscache.MetaNamespaceIndexFunc}
	for field, fn := range *k.indexers.Load() {
		indexers[indexName(field)] = indexOf(fn)
	}
	inf := toolscache.NewSharedIndexInformerWithOptions(
		toolscache.ToListWatcherWithWatchListSemantics(lw, listStreamer(engine)),
		example,
		toolscache.SharedIndexInformerOptions{Indexers: indexers, ObjectDescription: gvk.String()},
	)
	if transform := k.transform; transform != nil {
		_ = inf.SetTransform(func(obj any) (any, error) {
			if u, ok := obj.(*unstructured.Unstructured); ok {
				return transform(u)
			}
			return obj, nil
		})
	}
	ctx, cancel := context.WithCancel(logr.NewContext(context.Background(), k.logger))
	go inf.RunWithContext(ctx)
	return &source{spec: spec, fields: mustFields(spec.fields), inf: inf, cancel: cancel}
}

// listStreamer returns what says whether a client doesn't stream lists: the
// client it wraps, such as one of client.WithHooks, that does, or else the
// client, which does stream them. Of one that doesn't, but isn't known not
// to, a reflector would wait for the stream's end forever.
func listStreamer(engine client.Client) any {
	if s, ok := client.Capable[interface{ IsWatchListSemanticsUnSupported() bool }](engine); ok {
		return s
	}
	return engine
}

func (s *source) synced() bool { return s.inf.HasSynced() }

// resourceVersion returns the resource version of what the source holds, or
// "" if it isn't known: not the reflector's, which is of what it saw, some of
// which the source may not hold yet.
func (s *source) resourceVersion() string {
	return s.inf.GetIndexer().LastStoreSyncResourceVersion()
}

// version returns the resource version of what the source holds, as
// [versionOf] does an object's, or if it isn't known, of what it saw.
func (s *source) version() (uint64, bool) {
	rv := s.resourceVersion()
	if rv == "" {
		rv = s.inf.LastSyncResourceVersion()
	}
	return parseVersion(rv)
}

// stop stops the source, and its watch.
func (s *source) stop() { s.cancel() }

// out returns an object the source holds: of its metadata only for a read
// of metadata from a source of whole objects; a copy, unless noCopy.
func (s *source) out(u *unstructured.Unstructured, metadata, noCopy bool) *unstructured.Unstructured {
	if metadata && !s.spec.metadata {
		return client.StripToMetadata(u)
	}
	if noCopy {
		return u
	}
	return u.DeepCopy()
}

// toWatch returns a client's watch as a watch.Interface, of an Error event
// of the Status of an error, as a reflector expects, which relists after
// one of an expired resource version.
func toWatch(w client.Watcher[*unstructured.Unstructured]) watch.Interface {
	out := &adapted{w: w, result: make(chan watch.Event), done: make(chan struct{})}
	go func() {
		defer close(out.result)
		for e := range w.ResultChan() {
			ev := watch.Event{Type: e.Type, Object: e.Object}
			if e.Err != nil {
				status := apierrors.NewInternalError(e.Err).Status()
				if s, ok := e.Err.(apierrors.APIStatus); ok {
					status = s.Status()
				}
				ev = watch.Event{Type: watch.Error, Object: &status}
			}
			select {
			case out.result <- ev:
			case <-out.done:
				return
			}
		}
	}()
	return out
}

type adapted struct {
	w      client.Watcher[*unstructured.Unstructured]
	result chan watch.Event
	once   sync.Once
	done   chan struct{}
}

func (a *adapted) ResultChan() <-chan watch.Event { return a.result }

func (a *adapted) Stop() {
	a.once.Do(func() {
		close(a.done)
		a.w.Stop()
	})
}
