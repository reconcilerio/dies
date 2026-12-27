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
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/selection"
	toolscache "k8s.io/client-go/tools/cache"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/internal/selectable"
	"reconciler.io/dies/v2/die/lists"
)

// syncPoll is how often a read, an informer or a handover checks whether
// sources have synced.
const syncPoll = 10 * time.Millisecond

// registration is what an informer informs of: a namespace, or all, whole
// objects or their metadata, and the objects its selectors select, as
// their strings, or "" of all.
type registration struct {
	namespace string
	metadata  bool
	labels    string
	fields    string
	resync    time.Duration
}

// key is a registration without what doesn't change what it informs of.
func (r registration) key() registration {
	r.resync = 0
	return r
}

// validate refuses selectors that don't parse, as the server would.
func (r registration) validate() error {
	if _, err := labels.Parse(r.labels); err != nil {
		return err
	}
	_, err := fields.ParseSelector(r.fields)
	return err
}

func (r registration) labelSelector() labels.Selector { return mustLabels(r.labels) }
func (r registration) fieldSelector() fields.Selector { return mustFields(r.fields) }

func mustLabels(s string) labels.Selector {
	sel, err := labels.Parse(s)
	if err != nil {
		return labels.Nothing()
	}
	return sel
}

func mustFields(s string) fields.Selector {
	sel, err := fields.ParseSelector(s)
	if err != nil {
		return fields.Nothing()
	}
	return sel
}

// sourceSpec is what a source watches: a namespace, or all but those
// excluded, whole objects or their metadata, and the objects its selectors
// select.
type sourceSpec struct {
	namespace string
	metadata  bool
	labels    string
	fields    string
	// exclude is the namespaces a source of all namespaces doesn't watch,
	// sorted and joined by commas, which sources of their own watch.
	exclude string
}

func (s sourceSpec) excluded() []string {
	if s.exclude == "" {
		return nil
	}
	return strings.Split(s.exclude, ",")
}

// covers reports whether a source serves reads of a namespace, of whole
// objects or of metadata.
func (s sourceSpec) covers(namespace string, metadata bool) bool {
	if s.metadata && !metadata {
		return false
	}
	if s.namespace != "" {
		return s.namespace == namespace
	}
	return !slices.Contains(s.excluded(), namespace)
}

// overlaps reports whether two sources watch any of the same namespaces.
func (s sourceSpec) overlaps(o sourceSpec) bool {
	switch {
	case s.namespace == "" && o.namespace == "":
		return true
	case s.namespace == "":
		return !slices.Contains(s.excluded(), o.namespace)
	case o.namespace == "":
		return !slices.Contains(o.excluded(), s.namespace)
	}
	return s.namespace == o.namespace
}

// serves reports whether a source holds every object selectors select.
func (s sourceSpec) serves(ls labels.Selector, fs fields.Selector) bool {
	return impliesLabels(ls, mustLabels(s.labels)) && impliesFields(fs, mustFields(s.fields))
}

// tells reports whether what a source holds tells which of it a field selector
// selects: metadata doesn't, by a field it hasn't, unless the server selected
// the source's by it, or an index has it.
func (k *kindCache) tells(s sourceSpec, fs fields.Selector) bool {
	if !s.metadata || fs == nil {
		return true
	}
	selected := mustFields(s.fields)
	return !slices.ContainsFunc(fs.Requirements(), func(r fields.Requirement) bool {
		_, indexed := k.index(r.Field)
		return !everyKindsField(r.Field) && !indexed && !impliesFields(selected, fieldSelector(r))
	})
}

// IndexFunc returns the values of an object's field that an index looks it
// up by, as [Client.IndexField] says.
type IndexFunc func(*unstructured.Unstructured) []string

// allNamespaces is the namespace of an index's keys of all namespaces.
const allNamespaces = "__all_namespaces"

// everyKindsField reports whether a field is one every kind is selected by,
// which objects' metadata has.
func everyKindsField(field string) bool {
	return field == "metadata.name" || field == "metadata.namespace"
}

func indexName(field string) string { return "field:" + field }

