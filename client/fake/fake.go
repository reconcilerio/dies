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

// Package fake is a [client.Client] for tests, of objects held in memory:
// the dynamic client, sending its requests to client-go's fake dynamic
// client, whose objects are held by a tracker that keeps them as the API
// server does: managed fields and resource versions, so that a server-side
// apply merges, and conflicts, as it would; uids, of a counter, creation
// timestamps and generations; names generated of a counter; finalizers, which hold a deleted object
// with a deletion timestamp until they're removed; and garbage collection
// of the objects an object owns.
//
//	c := fake.New(schemes.Default(), fake.WithObjects(existing))
//	pods := client.For[*diecorev1.PodDie](c)
//	pod, err := pods.Apply(ctx, die.MustReleaseApplyConfiguration(pod), client.FieldOwner("test"))
//
// A kind's names, scope and subresources are its resource's, as its die
// package registers them with the composite scheme (see [schemes.Resource]),
// so irregular plurals, cluster-scoped kinds and status subresources need no
// declaring. A kind with a status subresource is written as the API server
// writes it: a write of the main resource keeps the status held, a write of
// the status keeps all but the status, and a new object has none. A
// subresource the kind doesn't serve isn't found.
//
// A kind with dies is validated by them, as die.ValidateCreate or
// die.ValidateUpdate do, by its markers and its dies' own DieValidate, as the
// API server and its admission webhooks would, in part, unless
// [WithoutValidation]; and defaulted by them, as die.Default does, only
// [WithDefaulting], as a die's defaults are only an approximation of the
// server's. Either may be switched for each kind. A
// kind's fields merge by its schema: a built-in kind's by Kubernetes', and
// any other kind with a Go type by its dies' descriptors, so its list maps
// merge by their keys; a kind without one merges atomically.
//
// It serves the subresources its kinds' resources do, of these: status,
// approval, finalize and ephemeralcontainers, of the object's own type, each
// writing only its fields, which a write of the main resource keeps; scale,
// of a Scale of the object's replicas; and a pod's eviction and binding,
// and a service account's token. A client sends those of other types with
// client.SubResourceFor.
//
// It serves requests as the API server does, as the suite of
// reconciler.io/dies/client/v2/clienttest checks against both:
//
//   - dry runs hold nothing; unknown fields are dropped, with a warning, or
//     refused, as a request's field validation says, and warnings are logged
//     by the logger of the request's context, and kept, see [Client.Warnings]
//   - patches merge by their type: a strategic merge patch by the kind's Go
//     type, unsupported of a custom resource; optimistic locks conflict
//   - lists select by label and field selectors, of the fields each kind is
//     selected by, refusing others, and page by a limit and continue token
//   - watches from no resource version start with each object; from a
//     resource version, replay what happened since, or are expired, if it is
//     older than the history kept; and stream lists, ending their initial
//     events with a bookmark, which informers' reflectors use
//   - a custom resource definition written or seeded serves its kinds: its
//     objects are held once, of its stored version, and served of each, by
//     its None conversion, or a webhook's, by the converter given
//     [WithConversion]; pruned, defaulted and validated by their schema, by
//     the API server's own validators, CEL rules, transition rules and the
//     formats it supports included; merged by it, their metadata by
//     ObjectMeta's; selected by its selectable fields; and once deleted, its
//     kinds aren't served, and their objects are gone
//   - a kind given a conversion, [WithConversion], is held once, of its
//     storage version, and served of each version: a write is of the version
//     requested, and the field manager merges managers' fields of different
//     versions, as the API server's does
//   - discovery, client.DiscoveryOf, is of the kinds served as of each
//     request
//
// A test reacts to the requests the fake is sent by kind: [Client.InduceFailure]
// fails those it matches, by verb, namespace, name, subresource and count;
// [React] responds to them, or observes them, as objects of a type;
// [Client.InterruptWatches] drops watches, which [Client.OpenWatches]
// counts; and [Client.ActionsOf] returns the requests of a kind. Client-go's
// reactors on Dynamic react to requests by resource. Streams, of
// reconciler.io/dies/client/v2/stream, are served by handlers:
// [Client.ReactLogs], [Client.ReactExec], [Client.ReactPortForward] and
// [Client.ReactProxy].
//
// It is a fake, not an API server. It doesn't serve other subresources,
// such as a pod's resize: add a reactor for them. An eviction doesn't check
// disruption budgets. Garbage collection is synchronous, as part of the
// delete. A built-in kind's versions are held apart, as the fake has no
// conversions of them, unless given one, [WithConversion]: Kubernetes' own
// are internal to the API server. A conversion webhook isn't called, but a
// converter given in its place may be one's handler, [WebhookConverter].
// Admission webhooks aren't called: a kind's dies validate its objects in
// part, and default them if asked. A kind whose resource isn't registered, nor declared [WithKind],
// is scoped as client-go's test REST mapper scopes it, which knows the
// built-in cluster-scoped kinds, and its subresources are written as the
// whole object.
package fake

