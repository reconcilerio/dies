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

package fake

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/managedfields"
	"k8s.io/apimachinery/pkg/util/validation/field"
	clienttesting "k8s.io/client-go/testing"
	"k8s.io/utils/clock"
	"sigs.k8s.io/structured-merge-diff/v7/fieldpath"

	"reconciler.io/dies/v2/die/schemes"
)

// managedTracker holds unstructured objects in an object tracker, as the API
// server holds them:
//
//   - with managed fields, as the API server's field manager keeps them;
//   - with resource versions, which a write that has one must match;
//   - with uids, creation timestamps and generations, which a write can't
//     change, and a generation that a write of more than the metadata and
//     status advances;
//   - split by a status subresource: a write of the main resource keeps the
//     status held, and a write of the status keeps all but the status;
//   - defaulted and validated by their dies;
//   - held, once deleted, while they have finalizers, with a deletion
//     timestamp, and removed when the last is;
//   - removed with the objects they own, unless orphaned.
type managedTracker struct {
	clienttesting.ObjectTracker
	mapper meta.RESTMapper
	// rmu guards resources and defined, which a custom resource
	// definition written changes
	rmu       sync.RWMutex
	resources map[schema.GroupVersionKind]schemes.Resource
	// defined are the kinds each custom resource definition written defines
	defined map[string]map[schema.GroupVersionKind]schemes.Resource
	// recorder is the tracker of the objects held, as ObjectTracker is,
	// which records their changes for watches
	recorder *recorder
	// customs are the kinds of the custom resource definitions written
	customs map[schema.GroupVersionKind]*customKind
	scheme  *schemes.Composite
	types   typeConverter
	clock   clock.PassiveClock
	// defaulting and validation are the kinds defaulted and validated by
	// their dies
	defaulting kindSwitch
	validation kindSwitch
	// conversions are the conversions given of kinds' versions
	conversions map[schema.GroupKind]conversion
	rv          atomic.Int64
	// generated counts the names generated, for the next
	generated atomic.Int64
	// uids counts the uids assigned, for the next
	uids atomic.Int64
	// tokens counts the service account tokens returned, for the next
	tokens atomic.Int64

	mu sync.Mutex
	// held are the resources that have held objects, which garbage
	// collection looks for dependents in
	held map[schema.GroupVersionResource]schema.GroupVersionKind
}

func (t *managedTracker) nextResourceVersion() string { return strconv.FormatInt(t.rv.Add(1), 10) }

// nextUID returns the uid of a new object: of a counter of the client's,
// rather than random, as the API server's are, so that tests can expect it,
// in the form of a UUID: 00000000-0000-0000-0000-000000000001 for the first.
func (t *managedTracker) nextUID() types.UID {
	return types.UID(fmt.Sprintf("00000000-0000-0000-0000-%012d", t.uids.Add(1)))
}

func (t *managedTracker) now() metav1.Time {
	// timestamps are of whole seconds, as they are on the wire
	return metav1.NewTime(t.clock.Now().Truncate(time.Second))
}

