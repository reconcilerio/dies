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

// Package crclient adapts a dies client to controller-runtime's client
// interface, so it can be used anywhere a controller-runtime client is taken:
// a manager, reconciler.io/runtime, or code written for controller-runtime.
// Each call is the dies client's, whose result, a new object of the type it
// was given, is copied into the object the caller gave, as controller-runtime
// does:
//
//	var c client.WithWatch = crclient.New(fake.New(schemes.Default()))
//
// A manager of dies, [NewManager], has the dies client as its client and a
// dies cache, [Cache], as its cache, for controllers of dies; see
// manager.go. Any manager, of dies or of controller-runtime's own cache,
// has a dies client beside its client, of the same informers,
// [DiesClient]: see dies.go.
//
// Its objects are of any type the dies client has: Go types, mutable dies,
// unstructured objects and dies, and lists of any of them, such as a
// lists.List of immutable dies. An immutable die can't be written to, so it
// isn't a target. Its Scheme is the composite scheme's of mutable dies,
// what a die package's AddToScheme registers; GroupVersionKindFor finds an
// object of any category. Its subresources are the dies client's: of the
// object's type, such as status, and of bodies of other types, such as a
// Scale, an Eviction or a TokenRequest.
package crclient

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/schemes"
)

// Client is a dies client as a controller-runtime client: it sends each
// call by the dies client's untyped client, of unstructured objects, of the
// kind of the object it is given, which it converts, and converts the
// result to the object's type, by the client's scheme.
type Client struct {
	c client.Client
}

var _ crclient.WithWatch = (*Client)(nil)

// New returns a controller-runtime client of a dies client.
func New(c client.Retypeable) *Client { return &Client{c: c.Untyped()} }

// Untyped returns the dies client.
func (c *Client) Untyped() client.Client { return c.c }

// Scheme returns the composite scheme's scheme of mutable dies, as a die
// package's AddToScheme registers them, for code that takes one.
func (c *Client) Scheme() *runtime.Scheme { return c.c.Scheme().Scheme(schemes.DieMuts) }

func (c *Client) RESTMapper() apiutil.RESTMapper { return restMapperOf(c.c.RESTMapper()) }

// restMapperOf returns a REST mapper as controller-runtime takes one, with
// the methods of a context of [meta.RESTMapperWithContext] beside those of
// [meta.RESTMapper], which the dies client's has.
func restMapperOf(m meta.RESTMapper) apiutil.RESTMapper {
	if r, ok := m.(apiutil.RESTMapper); ok {
		return r
	}
	return restMapper{RESTMapper: m, RESTMapperWithContext: meta.ToRESTMapperWithContext(m)}
}

type restMapper struct {
	meta.RESTMapper
	meta.RESTMapperWithContext
}

// GroupVersionKindFor returns the kind of an object of any category, or of a
// type the scheme doesn't register, the object's own.
func (c *Client) GroupVersionKindFor(obj runtime.Object) (schema.GroupVersionKind, error) {
	return client.KindOf(c.c.Scheme(), obj)
}

func (c *Client) IsObjectNamespaced(ctx context.Context, obj runtime.Object) (bool, error) {
	gvk, err := c.GroupVersionKindFor(obj)
	if err != nil {
		return false, err
	}
	m, err := c.RESTMapper().RESTMappingWithContext(ctx, gvk.GroupKind(), gvk.Version)
	if err != nil {
		return false, err
	}
	return m.Scope.Name() == meta.RESTScopeNameNamespace, nil
}

// decode returns an unstructured object as a new value of like's type.
func (c *Client) decode(u *unstructured.Unstructured, like client.Object) (client.Object, error) {
	return client.FromUnstructured(c.c.Scheme(), u, like)
}

// decodeInto sets obj to an unstructured object, as obj's type.
func (c *Client) decodeInto(obj client.Object, u *unstructured.Unstructured) error {
	got, err := c.decode(u, obj)
	if err != nil {
		return err
	}
	return copyInto(obj, got)
}