import (
	"maps"
	"strings"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/meta/testrestmapper"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/apimachinery/pkg/util/managedfields"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/applyconfigurations"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
	"k8s.io/utils/clock"
	"sigs.k8s.io/structured-merge-diff/v7/typed"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/v2/die/schemes"
)

// Client is a fake client: a [client.Client], with the fake dynamic client it
// sends requests by and the tracker that holds its objects, for tests that
// look further.
type Client struct {
	client.Client
	// Dynamic is the fake dynamic client the requests are sent to: its
	// reactors fail or intercept requests, and its actions are the requests
	// it was sent.
	Dynamic *dynamicfake.FakeDynamicClient
	// Tracker holds the objects, as unstructured objects.
	Tracker clienttesting.ObjectTracker

	watches  *watchRegistry
	warnings *warningLog
	streams  *streamHandlers
	tracker  *managedTracker
}

// Warnings returns the warnings of the fake's responses, as a real server
// would send them, such as of the unknown fields of a write; the client
// logs them by the logger of each request's context.
func (c *Client) Warnings() []string {
	c.warnings.mu.Lock()
	defer c.warnings.mu.Unlock()
	return append([]string(nil), c.warnings.list...)
}

// Option configures a fake client.
type Option func(*config)

type config struct {
	objects     []client.Object
	declared    map[schema.GroupVersionKind]schemes.Resource
	mapper      meta.RESTMapper
	clock       clock.PassiveClock
	defaulting  kindSwitch
	validation  kindSwitch
	conversions map[schema.GroupKind]conversion
}

// WithObjects seeds the client with objects of any type: dies, Go types or
// unstructured objects. Each is held as it is, without managed fields, and
// without being defaulted or validated, with a resource version, uid,
// creation timestamp and generation if it has none. A seed of a kind the
// scheme doesn't register, nor declared [WithKind], says its own kind, which
// the client then serves: namespaced if the seed has a namespace, by the
// names guessed from its kind, its subresources writing the whole object.
func WithObjects(objs ...client.Object) Option {
	return func(c *config) { c.objects = append(c.objects, objs...) }
}

// WithKind declares a kind and how it is served, its names, scope and
// subresources, its names guessed from its kind if r has none, for a kind
// the scheme doesn't register, such as a custom resource held by
// unstructured dies, or one whose die package doesn't register its
// resource, or to serve it otherwise. A die package's kinds need no
// declaring: their resources are the composite scheme's.
func WithKind(gvk schema.GroupVersionKind, r schemes.Resource) Option {
	return func(c *config) { c.declared[gvk] = r }
}

// WithRESTMapper maps kinds to resources by mapper, rather than by the
// scheme's kinds and those declared [WithKind].
func WithRESTMapper(mapper meta.RESTMapper) Option {
	return func(c *config) { c.mapper = mapper }
}

// WithClock sets the clock of creation and deletion timestamps, such as a
// testing clock, so that a test can expect them, as it can the uids and
// generated names, which are of counters.
func WithClock(c clock.PassiveClock) Option {
	return func(cfg *config) { cfg.clock = c }
}

// WithDefaulting defaults the objects written of kinds, or of every kind
// if none are given, as their dies would: by the defaults of their markers
// and their dies' DieDefault. They aren't by default: the API server's
// defaults, and its admission webhooks', are its own, and a die's are an
// approximation of them, which a test would otherwise take for the server's.
// A custom resource is defaulted by its schema regardless, as the API server
// does. A later option of a kind overrides an earlier one.
func WithDefaulting(kinds ...schema.GroupVersionKind) Option {
	return func(c *config) { c.defaulting.set(true, kinds) }
}

// WithoutDefaulting doesn't default the objects written of kinds, or of any
// kind if none are given, as their dies would: see [WithDefaulting].
func WithoutDefaulting(kinds ...schema.GroupVersionKind) Option {
	return func(c *config) { c.defaulting.set(false, kinds) }
}