// record notes a resource that has held objects.
func (t *managedTracker) record(gvr schema.GroupVersionResource, gvk schema.GroupVersionKind) {
	// of the version held
	if stored, _, ok := t.storageOf(gvr); ok {
		gvr = stored
		gvk.Version = stored.Version
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.held[gvr] = gvk
}

// react is the fake dynamic client's reaction to a request: of a collection
// delete, which the fake's own reaction doesn't serve; otherwise the
// fake's reaction, over a view of the subresource requested, after which an
// object deleted that has no finalizers left is removed, as the API server
// removes it.
func (t *managedTracker) react(action clienttesting.Action) (bool, runtime.Object, error) {
	handled, obj, err := t.reactTo(action)
	if handled && err == nil {
		if err := t.defines(action); err != nil {
			return true, nil, err
		}
	}
	return handled, obj, err
}

func (t *managedTracker) reactTo(action clienttesting.Action) (bool, runtime.Object, error) {
	if err := t.checkSubresource(action); err != nil {
		return true, nil, err
	}
	if dc, ok := action.(clienttesting.DeleteCollectionActionImpl); ok {
		return true, nil, t.deleteCollection(dc)
	}
	if _, ok := bodies[action.GetSubresource()]; ok {
		if gvk, err := t.mapper.KindFor(action.GetResource()); err == nil {
			if _, known := t.resource(gvk); known {
				obj, err := t.serveBody(action)
				return true, obj, err
			}
		}
	}
	var handled bool
	var obj runtime.Object
	var err error
	switch a := action.(type) {
	case clienttesting.CreateActionImpl:
		handled = true
		obj, err = t.serveCreate(a)
	case clienttesting.UpdateActionImpl:
		handled = true
		obj, err = t.serveUpdate(a)
	case clienttesting.PatchActionImpl:
		handled = true
		obj, err = t.servePatch(a)
	case clienttesting.ListActionImpl:
		handled = true
		obj, err = t.serveList(a)
	default:
		handled, obj, err = clienttesting.ObjectReaction(view{t, action.GetSubresource()})(action)
	}
	if err != nil || obj == nil {
		return handled, obj, err
	}
	if u, ok := obj.(*unstructured.Unstructured); ok && u.GetDeletionTimestamp() != nil && len(u.GetFinalizers()) == 0 {
		if err := t.remove(action.GetResource(), u, metav1.DeletePropagationBackground); err != nil {
			return true, nil, err
		}
	}
	return handled, obj, nil
}

// seed holds an object, as it is.
func (t *managedTracker) seed(u *unstructured.Unstructured) error {
	gvk := u.GroupVersionKind()
	m, err := t.mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return fmt.Errorf("fake: seeding %s %s/%s: %w; declare its kind WithKind", gvk, u.GetNamespace(), u.GetName(), err)
	}
	if u.GetDeletionTimestamp() != nil && len(u.GetFinalizers()) == 0 {
		return fmt.Errorf("fake: seeding %s %s/%s: it has a deletion timestamp but no finalizers, so it would already be gone", gvk, u.GetNamespace(), u.GetName())
	}
	// held as the API server holds it, of its Go type's encoding
	stored, err := t.asStored(gvk, u)
	if err != nil {
		return fmt.Errorf("fake: seeding %s %s/%s: %w", gvk, u.GetNamespace(), u.GetName(), err)
	}
	u.Object = stored.Object
	if u.GetResourceVersion() == "" {
		u.SetResourceVersion(t.nextResourceVersion())
	}
	if u.GetUID() == "" {
		u.SetUID(t.nextUID())
	}
	if ts := u.GetCreationTimestamp(); ts.IsZero() {
		u.SetCreationTimestamp(t.now())
	}
	if u.GetGeneration() == 0 {
		u.SetGeneration(1)
	}
	if err := t.Create(m.Resource, u, u.GetNamespace()); err != nil {
		return fmt.Errorf("fake: seeding %s %s/%s: %w", gvk, u.GetNamespace(), u.GetName(), err)
	}
	t.record(m.Resource, gvk)
	return nil
}

// checkSubresource refuses a request of a subresource the kind's resource
// doesn't serve, as the API server does, or one the fake doesn't, or a verb
// the subresource doesn't serve. A request of a kind whose resource isn't
// known isn't checked: it reads and writes the whole object.
func (t *managedTracker) checkSubresource(action clienttesting.Action) error {
	sub := action.GetSubresource()
	if sub == "" {
		return nil
	}
	gvr := action.GetResource()
	gvk, err := t.mapper.KindFor(gvr)
	if err != nil {
		return nil
	}
	r, ok := t.resource(gvk)
	if !ok {
		return nil
	}
	gr := schema.GroupResource{Group: gvr.Group, Resource: gvr.Resource + "/" + sub}
	var name string
	if n, ok := action.(interface{ GetName() string }); ok {
		name = n.GetName()
	}
	if !r.HasSubresource(sub) {
		return apierrors.NewNotFound(gr, name)
	}
	verbs, ok := bodies[sub]
	if _, same := sameType[sub]; same {
		verbs, ok = []string{"get", "update", "patch"}, true
	}
	if !ok {
		return apierrors.NewMethodNotSupported(gr, action.GetVerb()+" (the fake doesn't serve this subresource; add a reactor for it)")
	}
	if !slices.Contains(verbs, action.GetVerb()) {
		return apierrors.NewMethodNotSupported(gr, action.GetVerb())
	}
	return nil
}

