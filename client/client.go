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

// Package client is a Kubernetes client in the spirit of controller-runtime's,
// for dies as well as Go types and unstructured objects. Unlike
// controller-runtime's, it never writes to the object it is given: it returns
// the object the server returned, as a new value of the same type. An
// immutable die in is an immutable die out, a mutable die a mutable die, a
// Go type the Go type.
//
// A [TypedClient] is a client of one type, and of one kind, which [For]
// finds in the scheme:
//
//	pods := client.For[*diecorev1.PodDie](c)
//	deployments := client.For[*appsv1.Deployment](pods)
//
// [ForKind] makes one of a kind given, for a type the scheme doesn't
// register, such as an unstructured object, an unstructured die or a duck
// type, and [OfKind] sends any one call to another kind:
//
//	widgets := client.ForKind[*unstructured.Unstructured](c, widgetGVK)
//
// Each argument is what the call uses, and all of it: an object to read or
// delete is named by its key, an object to write is the whole body, a patch
// carries its own data:
//
//	pod, err := pods.Get(ctx, client.ObjectKey{Namespace: "default", Name: "web"})
//	pod, err = pods.Patch(ctx, client.KeyOf(pod), client.Intent(pod))
//	list, err := pods.List(ctx, client.InNamespace("default")) // *lists.List[*diecorev1.PodDie], which is *diecorev1.PodListDie
//
// A [Client] is the untyped client a typed one is a view of: a client of
// unstructured objects, of any kind, which an implementation sends:
// reconciler.io/dies/client/v2/dynamic sends them by client-go's dynamic
// client. The typed clients convert their objects to and from unstructured
// objects, by the scheme.
//
//	c := dynamic.New(dyn, mapper, schemes.Default())
//
// reconciler.io/dies/client/v2/cache caches what informers inform of,
// of any client, and serves reads of it; [Uncached] reads from the server.
// reconciler.io/dies/client/v2/stream streams pods' logs, exec, attach
// and port forwarding, and proxies; [DiscoveryOf] discovers; [WithHooks]
// observes requests, for metrics or tracing. Patches are of a die's
// [Intent], of the difference of two objects, [MergeFrom],
// [StrategicMergeFrom] and [JSONPatchFrom], of operations, [JSONPatch], or
// raw, [RawPatch]; [OptimisticLock] makes them conditional. Finalizers are
// added and removed by patches that test only what they change,
// [AddFinalizer] and [RemoveFinalizer]; owner references are made of the
// scheme's kinds, [OwnerReferenceOf] and [ControllerReferenceOf], set on a
// copy, [WithOwnerReference], and looked up, [ControllerOf] and [OwnersOf].
package client

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"

	"reconciler.io/dies/v2/die/lists"
	"reconciler.io/dies/v2/die/schemes"
)

// Object is a Kubernetes object: a Go type, an object die, immutable or
// mutable, or an unstructured object.
type Object interface {
	runtime.Object
	metav1.Object
}

// Client is the untyped client: a client of unstructured objects of any
// kind, which an implementation, such as reconciler.io/dies/client/v2/dynamic,
// sends. A request's kind is given by [OfKind], or, for Create and Update,
// is the object's own; a request of neither is an error. [For] and
// [ForKind] make typed clients of it.
type Client = TypedClient[*unstructured.Unstructured]