// WithValidation validates the objects written of kinds, or of every kind if
// none are given, as their dies would: by their markers, ratcheting an
// update, and their dies' DieValidate. They are by default, knowing the
// checks are incomplete: the API server's hand-written validation, and its
// admission webhooks', are its own, of which a die's checks are only part.
// A custom resource is validated by its schema regardless, as the API
// server does. A later option of a kind overrides an earlier one.
func WithValidation(kinds ...schema.GroupVersionKind) Option {
	return func(c *config) { c.validation.set(true, kinds) }
}

// WithoutValidation doesn't validate the objects written of kinds, or of
// any kind if none are given, as their dies would, such as for a test of
// what a kind's admission webhook, absent from a cluster, would otherwise
// refuse: see [WithValidation].
func WithoutValidation(kinds ...schema.GroupVersionKind) Option {
	return func(c *config) { c.validation.set(false, kinds) }
}

// kindSwitch is a switch of kinds: on or off for each kind, and for those
// not named.
type kindSwitch struct {
	all   bool
	kinds map[schema.GroupVersionKind]bool
}

// set switches kinds on or off, or every kind, if none are given, which
// forgets the kinds switched before.
func (s *kindSwitch) set(on bool, kinds []schema.GroupVersionKind) {
	if len(kinds) == 0 {
		s.all, s.kinds = on, nil
		return
	}
	if s.kinds == nil {
		s.kinds = map[schema.GroupVersionKind]bool{}
	}
	for _, k := range kinds {
		s.kinds[k] = on
	}
}

// on reports whether a kind is switched on.
func (s kindSwitch) on(gvk schema.GroupVersionKind) bool {
	if on, ok := s.kinds[gvk]; ok {
		return on
	}
	return s.all
}

// New returns a fake client of the kinds of scheme, and any declared
// [WithKind]. It panics if an option is invalid, such as an object of a kind
// it doesn't know, as a test can't proceed without it.
func New(scheme *schemes.Composite, opts ...Option) *Client {
	c, err := NewE(scheme, opts...)
	if err != nil {
		panic(err)
	}
	return c
}