// hasStatus reports whether a kind's resource has a status subresource.
func (t *managedTracker) hasStatus(gvk schema.GroupVersionKind) bool {
	r, ok := t.resource(gvk)
	return ok && r.HasSubresource("status")
}

// fieldManager returns the field manager of a kind, for writes of a
// subresource, or "" the main resource. A write of a subresource of the
// object's own type, such as status, owns only its fields; a write of the
// main resource, or another subresource, doesn't own them; and a write of
// the scale subresource owns only the replicas.
func (t *managedTracker) fieldManager(gvk schema.GroupVersionKind, sub string) (*managedfields.FieldManager, error) {
	var filter fieldpath.Filter
	written := t.written(gvk)
	if p, ok := written[sub]; ok {
		filter = fieldpath.NewIncludeMatcherFilter(fieldpath.MakePrefixMatcherOrDie(parts(p)...))
	} else if sub == "scale" {
		spec, _, _ := t.scalePaths(gvk)
		filter = fieldpath.NewIncludeMatcherFilter(fieldpath.MakePrefixMatcherOrDie(parts(spec)...))
	} else if len(written) > 0 {
		set := fieldpath.NewSet()
		for _, p := range written {
			set.Insert(fieldpath.MakePathOrDie(parts(p)...))
		}
		filter = fieldpath.NewExcludeSetFilter(set)
	}
	var reset map[fieldpath.APIVersion]fieldpath.Filter
	if filter != nil {
		reset = map[fieldpath.APIVersion]fieldpath.Filter{fieldpath.APIVersion(gvk.GroupVersion().String()): filter}
	}
	return managedfields.NewDefaultFieldManager(t.types, unstructuredConverter{t}, defaulter{}, unstructuredCreater{}, gvk, gvk.GroupVersion(), sub, reset)
}

func parts(p []string) []any {
	out := make([]any, len(p))
	for i, s := range p {
		out[i] = s
	}
	return out
}

// live returns the object held for obj's name, or a new one of the kind,
// and whether it was held.
func (t *managedTracker) live(gvr schema.GroupVersionResource, gvk schema.GroupVersionKind, ns, name string) (*unstructured.Unstructured, bool, error) {
	obj, err := t.Get(gvr, ns, name)
	if apierrors.IsNotFound(err) {
		u := &unstructured.Unstructured{}
		u.SetGroupVersionKind(gvk)
		return u, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return nil, false, fmt.Errorf("fake: holding a %T: only unstructured objects are held", obj)
	}
	return u, true, nil
}

// write prepares an object to be held, written to a subresource or "" the
// main resource: its kind set, a write from manager over live recorded in
// its managed fields, split by its status subresource if it has one, the
// server's fields of its metadata kept or, for a new object, set, and
// defaulted and validated, with a new resource version, unless it has one
// that isn't live's.
func (t *managedTracker) write(gvr schema.GroupVersionResource, ns, sub string, obj runtime.Object, wo writeOptions, apply func(*managedfields.FieldManager, runtime.Object) (runtime.Object, error)) (*unstructured.Unstructured, bool, []string, error) {
	out, exists, warnings, err := t.writeObject(gvr, ns, sub, obj, wo, apply)
	return out, exists, warnings, err
}