// kindCache is the cache of a kind: the informers registered of it, and the
// sources that watch what they inform of, each object in one.
type kindCache struct {
	engine     client.Client
	logger     logr.Logger
	gvk        schema.GroupVersionKind
	resource   schema.GroupResource
	namespaced bool
	transform  func(*unstructured.Unstructured) (*unstructured.Unstructured, error)

	mu      sync.Mutex
	regs    map[registration]int
	sources map[sourceSpec]*source
	wanted  map[sourceSpec]bool
	gen     int
	views   map[*view]struct{}
	// indexers are the indexes of the kind's fields, replaced, not
	// changed, as views read them without mu
	indexers atomic.Pointer[map[string]IndexFunc]
}

func newKindCache(engine client.Client, logger logr.Logger, gvk schema.GroupVersionKind, m *meta.RESTMapping, indexers map[string]IndexFunc, transform func(*unstructured.Unstructured) (*unstructured.Unstructured, error)) *kindCache {
	k := &kindCache{
		engine:     engine,
		logger:     logger,
		gvk:        gvk,
		resource:   m.Resource.GroupResource(),
		namespaced: m.Scope.Name() == meta.RESTScopeNameNamespace,
		transform:  transform,
		regs:       map[registration]int{},
		sources:    map[sourceSpec]*source{},
		wanted:     map[sourceSpec]bool{},
		views:      map[*view]struct{}{},
	}
	idx := maps.Clone(indexers)
	if idx == nil {
		idx = map[string]IndexFunc{}
	}
	k.indexers.Store(&idx)
	return k
}

// index returns the index of a field, if it is indexed.
func (k *kindCache) index(field string) (IndexFunc, bool) {
	fn, ok := (*k.indexers.Load())[field]
	return fn, ok
}

// informed reports whether an informer is registered of the kind.
func (k *kindCache) informed() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.regs) > 0
}

func (k *kindCache) register(r registration) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.regs[r.key()]++
	k.reconcile()
}

func (k *kindCache) release(r registration) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.regs[r.key()]--; k.regs[r.key()] <= 0 {
		delete(k.regs, r.key())
	}
	k.reconcile()
}

// addIndex adds an index of a field to the kind's sources, and those it
// starts.
func (k *kindCache) addIndex(field string, fn IndexFunc) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.index(field); ok {
		return fmt.Errorf("cache: %s is indexed by %s already", k.gvk, field)
	}
	idx := maps.Clone(*k.indexers.Load())
	idx[field] = fn
	k.indexers.Store(&idx)
	for _, s := range k.sources {
		if err := s.inf.AddIndexers(toolscache.Indexers{indexName(field): indexOf(fn)}); err != nil {
			return err
		}
	}
	return nil
}

// indexOf returns a client-go index function of a field's values, of keys
// of each value in the object's namespace, and in all namespaces.
func indexOf(fn IndexFunc) toolscache.IndexFunc {
	return func(obj any) ([]string, error) {
		u, ok := obj.(*unstructured.Unstructured)
		if !ok {
			return nil, nil
		}
		var keys []string
		for _, v := range fn(u) {
			keys = append(keys, u.GetNamespace()+"/"+v, allNamespaces+"/"+v)
		}
		return keys, nil
	}
}

// selections are the selectors of registrations, which a source's union
// selects all of.
type selections struct {
	labels []labels.Selector
	fields []fields.Selector
}

func (s *selections) add(r registration) {
	s.labels = append(s.labels, r.labelSelector())
	s.fields = append(s.fields, r.fieldSelector())
}

func (s selections) and(others ...selections) selections {
	out := selections{labels: slices.Clone(s.labels), fields: slices.Clone(s.fields)}
	for _, o := range others {
		out.labels = append(out.labels, o.labels...)
		out.fields = append(out.fields, o.fields...)
	}
	return out
}

// whole reports whether whole objects are needed to tell which of the
// objects of the selections' union each selects: if one selects by a field
// the union doesn't, other than of metadata.
func (s selections) whole() bool {
	union := unionFields(s.fields)
	for _, sel := range s.fields {
		if selectsNothing(sel) {
			continue
		}
		for _, r := range sel.Requirements() {
			if !everyKindsField(r.Field) && !requires(union, r) {
				return true
			}
		}
	}
	return false
}

// union returns the selectors, as strings, each selection implies.
func (s selections) union() (string, string) {
	return unionLabels(s.labels).String(), unionFields(s.fields).String()
}