// TypedClient is a client of objects of type O, of a kind, its Kind, which
// any call may override with [OfKind]. The kind's resource, and whether it
// is namespaced, are the client's REST mapper's.
//
// The methods never change what they're given: they return what the server
// returned, as a new O, or a list of new Os. On error, they return the zero
// O.
type TypedClient[O Object] interface {
	// Get returns the object of a key: its namespace, or none of a
	// cluster-scoped kind, and its name.
	Get(ctx context.Context, key ObjectKey, opts ...GetOption) (O, error)
	// List returns the objects, in the namespace [InNamespace] gives or all
	// namespaces, as a list of Os: for *diecorev1.PodDie, a
	// *lists.List[*diecorev1.PodDie], which diecorev1.PodListDie names.
	List(ctx context.Context, opts ...ListOption) (*lists.List[O], error)
	// Watch watches the objects, in the namespace [InNamespace] gives or all
	// namespaces.
	Watch(ctx context.Context, opts ...ListOption) (Watcher[O], error)
	// Create creates obj, the whole of it the request's body, of the
	// request's kind: its namespace, its name, or its generateName for the
	// server to generate one, and all of its value, a die's whole value, not
	// only its intent.
	Create(ctx context.Context, obj O, opts ...CreateOption) (O, error)
	// Update replaces the object with obj, the whole of it the request's
	// body, of the request's kind: its resourceVersion, if it has one, must
	// be the object's, which the server checks.
	Update(ctx context.Context, obj O, opts ...UpdateOption) (O, error)
	// Patch patches the object of a key with a patch, such as an [Intent]
	// patch of a die, or a [RawPatch].
	Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (O, error)
	// Apply applies an apply configuration by server-side apply, with the
	// field owner given by [FieldOwner], and returns the object as applied,
	// as a new O, of the mold of the die the configuration is of, if it is
	// an O. The configuration is any, such as a die's intent, from its
	// DieReleaseApplyConfiguration or die.ReleaseApplyConfiguration. Its
	// kind, namespace and name are of the object it applies, and its kind
	// must be the request's.
	Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...PatchOption) (O, error)
	// Delete deletes the object of a key. [Preconditions] or
	// [PreconditionsOf] make it conditional on its uid or resourceVersion.
	Delete(ctx context.Context, key ObjectKey, opts ...DeleteOption) error
	// DeleteAllOf deletes the objects, in the namespace [InNamespace] gives
	// or all namespaces.
	DeleteAllOf(ctx context.Context, opts ...DeleteAllOfOption) error
	// SubResource returns a client of a subresource of the objects, such as
	// "status", whose requests and responses are Os, or, by its Bodies, such
	// as "scale", of another type.
	SubResource(subresource string) TypedSubResourceClient[O]

	// Kind is the client's kind, of its requests unless [OfKind] overrides
	// it, or empty for the untyped client.
	Kind() schema.GroupVersionKind
	// Untyped returns the untyped client this client is a view of, for
	// [For] and [ForKind] to make a client of another type.
	Untyped() Client
	// Scheme is the scheme the client finds kinds in, and converts objects
	// by.
	Scheme() *schemes.Composite
	// RESTMapper maps kinds to resources.
	RESTMapper() meta.RESTMapper
}

// TypedSubResourceClient is a client of a subresource, such as "status", of
// objects of type O, whose requests and responses are Os; or, by its Bodies,
// a subresource such as "scale", whose requests and responses are objects
// of another type. Its kind is its object client's.
type TypedSubResourceClient[O Object] interface {
	// Get returns the subresource of the object of a key, as an O.
	Get(ctx context.Context, key ObjectKey, opts ...GetOption) (O, error)
	// Update replaces the subresource with obj's, and returns the object as
	// updated. Of the body, all of obj's value, the server keeps what the
	// subresource serves, such as the status; its resourceVersion, if it has
	// one, must be the object's.
	Update(ctx context.Context, obj O, opts ...UpdateOption) (O, error)
	// Patch patches the subresource of the object of a key. An [Intent]
	// patch without scopes sends only the intent for the subresource.
	Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (O, error)
	// Apply applies an apply configuration to the subresource. A die's
	// configuration for a subresource is released with its scope:
	// die.ReleaseApplyConfiguration(d, die.Subresource("status")).
	Apply(ctx context.Context, ac runtime.ApplyConfiguration, opts ...PatchOption) (O, error)
	// Bodies returns the client of the subresource whose requests and
	// responses are objects of another type than the object's, such as a
	// Scale, of the object's kind. [SubResourceFor] types them.
	Bodies() SubResourceBodyClient
}