// NewE is [New], returning an error rather than panicking.
func NewE(scheme *schemes.Composite, opts ...Option) (*Client, error) {
	cfg := &config{declared: map[schema.GroupVersionKind]schemes.Resource{}, clock: clock.RealClock{}, validation: kindSwitch{all: true}}
	for _, opt := range opts {
		opt(cfg)
	}

	// every kind of each category, and each declared, is held as an
	// unstructured object, as the fake dynamic client returns them; the Go
	// types find the built-in kinds' schemas, for the field manager
	types := scheme.Scheme(schemes.Types)
	held := runtime.NewScheme()
	hold := func(gvk schema.GroupVersionKind) {
		if held.Recognizes(gvk) {
			return
		}
		if strings.HasSuffix(gvk.Kind, "List") {
			held.AddKnownTypeWithName(gvk, &unstructured.UnstructuredList{})
			return
		}
		held.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})
	}
	for _, c := range []schemes.Category{schemes.Types, schemes.Dies, schemes.DieMuts} {
		for gvk := range scheme.Scheme(c).AllKnownTypes() {
			hold(gvk)
		}
	}
	for gvk := range cfg.declared {
		hold(gvk)
		hold(gvk.GroupVersion().WithKind(gvk.Kind + "List"))
	}

	// a seed of a kind the scheme doesn't register, nor declared, says its
	// own kind, which is mapped as it is held: namespaced if it has a
	// namespace, by the names guessed from its kind
	seeds := make([]*unstructured.Unstructured, 0, len(cfg.objects))
	learned := map[schema.GroupVersionKind]schemes.Resource{}
	for _, obj := range cfg.objects {
		u, err := client.ToUnstructured(scheme, obj, schema.GroupVersionKind{})
		if err != nil {
			return nil, err
		}
		seeds = append(seeds, u)
		gvk := u.GroupVersionKind()
		if _, declared := cfg.declared[gvk]; !declared && !scheme.Recognizes(gvk) {
			learned[gvk] = schemes.Resource{Namespaced: u.GetNamespace() != ""}
			hold(gvk)
			hold(gvk.GroupVersion().WithKind(gvk.Kind + "List"))
		}
	}

	resources := scheme.Resources()
	maps.Copy(resources, cfg.declared)
	mapped := maps.Clone(resources)
	maps.Copy(mapped, learned)
	mapper := cfg.mapper
	if mapper == nil {
		// a kind's resource is its own, declared, of the scheme or learned
		// from a seed, by its names and scope, or else the test mapper's,
		// which guesses its names and knows the built-in cluster-scoped kinds
		mapper = meta.FirstHitRESTMapper{MultiRESTMapper: meta.MultiRESTMapper{schemes.MapperOf(mapped), testrestmapper.TestOnlyStaticRESTMapper(held)}}
	}
	// the kinds of the custom resource definitions written are mapped first
	mapper = &learningMapper{base: mapper}
	// the fake dynamic client lists a resource as the list of its kind,
	// which it otherwise guesses from the kind's name
	listKinds := map[schema.GroupVersionResource]string{}
	for gvk, r := range mapped {
		listKinds[gvk.GroupVersion().WithResource(r.Named(gvk).Plural)] = gvk.Kind + "List"
	}

	base := newRecorder(clienttesting.NewObjectTracker(anyKind{}, serializer.NewCodecFactory(held).UniversalDecoder()), nil)
	tracker := &managedTracker{
		recorder: base,
		// of any kind, as a custom resource definition written defines kinds
		ObjectTracker: base,
		mapper:        mapper,
		resources:     resources,
		defined:       map[string]map[schema.GroupVersionKind]schemes.Resource{},
		customs:       map[schema.GroupVersionKind]*customKind{},
		scheme:        scheme,
		clock:         cfg.clock,
		defaulting:    cfg.defaulting,
		conversions:   cfg.conversions,
		validation:    cfg.validation,
		held:          map[schema.GroupVersionResource]schema.GroupVersionKind{},
		// a built-in kind's fields merge by Kubernetes' schema, another
		// kind with a Go type's by its dies', and any other's as deduced
	}
	base.nextRV = tracker.nextResourceVersion
	// objects are held of the version their kind stores, and served of the
	// version requested
	tracker.ObjectTracker = &versioned{ObjectTracker: base, t: tracker}
	// a custom resource's fields merge by its schema, a built-in kind's by
	// Kubernetes', another kind with a Go type's by its dies', and any
	// other's as deduced
	tracker.types = typeConverter{
		customTypes{tracker},
		applyconfigurations.NewTypeConverter(types),
		&dieTypes{scheme: scheme, types: map[schema.GroupVersionKind]*typed.ParseableType{}},
		managedfields.NewDeducedTypeConverter(),
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(held, listKinds)
	// requests go to the managed tracker, rather than the fake's own, through
	// a view of the subresource they're of, which the fake's reaction
	// doesn't pass on
	dyn.ReactionChain = nil
	dyn.WatchReactionChain = nil
	dyn.AddReactor("*", "*", tracker.react)
	watches := &watchRegistry{open: map[*openWatch]struct{}{}}
	dyn.AddWatchReactor("*", func(action clienttesting.Action) (bool, watch.Interface, error) {
		wa, ok := action.(clienttesting.WatchActionImpl)
		if !ok {
			return false, nil, nil
		}
		// a watch of a custom resource's version watches the version it is
		// held as, of objects as of the version requested
		stored, conv, retargeted := tracker.storageOf(wa.GetResource())
		if retargeted {
			wa.Resource = stored
		}
		w, err := tracker.serveWatch(wa)
		if err != nil {
			return true, nil, err
		}
		if retargeted {
			w = convertWatch(w, conv, action.GetResource().GroupVersion())
		}
		return true, watches.add(action.GetResource(), action.GetNamespace(), w), nil
	})

	for _, u := range seeds {
		if err := tracker.seed(u); err != nil {
			return nil, err
		}
		// a custom resource definition seeded defines its kinds
		if u.GroupVersionKind().GroupKind() == (schema.GroupKind{Group: crdGVR.Group, Kind: "CustomResourceDefinition"}) {
			if err := tracker.define(u.GetName()); err != nil {
				return nil, err
			}
		}
	}

	warnings := &warningLog{}
	c := &Client{Dynamic: dyn, Tracker: view{tracker, ""}, watches: watches, warnings: warnings, streams: &streamHandlers{}, tracker: tracker}
	c.Client = &engine{Client: dynamic.New(lister{dyn, mapper, warnings}, mapper, scheme), c: c}
	return c, nil
}