// want returns the sources that watch what the registrations inform of,
// each object in one, by the tightest selectors their selectors imply:
//
//   - of whole objects, a source of all namespaces, if any informer is of
//     all, which every other's reads are served by, but those of a
//     namespace whose informers select more than it does, which a source
//     of its own serves, excluded from the source of all;
//   - else, of each namespace informed of whole objects, a source of what
//     it, and the informers of its metadata, select;
//   - of metadata, of what no source of whole objects holds, a source of
//     all namespaces but those, likewise, or else one of each namespace
//     informed: of whole objects, if its informers select by fields of
//     them it doesn't.
func (k *kindCache) want() map[sourceSpec]bool {
	want := map[sourceSpec]bool{}
	var fullAll, metaAll selections
	var hasFullAll, hasMetaAll bool
	fullNS, metaNS := map[string]*selections{}, map[string]*selections{}
	at := func(m map[string]*selections, ns string) *selections {
		if m[ns] == nil {
			m[ns] = &selections{}
		}
		return m[ns]
	}
	for r := range k.regs {
		switch {
		case r.namespace == "" && !r.metadata:
			fullAll.add(r)
			hasFullAll = true
		case r.namespace == "":
			metaAll.add(r)
			hasMetaAll = true
		case !r.metadata:
			at(fullNS, r.namespace).add(r)
		default:
			at(metaNS, r.namespace).add(r)
		}
	}
	of := func(m map[string]*selections, ns string) selections {
		if s := m[ns]; s != nil {
			return *s
		}
		return selections{}
	}
	spec := func(ns string, metadata bool, s selections, exclude []string) sourceSpec {
		l, f := s.union()
		slices.Sort(exclude)
		return sourceSpec{namespace: ns, metadata: metadata, labels: l, fields: f, exclude: strings.Join(exclude, ",")}
	}
	namespaces := slices.Sorted(maps.Keys(fullNS))
	if hasFullAll {
		all := fullAll
		if hasMetaAll {
			all = all.and(metaAll)
		}
		l, f := all.union()
		var exclude []string
		informed := slices.Sorted(maps.Keys(fullNS))
		for ns := range metaNS {
			if !slices.Contains(informed, ns) {
				informed = append(informed, ns)
			}
		}
		slices.Sort(informed)
		for _, ns := range informed {
			x := all.and(of(fullNS, ns), of(metaNS, ns))
			if xl, xf := x.union(); xl == l && xf == f {
				continue
			}
			want[spec(ns, false, x, nil)] = true
			exclude = append(exclude, ns)
		}
		want[spec("", false, all, exclude)] = true
		return want
	}
	for _, ns := range namespaces {
		x := of(fullNS, ns).and(of(metaNS, ns))
		if hasMetaAll {
			x = x.and(metaAll)
		}
		want[spec(ns, false, x, nil)] = true
	}
	metaOnly := []string{}
	for ns := range metaNS {
		if fullNS[ns] == nil {
			metaOnly = append(metaOnly, ns)
		}
	}
	slices.Sort(metaOnly)
	if hasMetaAll {
		l, f := metaAll.union()
		exclude := slices.Clone(namespaces)
		for _, ns := range metaOnly {
			x := metaAll.and(of(metaNS, ns))
			if xl, xf := x.union(); xl == l && xf == f && x.whole() == metaAll.whole() {
				continue
			}
			want[spec(ns, !x.whole(), x, nil)] = true
			exclude = append(exclude, ns)
		}
		want[spec("", !metaAll.whole(), metaAll, exclude)] = true
		return want
	}
	for _, ns := range metaOnly {
		x := of(metaNS, ns)
		want[spec(ns, !x.whole(), x, nil)] = true
	}
	return want
}

// reconcile starts the sources wanted, and hands over to them: once those of
// what a source no longer wanted holds have synced, and caught up with what
// it told views of, it is stopped, and the views served from it move to those
// that serve them. It is called with mu held.
func (k *kindCache) reconcile() {
	k.wanted = k.want()
	for spec := range k.wanted {
		if _, ok := k.sources[spec]; !ok {
			k.sources[spec] = k.start(spec)
		}
	}
	k.gen++
	go k.handover(k.gen)
}

// handover hands over to the sources wanted, unless those wanted change
// first, when a later handover does.
func (k *kindCache) handover(gen int) {
	for {
		k.mu.Lock()
		if k.gen != gen {
			k.mu.Unlock()
			return
		}
		done := k.handOver()
		k.mu.Unlock()
		if done {
			return
		}
		time.Sleep(syncPoll)
	}
}

