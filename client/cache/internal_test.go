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
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// After each handover, each object is in one source.
func TestOneSourceEach(t *testing.T) {
	var objs []client.Object
	for _, ns := range []string{"a", "b", "c"} {
		stamped := diecorev1.PodDieBlank.DieStamp(func(m *diecorev1.PodDieMut) {
			m.Metadata().Namespace().Set(ns)
			m.Metadata().Name().Set("web")
		})
		objs = append(objs, stamped)
	}
	c := New(fake.New(schemes.Default(), fake.WithObjects(objs...)))
	gvk := schema.GroupVersionKind{Version: "v1", Kind: "Pod"}
	base, stop := context.WithCancel(context.Background())
	defer stop()

	type step struct {
		name string
		opts []InformOption
	}
	cancels := map[string]func(){}
	check := func(when string, want int) {
		t.Helper()
		// its cache, whether or not any informer still informs of it
		c.mu.Lock()
		kc := c.kinds[gvk]
		c.mu.Unlock()
		deadline := time.Now().Add(5 * time.Second)
		for {
			kc.mu.Lock()
			held := map[string]int{}
			ready := true
			for spec, s := range kc.sources {
				if !kc.wanted[spec] || !s.synced() {
					ready = false
				}
				for _, key := range s.inf.GetIndexer().ListKeys() {
					held[key]++
				}
			}
			kc.mu.Unlock()
			if ready {
				for key, n := range held {
					if n != 1 {
						t.Errorf("%s: %s is in %d sources", when, key, n)
					}
				}
				if len(held) != want {
					kc.mu.Lock()
					for spec, s := range kc.sources {
						t.Logf("%+v: %v", spec, s.inf.GetIndexer().ListKeys())
					}
					kc.mu.Unlock()
					t.Errorf("%s: %d objects held, want %d", when, len(held), want)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: never handed over", when)
			}
			time.Sleep(syncPoll)
		}
	}
	start := func(s step) {
		ctx, cancel := context.WithCancel(base)
		i, err := c.Inform(ctx, gvk, s.opts...)
		dietesting.NoError(t, err)
		cancels[s.name] = func() {
			cancel()
			<-i.Done()
		}
	}
	start(step{"meta a", []InformOption{MetadataOnly, Namespace("a")}})
	check("metadata of a", 1)
	start(step{"full a", []InformOption{Namespace("a")}})
	check("metadata and whole objects of a", 1)
	start(step{"meta all", []InformOption{MetadataOnly}})
	check("metadata of all, whole objects of a", 3)
	start(step{"full b", []InformOption{Namespace("b")}})
	check("metadata of all, whole objects of a and b", 3)
	start(step{"full all", nil})
	check("whole objects of all", 3)
	cancels["full all"]()
	check("all but whole objects of all", 3)
	cancels["meta all"]()
	check("whole objects of a and b, metadata of a", 2)
	cancels["full a"]()
	cancels["full b"]()
	check("metadata of a", 1)
	cancels["meta a"]()
	check("nothing", 0)
}