// encode returns an object as an unstructured object of its kind, and the
// kind.
func (c *Client) encode(obj client.Object) (*unstructured.Unstructured, client.OfKind, error) {
	gvk, err := c.GroupVersionKindFor(obj)
	if err != nil {
		return nil, client.OfKind{}, err
	}
	u, err := client.ToUnstructured(c.c.Scheme(), obj, gvk)
	return u, client.OfKind(gvk), err
}

// kindOf returns the kind of an object, as an option of a call.
func (c *Client) kindOf(obj runtime.Object) (client.OfKind, error) {
	gvk, err := c.GroupVersionKindFor(obj)
	return client.OfKind(gvk), err
}

func (c *Client) Get(ctx context.Context, key crclient.ObjectKey, obj crclient.Object, opts ...crclient.GetOption) error {
	return c.get(ctx, key, obj, nil, opts...)
}

// get is Get, with options of the dies client's.
func (c *Client) get(ctx context.Context, key crclient.ObjectKey, obj crclient.Object, extra []client.GetOption, opts ...crclient.GetOption) error {
	if err := writable(obj); err != nil {
		return err
	}
	kind, err := c.kindOf(obj)
	if err != nil {
		return err
	}
	o := (&crclient.GetOptions{}).ApplyOptions(opts)
	u, err := c.c.Get(ctx, key, append([]client.GetOption{kind, rawGet(*o.AsGetOptions())}, extra...)...)
	if err != nil {
		return err
	}
	return c.decodeInto(obj, u)
}

func (c *Client) List(ctx context.Context, list crclient.ObjectList, opts ...crclient.ListOption) error {
	return c.list(ctx, list, nil, opts...)
}

// list is List, with options of the dies client's.
func (c *Client) list(ctx context.Context, list crclient.ObjectList, extra []client.ListOption, opts ...crclient.ListOption) error {
	proto, err := c.itemOf(list)
	if err != nil {
		return err
	}
	kind, err := c.kindOf(proto)
	if err != nil {
		return err
	}
	o := (&crclient.ListOptions{}).ApplyOptions(opts)
	got, err := c.c.List(ctx, append([]client.ListOption{kind, client.InNamespace(o.Namespace), rawList(*o.AsListOptions())}, extra...)...)
	if err != nil {
		return err
	}
	items := make([]runtime.Object, len(got.Items))
	for i, item := range got.Items {
		if items[i], err = c.decode(item, proto); err != nil {
			return err
		}
	}
	if err := meta.SetList(list, items); err != nil {
		return err
	}
	list.SetResourceVersion(got.ResourceVersion)
	list.SetContinue(got.Continue)
	list.SetRemainingItemCount(got.RemainingItemCount)
	return nil
}

func (c *Client) Watch(ctx context.Context, list crclient.ObjectList, opts ...crclient.ListOption) (watch.Interface, error) {
	proto, err := c.itemOf(list)
	if err != nil {
		return nil, err
	}
	kind, err := c.kindOf(proto)
	if err != nil {
		return nil, err
	}
	o := (&crclient.ListOptions{}).ApplyOptions(opts)
	w, err := c.c.Watch(ctx, kind, client.InNamespace(o.Namespace), rawList(*o.AsListOptions()))
	if err != nil {
		return nil, err
	}
	return newWatch(w, func(u *unstructured.Unstructured) (runtime.Object, error) { return c.decode(u, proto) }), nil
}

func (c *Client) Create(ctx context.Context, obj crclient.Object, opts ...crclient.CreateOption) error {
	if err := writable(obj); err != nil {
		return err
	}
	u, kind, err := c.encode(obj)
	if err != nil {
		return err
	}
	o := (&crclient.CreateOptions{}).ApplyOptions(opts)
	got, err := c.c.Create(ctx, u, kind, rawCreate(*o.AsCreateOptions()))
	if err != nil {
		return err
	}
	return c.decodeInto(obj, got)
}