// handOver moves the views, and stops the sources no longer wanted, that can
// be now, and reports whether all have been. It is called with mu held.
func (k *kindCache) handOver() bool {
	stopping := map[*source]bool{}
	for spec, s := range k.sources {
		if !k.wanted[spec] && k.replaced(spec) {
			stopping[s] = true
		}
	}
	moves := map[*view][]*source{}
	done := true
	for v := range k.views {
		srcs := k.sourcesFor(v.q.namespace, v.q.metadata, v.q.labels, v.q.fields, false, stopping)
		if len(srcs) > 0 && (!allSynced(srcs) || v.behind(srcs)) {
			// it stays where it is, until those that serve it catch up
			for _, s := range v.sources() {
				delete(stopping, s)
			}
			done = false
			continue
		}
		moves[v] = srcs
	}
	// views move before the sources they leave stop, so that a view no
	// source serves continues from the server where they were
	for v, srcs := range moves {
		if len(srcs) > 0 || v.boundToAny(stopping) {
			v.bind(srcs)
		}
	}
	for spec, s := range k.sources {
		if stopping[s] {
			s.stop()
			delete(k.sources, spec)
		}
	}
	// and every source wanted, of any namespace, has synced
	return done && len(k.sources) == len(k.wanted) && k.replaced(sourceSpec{})
}

// replaced reports whether the sources wanted of any of what a source holds
// have synced, so that it may stop. It is called with mu held.
func (k *kindCache) replaced(spec sourceSpec) bool {
	for w := range k.wanted {
		if w.overlaps(spec) && !k.sources[w].synced() {
			return false
		}
	}
	return true
}

func allSynced(srcs []*source) bool {
	return !slices.ContainsFunc(srcs, func(s *source) bool { return !s.synced() })
}

// sourcesFor returns the sources that together serve a read of a namespace,
// or of all, of whole objects or of metadata, of objects selectors select,
// or none if no sources do; of any selectors, if anySelected, as a get
// is. It prefers sources that are wanted and synced, then those synced that
// a handover hasn't stopped yet, then those wanted, and none of those
// stopping. It is called with mu held.
func (k *kindCache) sourcesFor(namespace string, metadata bool, ls labels.Selector, fs fields.Selector, anySelected bool, stopping map[*source]bool) []*source {
	serves := func(spec sourceSpec) bool { return anySelected || (spec.serves(ls, fs) && k.tells(spec, fs)) }
	best := func(match func(sourceSpec) bool) *source {
		var out *source
		rank := 4
		for spec, s := range k.sources {
			if stopping[s] || !match(spec) || !serves(spec) {
				continue
			}
			r := 3
			switch synced := s.synced(); {
			case k.wanted[spec] && synced:
				r = 0
			case synced:
				r = 1
			case k.wanted[spec]:
				r = 2
			}
			if r < rank {
				out, rank = s, r
			}
		}
		return out
	}
	if !k.namespaced || namespace != "" {
		s := best(func(spec sourceSpec) bool { return spec.covers(namespace, metadata) })
		if s == nil {
			return nil
		}
		return []*source{s}
	}
	// all namespaces: a source of all, and those of the namespaces it
	// excludes
	all := best(func(spec sourceSpec) bool {
		return spec.namespace == "" && (metadata || !spec.metadata)
	})
	if all == nil {
		return nil
	}
	out := []*source{all}
	for _, ns := range all.spec.excluded() {
		s := best(func(spec sourceSpec) bool { return spec.namespace == ns && (metadata || !spec.metadata) })
		if s == nil {
			return nil
		}
		out = append(out, s)
	}
	return out
}

// await returns the sources that serve a read, once they have synced, or
// false if none do. A handover while it waits may change them.
func (k *kindCache) await(ctx context.Context, namespace string, metadata bool, ls labels.Selector, fs fields.Selector, anySelected bool) ([]*source, bool, error) {
	for {
		k.mu.Lock()
		srcs := k.sourcesFor(namespace, metadata, ls, fs, anySelected, nil)
		k.mu.Unlock()
		if len(srcs) == 0 {
			return nil, false, nil
		}
		ready := true
		for _, s := range srcs {
			ready = ready && s.synced()
		}
		if ready {
			return srcs, true, nil
		}
		select {
		case <-ctx.Done():
			return nil, true, ctx.Err()
		case <-time.After(syncPoll):
		}
	}
}