func (t *managedTracker) writeObject(gvr schema.GroupVersionResource, ns, sub string, obj runtime.Object, wo writeOptions, apply func(*managedfields.FieldManager, runtime.Object) (runtime.Object, error)) (*unstructured.Unstructured, bool, []string, error) {
	gvk, err := t.mapper.KindFor(gvr)
	if err != nil {
		return nil, false, nil, err
	}
	obj.GetObjectKind().SetGroupVersionKind(gvk)
	if err := normalize(obj); err != nil {
		return nil, false, nil, err
	}
	// unknown fields are dropped, or refused, as the request's field
	// validation says, and a custom resource defaulted by its schema
	warnings, err := t.admitFields(gvk, obj, wo.validation)
	if err != nil {
		return nil, false, nil, err
	}
	acc, err := meta.Accessor(obj)
	if err != nil {
		return nil, false, nil, err
	}
	live, exists, err := t.live(gvr, gvk, ns, acc.GetName())
	if err != nil {
		return nil, false, nil, err
	}
	if exists {
		if rv := acc.GetResourceVersion(); rv != "" && rv != live.GetResourceVersion() {
			return nil, false, nil, apierrors.NewConflict(gvr.GroupResource(), acc.GetName(), fmt.Errorf("the object has been modified; please apply your changes to the latest version and try again"))
		}
	} else if sub != "" {
		return nil, false, nil, apierrors.NewNotFound(gvr.GroupResource(), acc.GetName())
	}
	mgr, err := t.fieldManager(gvk, sub)
	if err != nil {
		return nil, false, nil, err
	}
	// the field manager tracks the writes of an object without managed
	// fields, as a seed may be, from its first, as of a new object, rather
	// than not at all, as of an object written before managed fields were
	written, err := apply(mgr, untracked(live, exists))
	if err != nil {
		return nil, false, nil, err
	}
	out, ok := written.(*unstructured.Unstructured)
	if !ok {
		return nil, false, nil, fmt.Errorf("fake: writing a %T: only unstructured objects are held", written)
	}
	out = t.split(gvk, out, live, exists, sub)
	// as stored, so that what the write changes is of what's held
	if out, err = t.asStored(gvk, out); err != nil {
		return nil, false, nil, err
	}
	if exists {
		if err := t.keepServerFields(gvk, out, live); err != nil {
			return nil, false, nil, err
		}
	} else {
		out.SetUID(t.nextUID())
		out.SetCreationTimestamp(t.now())
		out.SetGeneration(1)
		out.SetDeletionTimestamp(nil)
		out.SetDeletionGracePeriodSeconds(nil)
	}
	var old *unstructured.Unstructured
	if exists {
		old = live
	}
	if out, err = t.admit(gvk, out, old); err != nil {
		return nil, false, nil, err
	}
	if out, err = t.asStored(gvk, out); err != nil {
		return nil, false, nil, err
	}
	if err := t.validateSchema(gvk, out, old); err != nil {
		return nil, false, nil, err
	}
	if wo.dryRun {
		// a dry run holds nothing, so the object's version is what it was
		out.SetResourceVersion(live.GetResourceVersion())
	} else {
		out.SetResourceVersion(t.nextResourceVersion())
	}
	return out, exists, warnings, nil
}

// untracked returns the object a field manager writes over: live, or, for
// an object without managed fields, a copy without a uid, which the field
// manager tracks writes over as it does a new object's.
func untracked(live *unstructured.Unstructured, exists bool) *unstructured.Unstructured {
	if !exists || len(live.GetManagedFields()) > 0 {
		return live
	}
	u := live.DeepCopy()
	u.SetUID("")
	return u
}

// keepServerFields keeps the fields of an object's metadata that the server
// sets, which a write can't change, and advances its generation for a write
// of more than its metadata, and its status if the kind has a status
// subresource. An object being deleted can't have finalizers added.
func (t *managedTracker) keepServerFields(gvk schema.GroupVersionKind, out, live *unstructured.Unstructured) error {
	out.SetUID(live.GetUID())
	out.SetCreationTimestamp(live.GetCreationTimestamp())
	out.SetDeletionTimestamp(live.GetDeletionTimestamp())
	out.SetDeletionGracePeriodSeconds(live.GetDeletionGracePeriodSeconds())
	out.SetGeneration(live.GetGeneration())
	if !reflect.DeepEqual(content(out, t.hasStatus(gvk)), content(live, t.hasStatus(gvk))) {
		out.SetGeneration(live.GetGeneration() + 1)
	}
	if live.GetDeletionTimestamp() != nil {
		var added []string
		for _, f := range out.GetFinalizers() {
			if !slices.Contains(live.GetFinalizers(), f) {
				added = append(added, f)
			}
		}
		if len(added) > 0 {
			return apierrors.NewInvalid(gvk.GroupKind(), out.GetName(), field.ErrorList{
				field.Forbidden(field.NewPath("metadata", "finalizers"), fmt.Sprintf("no new finalizers can be added if the object is being deleted, found new finalizers %q", added)),
			})
		}
	}
	return nil
}

// content returns an object's content that its generation tracks: all but
// its metadata, and its status, if its kind has a status subresource.
func content(u *unstructured.Unstructured, statusSubresource bool) map[string]any {
	out := map[string]any{}
	for k, v := range u.Object {
		switch {
		case k == "metadata", k == "apiVersion", k == "kind":
		case k == "status" && statusSubresource:
		default:
			out[k] = v
		}
	}
	return out
}