func (c *Client) Update(ctx context.Context, obj crclient.Object, opts ...crclient.UpdateOption) error {
	if err := writable(obj); err != nil {
		return err
	}
	u, kind, err := c.encode(obj)
	if err != nil {
		return err
	}
	o := (&crclient.UpdateOptions{}).ApplyOptions(opts)
	got, err := c.c.Update(ctx, u, kind, rawUpdate(*o.AsUpdateOptions()))
	if err != nil {
		return err
	}
	return c.decodeInto(obj, got)
}

func (c *Client) Patch(ctx context.Context, obj crclient.Object, patch crclient.Patch, opts ...crclient.PatchOption) error {
	if err := writable(obj); err != nil {
		return err
	}
	kind, err := c.kindOf(obj)
	if err != nil {
		return err
	}
	p, err := patchOf(patch, obj)
	if err != nil {
		return err
	}
	o := (&crclient.PatchOptions{}).ApplyOptions(opts)
	got, err := c.c.Patch(ctx, client.KeyOf(obj), p, kind, rawPatch(*o.AsPatchOptions()))
	if err != nil {
		return err
	}
	return c.decodeInto(obj, got)
}

// Apply applies an apply configuration, and decodes the object applied into
// it, as controller-runtime does: a die's apply configuration then has it as
// a die, from its Applied.
func (c *Client) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...crclient.ApplyOption) error {
	o := (&crclient.ApplyOptions{}).ApplyOptions(opts)
	got, err := c.c.Apply(ctx, ac, rawPatch(*o.AsPatchOptions()))
	if err != nil {
		return err
	}
	return decodeApplied(ac, got)
}

func (c *Client) Delete(ctx context.Context, obj crclient.Object, opts ...crclient.DeleteOption) error {
	kind, err := c.kindOf(obj)
	if err != nil {
		return err
	}
	o := (&crclient.DeleteOptions{}).ApplyOptions(opts)
	return c.c.Delete(ctx, client.KeyOf(obj), kind, rawDelete(*o.AsDeleteOptions()))
}

func (c *Client) DeleteAllOf(ctx context.Context, obj crclient.Object, opts ...crclient.DeleteAllOfOption) error {
	kind, err := c.kindOf(obj)
	if err != nil {
		return err
	}
	o := (&crclient.DeleteAllOfOptions{}).ApplyOptions(opts)
	return c.c.DeleteAllOf(ctx, kind, client.InNamespace(o.Namespace), rawDeleteAllOf{
		list: *o.AsListOptions(),
		del:  *o.AsDeleteOptions(),
	})
}

func (c *Client) Status() crclient.SubResourceWriter { return c.SubResource("status") }

func (c *Client) SubResource(subresource string) crclient.SubResourceClient {
	sub := c.c.SubResource(subresource)
	return &subResourceClient{Client: c, sub: sub, bodies: sub.Bodies()}
}

// subResourceClient is a dies client's subresource clients: of the
// object's own type, such as status, and, for a subresource body of
// another type, such as a Scale, an Eviction or a TokenRequest, of bodies.
type subResourceClient struct {
	*Client
	sub    client.SubResourceClient
	bodies client.SubResourceBodyClient
}

func (s *subResourceClient) Get(ctx context.Context, obj crclient.Object, subResource crclient.Object, opts ...crclient.SubResourceGetOption) error {
	if err := writable(subResource); err != nil {
		return err
	}
	kind, err := s.kindOf(obj)
	if err != nil {
		return err
	}
	o := (&crclient.SubResourceGetOptions{}).ApplyOptions(opts)
	var got *unstructured.Unstructured
	if reflect.TypeOf(subResource) == reflect.TypeOf(obj) {
		got, err = s.sub.Get(ctx, client.KeyOf(obj), kind, rawGet(*o.AsGetOptions()))
	} else {
		got, err = s.bodies.Get(ctx, client.KeyOf(obj), kind, rawGet(*o.AsGetOptions()))
	}
	if err != nil {
		return err
	}
	return s.decodeInto(subResource, got)
}

