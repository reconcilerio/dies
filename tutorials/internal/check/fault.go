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

package check

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/lists"
)

// Injected is the error a test injects, through [Failing], [FailingMut] or
// [FailingClient], to check that the learner's code returns the errors it
// meets rather than dropping them.
var Injected = errors.New("the test's injected error")

// Propagated fails the test unless err is, or wraps, [Injected]: the
// learner's code should return the error it met.
func Propagated(t testing.TB, what string, err error, hints ...string) bool {
	t.Helper()
	if errors.Is(err, Injected) {
		return true
	}
	got := "got:  no error"
	if err != nil {
		got = fmt.Sprintf("got:  %v", err)
	}
	report(t, Marker, what, []string{got, fmt.Sprintf("want: %v", Injected)}, hints)
	return false
}

// Failing returns a copy of an immutable root die whose every write fails
// with [Injected]: the copies and stamps of it fail too, as an observer
// that fails is kept by them. A write that changes nothing doesn't fail.
func Failing[D interface {
	DieObserve(func(M, die.Change[D]) error) D
}, M any](d D) D {
	return d.DieObserve(func(M, die.Change[D]) error { return Injected })
}

// FailingAt returns a copy of an immutable root die whose writes to a
// location within it, which target returns, fail with [Injected], as
// [Failing] does, while its other writes succeed: to fail a later step of a
// function, rather than its first.
func FailingAt[D interface {
	DieStamp(func(M) error) (D, error)
}, M die.MutableDie, L interface {
	die.Located
	DieReadOnly() LI
}, LI any](t testing.TB, d D, target func(m M) L) D {
	t.Helper()
	stamped, err := d.DieStamp(func(m M) error {
		return die.ObserveAt(m, target, func(L, die.Change[LI]) error { return Injected })
	})
	if err != nil {
		t.Fatalf("observing the die: %v", err)
	}
	return stamped
}

// FailingAtMut makes writes to a location within a mutable die, which
// target returns, fail with [Injected], as [FailingAt] does, and returns
// it: such as a write an observer makes.
func FailingAtMut[M die.MutableDie, L interface {
	die.Located
	DieReadOnly() LI
}, LI any](t testing.TB, m M, target func(m M) L) M {
	t.Helper()
	if err := die.ObserveAt(m, target, func(L, die.Change[LI]) error { return Injected }); err != nil {
		t.Fatalf("observing the die: %v", err)
	}
	return m
}

// FailingMut makes every write to a mutable die, or to the part of its root
// it is, fail with [Injected], and returns it.
func FailingMut[M interface {
	DieObserve(func(M, die.Change[D]) error) error
}, D any](t testing.TB, m M) M {
	t.Helper()
	if err := m.DieObserve(func(M, die.Change[D]) error { return Injected }); err != nil {
		t.Fatalf("observing the die: %v", err)
	}
	return m
}

// Verb is a [FailingClient] condition: a request of any of the verbs, such
// as "get" or "apply", of the main resource or a subresource.
func Verb(verbs ...string) func(r client.Request) bool {
	return func(r client.Request) bool { return slices.Contains(verbs, r.Verb) }
}

// FailingClient returns a client of c whose requests fail with [Injected]
// when fail says they should, before they're sent; the others are sent to
// c.
func FailingClient(c client.Retypeable, fail func(r client.Request) bool) client.Client {
	return &failing{Client: c.Untyped(), fail: fail}
}

type failing struct {
	client.Client
	fail func(r client.Request) bool
}

func (c *failing) Unwrap() client.Client  { return c.Client }
func (c *failing) Untyped() client.Client { return c }
func (c *failing) err(r client.Request) error {
	if c.fail(r) {
		return Injected
	}
	return nil
}

func nameOf(u *unstructured.Unstructured) (string, string) {
	if u == nil {
		return "", ""
	}
	return u.GetNamespace(), u.GetName()
}

func (c *failing) Get(ctx context.Context, key client.ObjectKey, opts ...client.GetOption) (*unstructured.Unstructured, error) {
	if err := c.err(client.Request{Verb: "get", GVK: client.ApplyGetOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name}); err != nil {
		return nil, err
	}
	return c.Client.Get(ctx, key, opts...)
}