// synced reports whether the sources that serve what an informer informs
// of have synced.
func (k *kindCache) synced(r registration) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	srcs := k.sourcesFor(r.namespace, r.metadata, r.labelSelector(), r.fieldSelector(), false, nil)
	for _, s := range srcs {
		if !s.synced() {
			return false
		}
	}
	return len(srcs) > 0
}

// get returns an object from the cache, or why the cache can't answer:
// of a namespace and representation no source covers. An object the
// sources don't hold is NotFound, even of sources of selectors, which it
// may be outside of, as controller-runtime's cache has it.
func (k *kindCache) get(ctx context.Context, key client.ObjectKey, metadata, noCopy bool) (*unstructured.Unstructured, string, error) {
	if !k.namespaced {
		// a cluster-scoped kind's namespace is ignored, as the server's client
		// ignores it
		key.Namespace = ""
	} else if key.Namespace == "" {
		return nil, "", apierrors.NewNotFound(k.resource, key.Name)
	}
	srcs, served, err := k.await(ctx, key.Namespace, metadata, nil, nil, true)
	if !served {
		return nil, uncovered(key.Namespace, metadata, nil, nil), nil
	}
	if err != nil {
		return nil, "", err
	}
	s := srcs[0]
	storeKey := key.Name
	if key.Namespace != "" {
		storeKey = key.Namespace + "/" + key.Name
	}
	obj, exists, err := s.inf.GetIndexer().GetByKey(storeKey)
	if err != nil {
		return nil, "", err
	}
	if !exists {
		return nil, "", apierrors.NewNotFound(k.resource, key.Name)
	}
	return s.out(obj.(*unstructured.Unstructured), metadata, noCopy), "", nil
}

// uncovered says what read no informer covers.
func uncovered(namespace string, metadata bool, ls labels.Selector, fs fields.Selector) string {
	what := "the objects"
	if metadata {
		what = "the metadata of the objects"
	}
	where := "of all namespaces"
	if namespace != "" {
		where = "of namespace " + namespace
	}
	var sels []string
	if ls != nil && !ls.Empty() {
		sels = append(sels, ls.String())
	}
	if fs != nil && !fs.Empty() {
		sels = append(sels, fs.String())
	}
	sel := ""
	if len(sels) > 0 {
		sel = " selected by " + strings.Join(sels, " and ")
	}
	return "isn't informed of all " + what + " " + where + sel
}

// fieldValues returns the values of an object's field: of an index's
// function, if it is indexed, or else the one the server selects it by.
func (k *kindCache) fieldValues(field string, u *unstructured.Unstructured) []string {
	switch field {
	case "metadata.name":
		return []string{u.GetName()}
	case "metadata.namespace":
		return []string{u.GetNamespace()}
	}
	if fn, ok := k.index(field); ok {
		return fn(u)
	}
	return []string{selectable.Value(k.gvk.GroupKind(), field, u)}
}

// matches reports whether a query selects an object, one a field selector,
// selected, the server's, has selected already: what the server says of a
// field isn't always the value at its path, which an object's metadata
// doesn't have.
func (k *kindCache) matches(q query, selected fields.Selector, u *unstructured.Unstructured) bool {
	if q.namespace != "" && k.namespaced && u.GetNamespace() != q.namespace {
		return false
	}
	if q.labels != nil && !q.labels.Matches(labels.Set(u.GetLabels())) {
		return false
	}
	if q.fields == nil {
		return true
	}
	for _, r := range q.fields.Requirements() {
		if _, ok := k.index(r.Field); !ok && impliesFields(selected, fieldSelector(r)) {
			continue
		}
		has := slices.Contains(k.fieldValues(r.Field, u), r.Value)
		if (r.Operator == selection.NotEquals) == has {
			return false
		}
	}
	return true
}

// unservedField returns a field of a query the cache can't select by, or
// "".
func (k *kindCache) unservedField(q query, srcs []*source) string {
	if q.fields == nil {
		return ""
	}
	for _, r := range q.fields.Requirements() {
		if everyKindsField(r.Field) {
			continue
		}
		if _, ok := k.index(r.Field); ok {
			continue
		}
		for _, s := range srcs {
			if !slices.ContainsFunc(mustFields(s.spec.fields).Requirements(), func(o fields.Requirement) bool { return o.Field == r.Field }) {
				return r.Field
			}
		}
	}
	return ""
}

