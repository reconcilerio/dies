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

package dynamic

import (
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// NewRefreshingRESTMapper returns a REST mapper that, when a kind or
// resource isn't found, rediscovers the server's resources and looks again,
// so that kinds defined after the client was made, such as those of a
// custom resource definition just installed, are found. It rediscovers at
// most once an interval, so that requests of kinds that don't exist don't
// rediscover each time. [NewForConfig] maps by one, of the cluster's
// discovery, rediscovering at most once a second.
func NewRefreshingRESTMapper(m meta.ResettableRESTMapper, interval time.Duration) meta.ResettableRESTMapper {
	return &refreshingMapper{m: m, interval: interval}
}

type refreshingMapper struct {
	m        meta.ResettableRESTMapper
	interval time.Duration

	mu   sync.Mutex
	last time.Time
}

// again reports whether to look again, after an error of a look since a time,
// having rediscovered the server's resources, if they weren't found, and the
// mapper hasn't rediscovered within its interval; or if another request
// rediscovered them since, which the look may not have seen.
func (r *refreshingMapper) again(since time.Time, err error) bool {
	if !meta.IsNoMatchError(err) {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last.After(since) {
		return true
	}
	if !r.last.IsZero() && time.Since(r.last) < r.interval {
		return false
	}
	r.m.Reset()
	r.last = time.Now()
	return true
}

func (r *refreshingMapper) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m.Reset()
	r.last = time.Now()
}

func (r *refreshingMapper) KindFor(resource schema.GroupVersionResource) (schema.GroupVersionKind, error) {
	start := time.Now()
	gvk, err := r.m.KindFor(resource)
	if r.again(start, err) {
		return r.m.KindFor(resource)
	}
	return gvk, err
}

func (r *refreshingMapper) KindsFor(resource schema.GroupVersionResource) ([]schema.GroupVersionKind, error) {
	start := time.Now()
	gvks, err := r.m.KindsFor(resource)
	if r.again(start, err) {
		return r.m.KindsFor(resource)
	}
	return gvks, err
}

func (r *refreshingMapper) ResourceFor(input schema.GroupVersionResource) (schema.GroupVersionResource, error) {
	start := time.Now()
	gvr, err := r.m.ResourceFor(input)
	if r.again(start, err) {
		return r.m.ResourceFor(input)
	}
	return gvr, err
}

func (r *refreshingMapper) ResourcesFor(input schema.GroupVersionResource) ([]schema.GroupVersionResource, error) {
	start := time.Now()
	gvrs, err := r.m.ResourcesFor(input)
	if r.again(start, err) {
		return r.m.ResourcesFor(input)
	}
	return gvrs, err
}

func (r *refreshingMapper) RESTMapping(gk schema.GroupKind, versions ...string) (*meta.RESTMapping, error) {
	start := time.Now()
	m, err := r.m.RESTMapping(gk, versions...)
	if r.again(start, err) {
		return r.m.RESTMapping(gk, versions...)
	}
	return m, err
}

func (r *refreshingMapper) RESTMappings(gk schema.GroupKind, versions ...string) ([]*meta.RESTMapping, error) {
	start := time.Now()
	ms, err := r.m.RESTMappings(gk, versions...)
	if r.again(start, err) {
		return r.m.RESTMappings(gk, versions...)
	}
	return ms, err
}

func (r *refreshingMapper) ResourceSingularizer(resource string) (string, error) {
	return r.m.ResourceSingularizer(resource)
}