// SubResourceClient is the untyped client of a subresource.
type SubResourceClient = TypedSubResourceClient[*unstructured.Unstructured]

// SubResourceBodyClient is a client of a subresource whose requests and
// responses are unstructured objects of another kind than the object's: a
// subresource client's Bodies, such as "scale" (an autoscaling/v1 Scale),
// "eviction" (a policy/v1 Eviction) or "token" (an authentication/v1
// TokenRequest). A response may be a Status, as an eviction's is.
// [SubResourceFor] types the bodies.
//
// The object is named by its key, of its kind, which is the subresource
// client's, unless [OfKind] overrides it. A body is the whole of a request's
// body, of its own kind, with the key's name and namespace if it has none.
type SubResourceBodyClient interface {
	// Get returns the subresource of the object, such as its Scale.
	Get(ctx context.Context, key ObjectKey, opts ...GetOption) (*unstructured.Unstructured, error)
	// Create creates a subresource of the object, such as an Eviction.
	Create(ctx context.Context, key ObjectKey, body *unstructured.Unstructured, opts ...CreateOption) (*unstructured.Unstructured, error)
	// Update replaces the subresource of the object, such as its Scale; the
	// body's resourceVersion, if it has one, must be the object's.
	Update(ctx context.Context, key ObjectKey, body *unstructured.Unstructured, opts ...UpdateOption) (*unstructured.Unstructured, error)
	// Patch patches the subresource with a patch, such as an [Intent] patch
	// of a die of the body.
	Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (*unstructured.Unstructured, error)
	// Apply applies an apply configuration of the body to the subresource.
	Apply(ctx context.Context, key ObjectKey, ac runtime.ApplyConfiguration, opts ...PatchOption) (*unstructured.Unstructured, error)
	// Scheme is the scheme [SubResourceFor] converts bodies by.
	Scheme() *schemes.Composite
}

// TypedSubResourceBodyClient is a client of a subresource whose requests and
// responses are objects of type B:
//
//	scale := client.SubResourceFor[*dieautoscalingv1.ScaleDie](deployments.SubResource("scale"))
//	s, err := scale.Get(ctx, client.KeyOf(d))
//	s, err = scale.Update(ctx, client.KeyOf(d), s.DieStamp(func(m *dieautoscalingv1.ScaleDieMut) { ... }))
//
// A body's kind is the kind the scheme registers B as, or else its own. A
// response of another kind, such as the Status an eviction responds with,
// is the zero B. Each method is the untyped [SubResourceBodyClient]'s.
type TypedSubResourceBodyClient[B Object] interface {
	Get(ctx context.Context, key ObjectKey, opts ...GetOption) (B, error)
	Create(ctx context.Context, key ObjectKey, body B, opts ...CreateOption) (B, error)
	Update(ctx context.Context, key ObjectKey, body B, opts ...UpdateOption) (B, error)
	Patch(ctx context.Context, key ObjectKey, patch Patch, opts ...PatchOption) (B, error)
	Apply(ctx context.Context, key ObjectKey, ac runtime.ApplyConfiguration, opts ...PatchOption) (B, error)
}

// Bodied is a subresource client of bodies of other types: any
// [TypedSubResourceClient].
type Bodied interface {
	Bodies() SubResourceBodyClient
}

// SubResourceFor returns a client of a subresource whose requests and
// responses are objects of type B, of a subresource client of any type:
//
//	evictions := client.SubResourceFor[*diepolicyv1.EvictionDie](pods.SubResource("eviction"))
func SubResourceFor[B Object](s Bodied) TypedSubResourceBodyClient[B] {
	return &typedBody[B]{c: s.Bodies()}
}

// Watcher is a watch of objects of type O.
type Watcher[O Object] interface {
	// Stop stops the watch, and closes the channel of its results.
	Stop()
	// ResultChan returns the events the watch sees.
	ResultChan() <-chan Event[O]
}

