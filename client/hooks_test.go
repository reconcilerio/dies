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

package client_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

type recordingHooks struct {
	mu   sync.Mutex
	seen []string
}

type key struct{}

func (h *recordingHooks) Before(ctx context.Context, r client.Request) context.Context {
	return context.WithValue(ctx, key{}, r.Verb)
}

func (h *recordingHooks) After(ctx context.Context, r client.Request, o client.Outcome) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := ctx.Value(key{}).(string) + " " + r.GVK.Kind + " " + r.Namespace + "/" + r.Name + " " + r.Subresource
	if o.Err != nil {
		s += " failed"
	}
	h.seen = append(h.seen, s)
}

// Hooks are told of each request of a client they wrap.
func TestHooks(t *testing.T) {
	ctx := context.Background()
	f := fake.New(schemes.Default())
	h := &recordingHooks{}
	pods := client.For[*diecorev1.PodDie](client.WithHooks(f, h))
	pod, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		_ = m.Metadata().Namespace().Set("default")
		_ = m.Metadata().Name().Set("web")
		return nil
	})
	dietesting.NoError(t, err)
	_, err = pods.Create(ctx, pod)
	dietesting.NoError(t, err)
	_, err = pods.Get(ctx, client.KeyOf(pod))
	dietesting.NoError(t, err)
	_, err = pods.SubResource("status").Get(ctx, client.KeyOf(pod))
	dietesting.NoError(t, err)
	_, err = pods.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	if _, err := pods.Get(ctx, client.ObjectKey{Namespace: "default", Name: "missing"}); err == nil {
		t.Error("got a missing pod")
	}
	dietesting.NoError(t, pods.Delete(ctx, client.KeyOf(pod)))
	want := []string{
		"create Pod default/web ",
		"get Pod default/web ",
		"get Pod default/web status",
		"list Pod default/ ",
		"get Pod default/missing  failed",
		"delete Pod default/web ",
	}
	if len(h.seen) != len(want) {
		t.Fatalf("seen %q", h.seen)
	}
	for i := range want {
		if h.seen[i] != want[i] {
			t.Errorf("%d: %q, want %q", i, h.seen[i], want[i])
		}
	}
	// the wrapped client's capabilities are the client's
	if _, err := client.DiscoveryOf(client.WithHooks(f, h)); err != nil {
		t.Errorf("discovery: %v", err)
	}
	_ = errors.New
}