// split returns what a write of a subresource, or "" the main resource,
// holds of an object whose kind has subresources of its own type, each
// writing only its fields: of such a subresource, the object held with its
// fields written; of the main resource, or another subresource, the object
// written with the fields of every such subresource held, or without them
// if it's new. The managed fields are the write's.
func (t *managedTracker) split(gvk schema.GroupVersionKind, w, l *unstructured.Unstructured, exists bool, sub string) *unstructured.Unstructured {
	written := t.written(gvk)
	if p, ok := written[sub]; ok {
		to := l.DeepCopy()
		to.SetManagedFields(w.GetManagedFields())
		copyField(to, w, p, true)
		return to
	}
	for _, p := range written {
		copyField(w, l, p, exists)
	}
	return w
}

// copyField sets the field at a path of an object to another's, or, if the
// other has none, or from isn't to be copied, removes it.
func copyField(to, from *unstructured.Unstructured, p []string, copied bool) {
	if v, ok, _ := unstructured.NestedFieldNoCopy(from.Object, p...); ok && copied {
		_ = unstructured.SetNestedField(to.Object, runtime.DeepCopyJSONValue(v), p...)
		return
	}
	unstructured.RemoveNestedField(to.Object, p...)
}

// view is the managed tracker, for requests of a subresource, or "" the
// main resource, as the fake's reaction calls it.
type view struct {
	*managedTracker
	sub string
}

func (v view) Create(gvr schema.GroupVersionResource, obj runtime.Object, ns string, opts ...metav1.CreateOptions) error {
	_, _, err := v.create(gvr, obj, ns, optional(opts))
	return err
}

func (v view) Update(gvr schema.GroupVersionResource, obj runtime.Object, ns string, opts ...metav1.UpdateOptions) error {
	_, _, err := v.update(gvr, obj, ns, optional(opts))
	return err
}

// Patch holds an object a patch made of the held object.
func (v view) Patch(gvr schema.GroupVersionResource, patched runtime.Object, ns string, opts ...metav1.PatchOptions) error {
	out, _, err := v.patched(gvr, patched, ns, optional(opts))
	if err != nil {
		return err
	}
	if u, ok := patched.(*unstructured.Unstructured); ok {
		u.Object = out.DeepCopy().Object
	}
	return nil
}

// Apply applies an apply configuration over the held object, or a new one.
func (v view) Apply(gvr schema.GroupVersionResource, applyConfiguration runtime.Object, ns string, opts ...metav1.PatchOptions) error {
	_, _, err := v.apply(gvr, applyConfiguration, ns, optional(opts))
	return err
}

// Delete deletes an object, as the API server does: see [managedTracker.delete].
func (v view) Delete(gvr schema.GroupVersionResource, ns, name string, opts ...metav1.DeleteOptions) error {
	return v.delete(gvr, ns, name, optional(opts))
}

func isDryRun(dryRun []string) bool { return slices.Contains(dryRun, metav1.DryRunAll) }

// normalize decodes an unstructured object's content again as an API
// server's JSON decodes, integers as int64, as the fake's reactions decode
// some requests, such as an apply's, with encoding/json, as float64.
func normalize(obj runtime.Object) error {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return nil
	}
	data, err := u.MarshalJSON()
	if err != nil {
		return err
	}
	fresh := &unstructured.Unstructured{}
	if err := fresh.UnmarshalJSON(data); err != nil {
		return err
	}
	u.Object = fresh.Object
	return nil
}

// defines serves the kinds of a custom resource definition a request
// wrote, or no longer serves those of one it deleted.
func (t *managedTracker) defines(action clienttesting.Action) error {
	if action.GetResource() != crdGVR {
		return nil
	}
	switch action.GetVerb() {
	case "create", "update", "patch", "delete":
		if name := nameOf(action); name != "" {
			return t.define(name)
		}
	case "deletecollection":
		t.rmu.RLock()
		names := slices.Collect(maps.Keys(t.defined))
		t.rmu.RUnlock()
		for _, name := range names {
			if err := t.define(name); err != nil {
				return err
			}
		}
	}
	return nil
}