// Event is a change to an object a watch sees.
type Event[O Object] struct {
	Type watch.EventType
	// Object is the object as of the event, or the zero O for an Error
	// event.
	Object O
	// Err is the error of an Error event, or of an object that didn't
	// decode.
	Err error
}

// Retypeable is a client that [For] makes a typed client of: any
// [TypedClient].
type Retypeable interface {
	Untyped() Client
}

// For returns a client of objects of type O, of the kind the scheme
// registers O as, of any client, typed or not:
//
//	pods := client.For[*diecorev1.PodDie](c)
//	podMuts := client.For[*diecorev1.PodDieMut](pods)
//
// It panics if the scheme doesn't register O, or registers it as more than
// one kind: [ForKind] makes a client of a type the scheme doesn't register,
// and [ForE] returns the error instead.
//
// A typed client is a view of the untyped one, which sends its requests, so
// typed clients of the same client share it, and any [Client], such as one
// that wraps another, can be retyped.
func For[O Object](c Retypeable) TypedClient[O] {
	tc, err := ForE[O](c)
	if err != nil {
		panic(err)
	}
	return tc
}

// ForE is [For], returning an error rather than panicking.
func ForE[O Object](c Retypeable) (TypedClient[O], error) {
	u := c.Untyped()
	var zero O
	like := orZero(zero)
	if _, ok := any(like).(runtime.Unstructured); ok {
		return nil, fmt.Errorf("client: %T says its own kind: make its client with client.ForKind", zero)
	}
	gvks, _, err := u.Scheme().ObjectKinds(like)
	if err != nil {
		return nil, fmt.Errorf("client: %T isn't registered with the scheme: register it, or make its client with client.ForKind: %w", zero, err)
	}
	if len(gvks) != 1 {
		return nil, fmt.Errorf("client: %T is registered as %d kinds, %v: make its client of one with client.ForKind", zero, len(gvks), gvks)
	}
	return &typed[O]{c: u, gvk: gvks[0], like: like}, nil
}

// ForKind returns a client of objects of type O, of a kind, of any client,
// typed or not, for a type the scheme doesn't register: an unstructured
// object, an unstructured die, a duck type, or a type of any kind:
//
//	widgets := client.ForKind[*unstructured.Unstructured](c, widgetGVK)
//	widgetDies := client.ForKind(c, widgetGVK, client.WithPrototype(diewidget.WidgetBlank))
//
// Its results are new values of O's type, or of a prototype's, which
// [WithPrototype] gives, as an unstructured die's are of its mold. It panics
// if the kind is incomplete; [ForKindE] returns the error instead.
func ForKind[O Object](c Retypeable, gvk schema.GroupVersionKind, opts ...ForOption[O]) TypedClient[O] {
	tc, err := ForKindE(c, gvk, opts...)
	if err != nil {
		panic(err)
	}
	return tc
}

// ForKindE is [ForKind], returning an error rather than panicking.
func ForKindE[O Object](c Retypeable, gvk schema.GroupVersionKind, opts ...ForOption[O]) (TypedClient[O], error) {
	if gvk.Version == "" || gvk.Kind == "" {
		return nil, fmt.Errorf("client: a client's kind needs a version and kind, not %q", gvk)
	}
	var zero O
	t := &typed[O]{c: c.Untyped(), gvk: gvk, like: orZero(zero)}
	for _, opt := range opts {
		opt(t)
	}
	return t, nil
}

// ForOption configures a client [ForKind] makes.
type ForOption[O Object] func(*typed[O])

// WithPrototype makes a client's results new values of a prototype's type,
// and of an unstructured die's mold, as [ForKind] would of a zero value. The
// prototype is otherwise unused.
func WithPrototype[O Object](proto O) ForOption[O] {
	return func(t *typed[O]) { t.like = proto }
}