func (c *failing) List(ctx context.Context, opts ...client.ListOption) (*lists.List[*unstructured.Unstructured], error) {
	o := client.ApplyListOptions(opts...)
	if err := c.err(client.Request{Verb: "list", GVK: o.GVK, Namespace: o.Namespace}); err != nil {
		return nil, err
	}
	return c.Client.List(ctx, opts...)
}

func (c *failing) Create(ctx context.Context, obj *unstructured.Unstructured, opts ...client.CreateOption) (*unstructured.Unstructured, error) {
	ns, name := nameOf(obj)
	if err := c.err(client.Request{Verb: "create", GVK: obj.GroupVersionKind(), Namespace: ns, Name: name}); err != nil {
		return nil, err
	}
	return c.Client.Create(ctx, obj, opts...)
}

func (c *failing) Update(ctx context.Context, obj *unstructured.Unstructured, opts ...client.UpdateOption) (*unstructured.Unstructured, error) {
	ns, name := nameOf(obj)
	if err := c.err(client.Request{Verb: "update", GVK: obj.GroupVersionKind(), Namespace: ns, Name: name}); err != nil {
		return nil, err
	}
	return c.Client.Update(ctx, obj, opts...)
}

func (c *failing) Patch(ctx context.Context, key client.ObjectKey, patch client.Patch, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	if err := c.err(client.Request{Verb: "patch", GVK: client.ApplyPatchOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name}); err != nil {
		return nil, err
	}
	return c.Client.Patch(ctx, key, patch, opts...)
}

func (c *failing) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	if err := c.err(client.Request{Verb: "apply", GVK: client.ApplyPatchOptions(opts...).GVK}); err != nil {
		return nil, err
	}
	return c.Client.Apply(ctx, ac, opts...)
}

func (c *failing) Delete(ctx context.Context, key client.ObjectKey, opts ...client.DeleteOption) error {
	if err := c.err(client.Request{Verb: "delete", GVK: client.ApplyDeleteOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name}); err != nil {
		return err
	}
	return c.Client.Delete(ctx, key, opts...)
}

func (c *failing) SubResource(subresource string) client.SubResourceClient {
	return &failingSub{SubResourceClient: c.Client.SubResource(subresource), c: c, sub: subresource}
}

type failingSub struct {
	client.SubResourceClient
	c   *failing
	sub string
}

func (s *failingSub) Get(ctx context.Context, key client.ObjectKey, opts ...client.GetOption) (*unstructured.Unstructured, error) {
	if err := s.c.err(client.Request{Verb: "get", GVK: client.ApplyGetOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: s.sub}); err != nil {
		return nil, err
	}
	return s.SubResourceClient.Get(ctx, key, opts...)
}

func (s *failingSub) Update(ctx context.Context, obj *unstructured.Unstructured, opts ...client.UpdateOption) (*unstructured.Unstructured, error) {
	ns, name := nameOf(obj)
	if err := s.c.err(client.Request{Verb: "update", GVK: obj.GroupVersionKind(), Namespace: ns, Name: name, Subresource: s.sub}); err != nil {
		return nil, err
	}
	return s.SubResourceClient.Update(ctx, obj, opts...)
}

func (s *failingSub) Patch(ctx context.Context, key client.ObjectKey, patch client.Patch, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	if err := s.c.err(client.Request{Verb: "patch", GVK: client.ApplyPatchOptions(opts...).GVK, Namespace: key.Namespace, Name: key.Name, Subresource: s.sub}); err != nil {
		return nil, err
	}
	return s.SubResourceClient.Patch(ctx, key, patch, opts...)
}

func (s *failingSub) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...client.PatchOption) (*unstructured.Unstructured, error) {
	if err := s.c.err(client.Request{Verb: "apply", GVK: client.ApplyPatchOptions(opts...).GVK, Subresource: s.sub}); err != nil {
		return nil, err
	}
	return s.SubResourceClient.Apply(ctx, ac, opts...)
}
