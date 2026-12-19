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

package client

import (
	"context"
	"fmt"
	"reflect"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"reconciler.io/dies/v2/die/lists"
	"reconciler.io/dies/v2/die/schemes"
)

// typed is a typed view of the untyped client, of a kind: it sends each
// request to the untyped client, with its kind first, so that a call's
// [OfKind] overrides it, converting what it is given to unstructured
// objects, and what is returned to new values of like's type.
type typed[O Object] struct {
	c    Client
	gvk  schema.GroupVersionKind
	like O
}

func (t *typed[O]) Kind() schema.GroupVersionKind { return t.gvk }
func (t *typed[O]) Untyped() Client               { return t.c }
func (t *typed[O]) Scheme() *schemes.Composite    { return t.c.Scheme() }
func (t *typed[O]) RESTMapper() meta.RESTMapper   { return t.c.RESTMapper() }
func (t *typed[O]) SubResource(subresource string) TypedSubResourceClient[O] {
	return &typedSub[O]{t: t, c: t.c.SubResource(subresource)}
}

// decode returns an unstructured object as a new O.
func (t *typed[O]) decode(u *unstructured.Unstructured, err error) (O, error) {
	return t.decodeLike(t.like, u, err)
}

func (t *typed[O]) decodeLike(like Object, u *unstructured.Unstructured, err error) (O, error) {
	var zero O
	if err != nil {
		return zero, err
	}
	return as[O](FromUnstructured(t.Scheme(), u, like))
}

// encode returns an object as an unstructured object of a kind.
func (t *typed[O]) encode(obj O, gvk schema.GroupVersionKind) (*unstructured.Unstructured, error) {
	if reflect.ValueOf(obj).IsNil() {
		return nil, fmt.Errorf("client: a nil %T can't be sent", obj)
	}
	return ToUnstructured(t.Scheme(), obj, gvk)
}

func (t *typed[O]) Get(ctx context.Context, key ObjectKey, opts ...GetOption) (O, error) {
	return t.decode(t.c.Get(ctx, key, t.readOptions(withKind[GetOption](t.gvk, opts))...))
}

// metadataOnly reports whether the client's type is of objects' metadata
// only, which it reads only of: *metav1.PartialObjectMetadata, or its die.
func (t *typed[O]) metadataOnly() bool { return IsMetadataOnly(t.like) }

// IsMetadataOnly reports whether an object is of another's metadata only:
// a *metav1.PartialObjectMetadata, or its die, which typed clients and
// informers of read only objects' metadata.
func IsMetadataOnly(obj any) bool {
	if _, ok := obj.(*metav1.PartialObjectMetadata); ok {
		return true
	}
	// a nil die is asked as a blank one
	if v := reflect.ValueOf(obj); v.Kind() == reflect.Pointer && v.IsNil() {
		obj = reflect.New(v.Type().Elem()).Interface()
	}
	d, ok := obj.(interface{ DieRootType() reflect.Type })
	return ok && d.DieRootType() == partialObjectMetadata
}

var partialObjectMetadata = reflect.TypeFor[metav1.PartialObjectMetadata]()

// readOptions returns the options of a read, after [MetadataOnly] for a
// client of objects' metadata.
func (t *typed[O]) readOptions(opts []GetOption) []GetOption {
	if t.metadataOnly() {
		return append([]GetOption{MetadataOnly}, opts...)
	}
	return opts
}

// listOptions returns the options of a List or Watch, after
// [MetadataOnly] for a client of objects' metadata.
func (t *typed[O]) listOptions(opts []ListOption) []ListOption {
	if t.metadataOnly() {
		return append([]ListOption{MetadataOnly}, opts...)
	}
	return opts
}