// Create creates a subresource body, such as an Eviction, into which the
// response is decoded, unless it is a Status.
func (s *subResourceClient) Create(ctx context.Context, obj crclient.Object, subResource crclient.Object, opts ...crclient.SubResourceCreateOption) error {
	if err := writable(subResource); err != nil {
		return err
	}
	kind, err := s.kindOf(obj)
	if err != nil {
		return err
	}
	body, _, err := s.encode(subResource)
	if err != nil {
		return err
	}
	o := (&crclient.SubResourceCreateOptions{}).ApplyOptions(opts)
	got, err := s.bodies.Create(ctx, client.KeyOf(obj), body, kind, rawCreate(*o.AsCreateOptions()))
	if err != nil {
		return err
	}
	return s.response(subResource, got)
}

func (s *subResourceClient) Update(ctx context.Context, obj crclient.Object, opts ...crclient.SubResourceUpdateOption) error {
	o := (&crclient.SubResourceUpdateOptions{}).ApplyOptions(opts)
	if b := o.SubResourceBody; b != nil {
		if err := writable(b); err != nil {
			return err
		}
		kind, err := s.kindOf(obj)
		if err != nil {
			return err
		}
		body, _, err := s.encode(b)
		if err != nil {
			return err
		}
		got, err := s.bodies.Update(ctx, client.KeyOf(obj), body, kind, rawUpdate(*o.AsUpdateOptions()))
		if err != nil {
			return err
		}
		return s.response(b, got)
	}
	if err := writable(obj); err != nil {
		return err
	}
	u, kind, err := s.encode(obj)
	if err != nil {
		return err
	}
	got, err := s.sub.Update(ctx, u, kind, rawUpdate(*o.AsUpdateOptions()))
	if err != nil {
		return err
	}
	return s.decodeInto(obj, got)
}

func (s *subResourceClient) Patch(ctx context.Context, obj crclient.Object, patch crclient.Patch, opts ...crclient.SubResourcePatchOption) error {
	o := (&crclient.SubResourcePatchOptions{}).ApplyOptions(opts)
	kind, err := s.kindOf(obj)
	if err != nil {
		return err
	}
	if b := o.SubResourceBody; b != nil {
		if err := writable(b); err != nil {
			return err
		}
		p, err := patchOf(patch, b)
		if err != nil {
			return err
		}
		got, err := s.bodies.Patch(ctx, client.KeyOf(obj), p, kind, rawPatch(*o.AsPatchOptions()))
		if err != nil {
			return err
		}
		return s.response(b, got)
	}
	if err := writable(obj); err != nil {
		return err
	}
	p, err := patchOf(patch, obj)
	if err != nil {
		return err
	}
	got, err := s.sub.Patch(ctx, client.KeyOf(obj), p, kind, rawPatch(*o.AsPatchOptions()))
	if err != nil {
		return err
	}
	return s.decodeInto(obj, got)
}

// Apply applies to a subresource: of its object's type, or a body of
// another type, the apply configuration identifying the object.
func (s *subResourceClient) Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...crclient.SubResourceApplyOption) error {
	o := (&crclient.SubResourceApplyOptions{}).ApplyOpts(opts)
	if body := o.SubResourceBody; body != nil {
		key, kind, err := identityOf(ac)
		if err != nil {
			return err
		}
		got, err := s.bodies.Apply(ctx, key, body, kind, rawPatch(*o.AsPatchOptions()))
		if err != nil {
			return err
		}
		return decodeApplied(body, got)
	}
	got, err := s.sub.Apply(ctx, ac, rawPatch(*o.AsPatchOptions()))
	if err != nil {
		return err
	}
	return decodeApplied(ac, got)
}

