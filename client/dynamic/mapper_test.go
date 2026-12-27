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
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// slowMapper knows a kind once reset, and whose looks that miss it all
// do before any returns.
type slowMapper struct {
	meta.RESTMapper
	mu    sync.Mutex
	known bool
	start *sync.WaitGroup
}

func (m *slowMapper) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.known = true
}

func (m *slowMapper) RESTMapping(gk schema.GroupKind, versions ...string) (*meta.RESTMapping, error) {
	m.mu.Lock()
	known := m.known
	m.mu.Unlock()
	if !known {
		m.start.Done()
		m.start.Wait()
		return nil, &meta.NoKindMatchError{GroupKind: gk, SearchedVersions: versions}
	}
	return &meta.RESTMapping{}, nil
}

// Requests that miss a kind at once all find it, though only one of them
// rediscovers the kinds.
func TestRefreshingMapperOfConcurrentRequests(t *testing.T) {
	const n = 8
	m := &slowMapper{start: &sync.WaitGroup{}}
	m.start.Add(n)
	r := NewRefreshingRESTMapper(m, time.Minute)
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() { _, errs[i] = r.RESTMapping(schema.GroupKind{Kind: "Widget"}, "v1") })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("%d: %v", i, err)
		}
	}
}