func (t *typed[O]) List(ctx context.Context, opts ...ListOption) (*lists.List[O], error) {
	l, err := t.c.List(ctx, t.listOptions(withKind[ListOption](t.gvk, opts))...)
	if err != nil {
		return nil, err
	}
	out := &lists.List[O]{TypeMeta: l.TypeMeta, ListMeta: l.ListMeta, Items: make([]O, len(l.Items))}
	for i, item := range l.Items {
		if out.Items[i], err = t.decode(item, nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t *typed[O]) Watch(ctx context.Context, opts ...ListOption) (Watcher[O], error) {
	w, err := t.c.Watch(ctx, t.listOptions(withKind[ListOption](t.gvk, opts))...)
	if err != nil {
		return nil, err
	}
	return mapWatcher(w, func(e Event[*unstructured.Unstructured]) Event[O] {
		out := Event[O]{Type: e.Type, Err: e.Err}
		if e.Object != nil && e.Err == nil {
			out.Object, out.Err = t.decode(e.Object, nil)
		}
		return out
	}), nil
}

func (t *typed[O]) Create(ctx context.Context, obj O, opts ...CreateOption) (O, error) {
	opts = withKind[CreateOption](t.gvk, opts)
	u, err := t.encode(obj, ApplyCreateOptions(opts...).GVK)
	if err != nil {
		var zero O
		return zero, err
	}
	u, err = t.c.Create(ctx, u, opts...)
	return t.decodeLike(obj, u, err)
}

func (t *typed[O]) Update(ctx context.Context, obj O, opts ...UpdateOption) (O, error) {
	return t.update(ctx, t.c, obj, opts)
}

// update sends an update of obj to a client of the object or of a
// subresource.
func (t *typed[O]) update(ctx context.Context, c interface {
	Update(context.Context, *unstructured.Unstructured, ...UpdateOption) (*unstructured.Unstructured, error)
}, obj O, opts []UpdateOption) (O, error) {
	opts = withKind[UpdateOption](t.gvk, opts)
	u, err := t.encode(obj, ApplyUpdateOptions(opts...).GVK)
	if err != nil {
		var zero O
		return zero, err
	}
	u, err = c.Update(ctx, u, opts...)
	return t.decodeLike(obj, u, err)
}

func (t *typed[O]) Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (O, error) {
	return t.decode(t.c.Patch(ctx, key, patch, withKind[PatchOption](t.gvk, opts)...))
}

func (t *typed[O]) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...PatchOption) (O, error) {
	u, err := t.c.Apply(ctx, ac, withKind[PatchOption](t.gvk, opts)...)
	return t.decodeLike(resultLike(ac, t.like), u, err)
}

func (t *typed[O]) Delete(ctx context.Context, key ObjectKey, opts ...DeleteOption) error {
	return t.c.Delete(ctx, key, withKind[DeleteOption](t.gvk, opts)...)
}

func (t *typed[O]) DeleteAllOf(ctx context.Context, opts ...DeleteAllOfOption) error {
	return t.c.DeleteAllOf(ctx, withKind[DeleteAllOfOption](t.gvk, opts)...)
}

// typedSub is a typed view of the untyped client of a subresource, of the
// typed client's kind.
type typedSub[O Object] struct {
	t *typed[O]
	c SubResourceClient
}

func (s *typedSub[O]) Bodies() SubResourceBodyClient {
	return &kindedBody{SubResourceBodyClient: s.c.Bodies(), gvk: s.t.gvk}
}

func (s *typedSub[O]) Get(ctx context.Context, key ObjectKey, opts ...GetOption) (O, error) {
	return s.t.decode(s.c.Get(ctx, key, withKind[GetOption](s.t.gvk, opts)...))
}

func (s *typedSub[O]) Update(ctx context.Context, obj O, opts ...UpdateOption) (O, error) {
	return s.t.update(ctx, s.c, obj, opts)
}

func (s *typedSub[O]) Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (O, error) {
	return s.t.decode(s.c.Patch(ctx, key, patch, withKind[PatchOption](s.t.gvk, opts)...))
}

func (s *typedSub[O]) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...PatchOption) (O, error) {
	u, err := s.c.Apply(ctx, ac, withKind[PatchOption](s.t.gvk, opts)...)
	return s.t.decodeLike(resultLike(ac, s.t.like), u, err)
}

// kindOption is an option of each method, as [OfKind] is.
type kindOption interface {
	GetOption
	ListOption
	CreateOption
	UpdateOption
	PatchOption
	DeleteOption
	DeleteAllOfOption
}

// withKind returns the options of a call, after the client's kind, if it
// has one, which an [OfKind] of the call's overrides.
func withKind[X any](gvk schema.GroupVersionKind, opts []X) []X {
	if gvk.Empty() {
		return opts
	}
	var k kindOption = OfKind(gvk)
	return append([]X{k.(X)}, opts...)
}

// kindedBody is the client of a subresource's bodies, of a typed client's
// kind.
type kindedBody struct {
	SubResourceBodyClient
	gvk schema.GroupVersionKind
}

func (b *kindedBody) Get(ctx context.Context, key ObjectKey, opts ...GetOption) (*unstructured.Unstructured, error) {
	return b.SubResourceBodyClient.Get(ctx, key, withKind[GetOption](b.gvk, opts)...)
}