// response sets a subresource body given to its response, unless it is a
// Status, as an eviction's is.
func (s *subResourceClient) response(dst crclient.Object, got *unstructured.Unstructured) error {
	if client.IsStatus(got) {
		if _, unstructuredBody := dst.(*unstructured.Unstructured); !unstructuredBody {
			return nil
		}
	}
	return s.decodeInto(dst, got)
}

// identityOf returns the key and kind of the object an apply configuration
// is of.
func identityOf(ac runtime.ApplyConfiguration) (client.ObjectKey, client.OfKind, error) {
	data, err := json.Marshal(ac)
	if err != nil {
		return client.ObjectKey{}, client.OfKind{}, err
	}
	var id struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(data, &id); err != nil {
		return client.ObjectKey{}, client.OfKind{}, err
	}
	return client.ObjectKey{Namespace: id.Metadata.Namespace, Name: id.Metadata.Name},
		client.OfKind(schema.FromAPIVersionAndKind(id.APIVersion, id.Kind)), nil
}

// writable returns an error for an object that can't be written to: an
// immutable die.
func writable(obj runtime.Object) error {
	if _, ok := obj.(die.ImmutableDie); ok {
		return fmt.Errorf("crclient: %T can't be written to, as a controller-runtime client writes to what it is given: %w", obj, die.ErrImmutable)
	}
	return nil
}

// copyInto sets the object a caller gave to the dies client's result, a new
// object of the same type, which nothing else holds.
func copyInto(dst, src runtime.Object) error {
	dv, sv := reflect.ValueOf(dst), reflect.ValueOf(src)
	if dv.Type() != sv.Type() || dv.Kind() != reflect.Pointer {
		return fmt.Errorf("crclient: the result is a %T, not a %T", src, dst)
	}
	dv.Elem().Set(sv.Elem())
	return nil
}

// decodeApplied decodes an apply's result into the apply configuration, as
// controller-runtime does; a die's apply configuration has it already, as
// the server returned it.
func decodeApplied(ac runtime.ApplyConfiguration, got *unstructured.Unstructured) error {
	if _, ok := ac.(interface{ Source() die.Die }); ok {
		return nil
	}
	data, err := json.Marshal(got)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, ac)
}

// itemOf returns an object of the type of a list's items, with the kind of
// the list's items if its type has none, for the dies client to list.
func (c *Client) itemOf(list crclient.ObjectList) (client.Object, error) {
	if ul, ok := list.(*unstructured.UnstructuredList); ok {
		u := &unstructured.Unstructured{}
		u.SetGroupVersionKind(itemKind(ul.GroupVersionKind()))
		return u, nil
	}
	v := reflect.ValueOf(list)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("crclient: %T is not a list", list)
	}
	items := v.Elem().FieldByName("Items")
	if !items.IsValid() || items.Kind() != reflect.Slice {
		return nil, fmt.Errorf("crclient: %T has no items", list)
	}
	t := items.Type().Elem()
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	proto, ok := reflect.New(t).Interface().(client.Object)
	if !ok {
		return nil, fmt.Errorf("crclient: the items of %T are not objects", list)
	}
	// an unstructured die's type has no kind, so it's the list's
	if _, ok := proto.(runtime.Unstructured); ok {
		gvk, err := c.GroupVersionKindFor(list)
		if err != nil {
			return nil, err
		}
		if d, ok := proto.(die.ImmutableDie); ok {
			m := base.MutableOf(d)
			m.(runtime.Object).GetObjectKind().SetGroupVersionKind(itemKind(gvk))
			proto = base.ImmutableOf(m).(client.Object)
		} else {
			proto.GetObjectKind().SetGroupVersionKind(itemKind(gvk))
		}
	}
	return proto, nil
}

func itemKind(list schema.GroupVersionKind) schema.GroupVersionKind {
	return list.GroupVersion().WithKind(strings.TrimSuffix(list.Kind, "List"))
}