// list returns the objects from the cache a query selects, or why the
// cache can't answer it.
func (k *kindCache) list(ctx context.Context, q query) (*lists.List[*unstructured.Unstructured], string, error) {
	srcs, served, err := k.await(ctx, q.namespace, q.metadata, q.labels, q.fields, false)
	if !served {
		return nil, uncovered(q.namespace, q.metadata, q.labels, q.fields), nil
	}
	if err != nil {
		return nil, "", err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if f := k.unservedField(q, srcs); f != "" {
		return nil, "has no index of field " + f, nil
	}
	out := &lists.List[*unstructured.Unstructured]{Items: []*unstructured.Unstructured{}}
	out.SetGroupVersionKind(k.gvk.GroupVersion().WithKind(k.gvk.Kind + "List"))
	if len(srcs) == 1 {
		// before its objects are read, so that a watch from it misses nothing
		out.SetResourceVersion(srcs[0].resourceVersion())
	}
	for _, s := range srcs {
		objs, err := k.candidates(s, q)
		if err != nil {
			return nil, "", err
		}
		for _, obj := range objs {
			if u := obj.(*unstructured.Unstructured); k.matches(q, s.fields, u) {
				out.Items = append(out.Items, s.out(u, q.metadata, q.noCopy))
			}
		}
	}
	slices.SortFunc(out.Items, func(a, b *unstructured.Unstructured) int {
		if c := strings.Compare(a.GetNamespace(), b.GetNamespace()); c != 0 {
			return c
		}
		return strings.Compare(a.GetName(), b.GetName())
	})
	// a limit is the first items, and the rest can't be continued from the
	// cache, as controller-runtime's cache has it
	if q.limit > 0 && int64(len(out.Items)) > q.limit {
		out.Items = out.Items[:q.limit]
		out.SetContinue(continueNotSupported)
	}
	return out, "", nil
}

// continueNotSupported is the continue token of a list from the cache that
// a limit cut short, as controller-runtime's cache's is, which can't be
// continued.
const continueNotSupported = "continue-not-supported"

// candidates returns the objects of a source a query may select: of an
// index of a field it requires a value of, or of its namespace, or all.
func (k *kindCache) candidates(s *source, q query) ([]any, error) {
	if q.fields != nil {
		for _, r := range q.fields.Requirements() {
			if _, ok := k.index(r.Field); !ok || r.Operator == selection.NotEquals {
				continue
			}
			ns := allNamespaces
			if q.namespace != "" && k.namespaced {
				ns = q.namespace
			}
			return s.inf.GetIndexer().ByIndex(indexName(r.Field), ns+"/"+r.Value)
		}
	}
	if q.namespace != "" && k.namespaced {
		return s.inf.GetIndexer().ByIndex(toolscache.NamespaceIndex, q.namespace)
	}
	return s.inf.GetIndexer().List(), nil
}

// watch returns a watch from the cache of the objects a query selects, or
// why the cache can't answer it. It ends when ctx is done, or after its
// timeout, if it has one.
func (k *kindCache) watch(ctx context.Context, q query, timeout time.Duration) (client.Watcher[*unstructured.Unstructured], string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	srcs := k.sourcesFor(q.namespace, q.metadata, q.labels, q.fields, false, nil)
	if len(srcs) == 0 {
		return nil, uncovered(q.namespace, q.metadata, q.labels, q.fields), nil
	}
	if f := k.unservedField(q, srcs); f != "" {
		return nil, "has no index of field " + f, nil
	}
	cs := newChannelSink()
	v := newView(k, q, cs, 0)
	k.views[v] = struct{}{}
	v.bind(srcs)
	go func() {
		var timedOut <-chan time.Time
		if timeout > 0 {
			t := time.NewTimer(timeout)
			defer t.Stop()
			timedOut = t.C
		}
		select {
		case <-ctx.Done():
			v.Stop()
		case <-timedOut:
			v.Stop()
		case <-v.done:
		}
	}()
	return cs.watcher(v), "", nil
}

// handle returns a view of what an informer informs of, of a handler.
func (k *kindCache) handle(r registration, h Handler) *view {
	k.mu.Lock()
	defer k.mu.Unlock()
	q := query{namespace: r.namespace, metadata: r.metadata, labels: r.labelSelector(), fields: r.fieldSelector()}
	v := newView(k, q, handlerSink{h}, r.resync)
	k.views[v] = struct{}{}
	v.bind(k.sourcesFor(q.namespace, q.metadata, q.labels, q.fields, false, nil))
	return v
}

// unview removes a view.
func (k *kindCache) unview(v *view) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.views, v)
}