func (b *kindedBody) Create(ctx context.Context, key ObjectKey, body *unstructured.Unstructured, opts ...CreateOption) (*unstructured.Unstructured, error) {
	return b.SubResourceBodyClient.Create(ctx, key, body, withKind[CreateOption](b.gvk, opts)...)
}

func (b *kindedBody) Update(ctx context.Context, key ObjectKey, body *unstructured.Unstructured, opts ...UpdateOption) (*unstructured.Unstructured, error) {
	return b.SubResourceBodyClient.Update(ctx, key, body, withKind[UpdateOption](b.gvk, opts)...)
}

func (b *kindedBody) Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (*unstructured.Unstructured, error) {
	return b.SubResourceBodyClient.Patch(ctx, key, patch, withKind[PatchOption](b.gvk, opts)...)
}

func (b *kindedBody) Apply(ctx context.Context, key ObjectKey, ac runtime.ApplyConfiguration, opts ...PatchOption) (*unstructured.Unstructured, error) {
	return b.SubResourceBodyClient.Apply(ctx, key, ac, withKind[PatchOption](b.gvk, opts)...)
}

// typedBody is a typed view of a subresource's bodies.
type typedBody[B Object] struct {
	c SubResourceBodyClient
}

func (t *typedBody[B]) like() B {
	var zero B
	return orZero(zero)
}

func (t *typedBody[B]) encode(body B) (*unstructured.Unstructured, error) {
	if reflect.ValueOf(body).IsNil() {
		return nil, fmt.Errorf("client: a nil %T can't be sent", body)
	}
	return ToUnstructured(t.c.Scheme(), body, schema.GroupVersionKind{})
}

// decode returns a subresource's response as a new value of like's type,
// or the zero B for a response of a Status, as of an eviction.
func (t *typedBody[B]) decode(like B, u *unstructured.Unstructured, err error) (B, error) {
	var zero B
	if err != nil {
		return zero, err
	}
	if IsStatus(u) {
		if _, want := any(u).(B); !want {
			return zero, nil
		}
	}
	return as[B](FromUnstructured(t.c.Scheme(), u, like))
}

func (t *typedBody[B]) Get(ctx context.Context, key ObjectKey, opts ...GetOption) (B, error) {
	u, err := t.c.Get(ctx, key, opts...)
	return t.decode(t.like(), u, err)
}

func (t *typedBody[B]) Create(ctx context.Context, key ObjectKey, body B, opts ...CreateOption) (B, error) {
	u, err := t.encode(body)
	if err != nil {
		return u2b[B](err)
	}
	u, err = t.c.Create(ctx, key, u, opts...)
	return t.decode(body, u, err)
}

func (t *typedBody[B]) Update(ctx context.Context, key ObjectKey, body B, opts ...UpdateOption) (B, error) {
	u, err := t.encode(body)
	if err != nil {
		return u2b[B](err)
	}
	u, err = t.c.Update(ctx, key, u, opts...)
	return t.decode(body, u, err)
}

func (t *typedBody[B]) Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (B, error) {
	u, err := t.c.Patch(ctx, key, patch, opts...)
	return t.decode(t.like(), u, err)
}

func (t *typedBody[B]) Apply(ctx context.Context, key ObjectKey, ac runtime.ApplyConfiguration, opts ...PatchOption) (B, error) {
	u, err := t.c.Apply(ctx, key, ac, opts...)
	return t.decode(resultLike(ac, t.like()).(B), u, err)
}

// u2b returns the zero B, and an error.
func u2b[B any](err error) (B, error) {
	var zero B
	return zero, err
}

// as returns a value as type X.
func as[X any, Y any](v Y, err error) (X, error) {
	var zero X
	if err != nil {
		return zero, err
	}
	x, ok := any(v).(X)
	if !ok {
		return zero, fmt.Errorf("client: returned %T, want %s", v, reflect.TypeFor[X]())
	}
	return x, nil
}

// orZero returns x, or if it is a nil pointer a pointer to a zero value, for
// a value only of its type.
func orZero[X any](x X) X {
	v := reflect.ValueOf(&x).Elem()
	if v.Kind() == reflect.Pointer && v.IsNil() {
		v.Set(reflect.New(v.Type().Elem()))
	}
	return x
}

// IsStatus reports whether an unstructured object is a Status, as a
// subresource's response may be, such as an eviction's.
func IsStatus(u *unstructured.Unstructured) bool {
	return u.GetAPIVersion() == "v1" && u.GetKind() == "Status"
}