// watcher is a dies client's watch as a watch.Interface.
type watcher struct {
	w      client.Watcher[*unstructured.Unstructured]
	result chan watch.Event
	once   sync.Once
	done   chan struct{}
}

func newWatch(w client.Watcher[*unstructured.Unstructured], decode func(*unstructured.Unstructured) (runtime.Object, error)) watch.Interface {
	out := &watcher{w: w, result: make(chan watch.Event), done: make(chan struct{})}
	go func() {
		defer close(out.result)
		for e := range w.ResultChan() {
			err := e.Err
			var obj runtime.Object
			if err == nil && e.Object != nil {
				obj, err = decode(e.Object)
			}
			ev := watch.Event{Type: e.Type, Object: obj}
			if err != nil {
				status := apierrors.NewInternalError(err).Status()
				if s, ok := err.(apierrors.APIStatus); ok {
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

func (w *watcher) ResultChan() <-chan watch.Event { return w.result }

func (w *watcher) Stop() {
	w.once.Do(func() {
		close(w.done)
		w.w.Stop()
	})
}

// Intent is the dies client's [client.Intent] as a controller-runtime
// patch: a JSON merge patch of the intent of the die it is sent with, of
// the subresource of a subresource client, unless scopes say otherwise.
func Intent(scopes ...die.Scope) crclient.Patch { return intent{scopes} }

// intent is a die's intent patch, of the die it is sent with.
type intent struct{ scopes []die.Scope }

func (intent) Type() types.PatchType { return types.MergePatchType }
func (p intent) Data(obj crclient.Object) ([]byte, error) {
	d, ok := obj.(die.Die)
	if !ok {
		return nil, fmt.Errorf("crclient: an intent patch of %T, which isn't a die", obj)
	}
	return client.Intent(d, p.scopes...).Data()
}

// patchOf returns a controller-runtime patch, of an object, as a dies
// client patch: an intent patch as the dies client's, which a subresource
// client scopes to its subresource; another as its data.
func patchOf(p crclient.Patch, obj crclient.Object) (client.Patch, error) {
	if i, ok := p.(intent); ok {
		d, ok := obj.(die.Die)
		if !ok {
			return nil, fmt.Errorf("crclient: an intent patch of %T, which isn't a die", obj)
		}
		return client.Intent(d, i.scopes...), nil
	}
	data, err := p.Data(obj)
	if err != nil {
		return nil, err
	}
	return client.RawPatch(p.Type(), data), nil
}

// The options of controller-runtime, as the dies client's: each sets the
// API's options of a request to those controller-runtime's make.

type rawGet metav1.GetOptions

func (o rawGet) ApplyToGet(opts *client.GetOptions) { opts.GetOptions = metav1.GetOptions(o) }

type rawList metav1.ListOptions

func (o rawList) ApplyToList(opts *client.ListOptions) { opts.ListOptions = metav1.ListOptions(o) }

type rawCreate metav1.CreateOptions

func (o rawCreate) ApplyToCreate(opts *client.CreateOptions) {
	opts.CreateOptions = metav1.CreateOptions(o)
}

type rawUpdate metav1.UpdateOptions

func (o rawUpdate) ApplyToUpdate(opts *client.UpdateOptions) {
	opts.UpdateOptions = metav1.UpdateOptions(o)
}

type rawPatch metav1.PatchOptions

func (o rawPatch) ApplyToPatch(opts *client.PatchOptions) { opts.PatchOptions = metav1.PatchOptions(o) }

type rawDelete metav1.DeleteOptions

func (o rawDelete) ApplyToDelete(opts *client.DeleteOptions) {
	opts.DeleteOptions = metav1.DeleteOptions(o)
}

type rawDeleteAllOf struct {
	list metav1.ListOptions
	del  metav1.DeleteOptions
}

func (o rawDeleteAllOf) ApplyToDeleteAllOf(opts *client.DeleteAllOfOptions) {
	opts.ListOptions.ListOptions, opts.DeleteOptions = o.list, o.del
}
