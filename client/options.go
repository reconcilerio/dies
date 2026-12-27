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
	"strconv"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/selection"
)

// Options are the API's own option types, with the kind of the request, and
// the namespace for the methods that don't name an object. An option is a
// value of a type that applies to the options of each method it is an
// option of, as controller-runtime's are.

type GetOption interface{ ApplyToGet(*GetOptions) }
type ListOption interface{ ApplyToList(*ListOptions) }
type CreateOption interface{ ApplyToCreate(*CreateOptions) }
type UpdateOption interface{ ApplyToUpdate(*UpdateOptions) }
type PatchOption interface{ ApplyToPatch(*PatchOptions) }
type DeleteOption interface{ ApplyToDelete(*DeleteOptions) }
type DeleteAllOfOption interface{ ApplyToDeleteAllOf(*DeleteAllOfOptions) }

// GetOptions are the options of a Get. They are an option themselves,
// which sets them all, for a client that passes on the options it collected.
type GetOptions struct {
	// GVK is the kind of the request, or empty for the client's.
	GVK schema.GroupVersionKind
	// MetadataOnly asks for the object's metadata only, as [MetadataOnly].
	MetadataOnly bool
	// Uncached reads from the API server, not a cache, as [Uncached].
	Uncached bool
	// NoDeepCopy reads a cache's own object, as [NoDeepCopy].
	NoDeepCopy bool
	metav1.GetOptions
}

func (o GetOptions) ApplyToGet(opts *GetOptions) { *opts = o }

// ListOptions are the options of List and Watch. They are an option
// themselves, which sets them all, for a client that passes on the options
// it collected.
type ListOptions struct {
	// GVK is the kind of the request, or empty for the client's.
	GVK schema.GroupVersionKind
	// Namespace is the namespace to list in, or all if empty.
	Namespace string
	// MetadataOnly asks for the objects' metadata only, as [MetadataOnly].
	MetadataOnly bool
	// Uncached reads from the API server, not a cache, as [Uncached].
	Uncached bool
	// NoDeepCopy reads a cache's own objects, as [NoDeepCopy].
	NoDeepCopy bool
	metav1.ListOptions
}

func (o ListOptions) ApplyToList(opts *ListOptions) { *opts = o }

// CreateOptions are the options of a Create.
type CreateOptions struct {
	// GVK is the kind of the request, or empty for the client's.
	GVK schema.GroupVersionKind
	metav1.CreateOptions
}

// UpdateOptions are the options of an Update.
type UpdateOptions struct {
	// GVK is the kind of the request, or empty for the client's.
	GVK schema.GroupVersionKind
	// RequireResourceVersion refuses an update of an object without a
	// resource version, as [RequireResourceVersion].
	RequireResourceVersion bool
	metav1.UpdateOptions
}

// PatchOptions are the options of a Patch or an Apply.
type PatchOptions struct {
	// GVK is the kind of the request, or empty for the client's.
	GVK schema.GroupVersionKind
	// OptimisticLock is the resource version the object must have, as
	// [OptimisticLock], which the client adds to the patch.
	OptimisticLock string
	metav1.PatchOptions
}

// DeleteOptions are the options of a Delete.
type DeleteOptions struct {
	// GVK is the kind of the request, or empty for the client's.
	GVK schema.GroupVersionKind
	metav1.DeleteOptions
}

// DeleteAllOfOptions are the options of DeleteAllOf.
type DeleteAllOfOptions struct {
	ListOptions
	metav1.DeleteOptions
}

// OfKind makes a request of a kind, rather than the client's, such as a
// client of unstructured objects reading objects of each of several kinds.
type OfKind schema.GroupVersionKind

func (o OfKind) ApplyToGet(opts *GetOptions)       { opts.GVK = schema.GroupVersionKind(o) }
func (o OfKind) ApplyToList(opts *ListOptions)     { opts.GVK = schema.GroupVersionKind(o) }
func (o OfKind) ApplyToCreate(opts *CreateOptions) { opts.GVK = schema.GroupVersionKind(o) }
func (o OfKind) ApplyToUpdate(opts *UpdateOptions) { opts.GVK = schema.GroupVersionKind(o) }
func (o OfKind) ApplyToPatch(opts *PatchOptions)   { opts.GVK = schema.GroupVersionKind(o) }
func (o OfKind) ApplyToDelete(opts *DeleteOptions) { opts.GVK = schema.GroupVersionKind(o) }
func (o OfKind) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	opts.GVK = schema.GroupVersionKind(o)
}

// InNamespace lists, watches or deletes the objects of a namespace.
type InNamespace string

func (o InNamespace) ApplyToList(opts *ListOptions) { opts.Namespace = string(o) }
func (o InNamespace) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	o.ApplyToList(&opts.ListOptions)
}

// The selector options each select by their requirements and those of the
// options before them: all of them must hold of an object.

// MatchingLabels lists, watches or deletes the objects with the labels. The
// API server refuses labels that aren't valid.
type MatchingLabels map[string]string

func (o MatchingLabels) ApplyToList(opts *ListOptions) {
	MatchingLabelsSelector{labels.SelectorFromSet(labels.Set(o))}.ApplyToList(opts)
}
func (o MatchingLabels) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	o.ApplyToList(&opts.ListOptions)
}

// HasLabels lists, watches or deletes the objects that have the labels, of
// any value. The API server refuses keys that aren't valid.
type HasLabels []string

func (o HasLabels) ApplyToList(opts *ListOptions) {
	for _, key := range o {
		// a key alone requires the label, of any value
		opts.LabelSelector = and(opts.LabelSelector, validKey(key))
	}
}
func (o HasLabels) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	o.ApplyToList(&opts.ListOptions)
}

// MatchingLabelsSelector lists, watches or deletes the objects a label
// selector selects.
type MatchingLabelsSelector struct{ labels.Selector }

func (o MatchingLabelsSelector) ApplyToList(opts *ListOptions) {
	reqs, selectable := o.Requirements()
	if !selectable {
		opts.LabelSelector = and(opts.LabelSelector, nothingLabels)
	}
	for _, r := range reqs {
		opts.LabelSelector = and(opts.LabelSelector, validRequirement(r))
	}
}
func (o MatchingLabelsSelector) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	o.ApplyToList(&opts.ListOptions)
}

// MatchingFields lists, watches or deletes the objects with the field
// values, of the fields the kind's resource selects by: metadata.name and
// metadata.namespace of every kind, and others of some, such as a pod's
// spec.nodeName.
type MatchingFields map[string]string

func (o MatchingFields) ApplyToList(opts *ListOptions) {
	opts.FieldSelector = and(opts.FieldSelector, fields.SelectorFromSet(fields.Set(o)).String())
}
func (o MatchingFields) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	o.ApplyToList(&opts.ListOptions)
}

// MatchingFieldsSelector lists, watches or deletes the objects a field
// selector selects.
type MatchingFieldsSelector struct{ fields.Selector }

func (o MatchingFieldsSelector) ApplyToList(opts *ListOptions) {
	sel := o.String()
	if sel == "" && !o.Empty() {
		sel = nothingFields
	}
	opts.FieldSelector = and(opts.FieldSelector, sel)
}
func (o MatchingFieldsSelector) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	o.ApplyToList(&opts.ListOptions)
}

// A selector of nothing, as labels.Nothing, which metav1.LabelSelectorAsSelector
// returns of a nil selector, has no requirements, and "" as its string, as one
// of everything does: a request of it would list, or delete, every object. It is
// sent as requirements no object meets.
const (
	nothingLabels = "reconciler.io/nothing,!reconciler.io/nothing"
	nothingFields = "metadata.name="
)

// A label selector's string has no escapes, so that a key or a value that isn't
// valid may read as other requirements, or as none: a value of "web,tier" as
// one of web, of objects that have a tier. It is sent quoted, which no key or
// value may be, so that the API server refuses it, as it does any other that
// isn't valid, rather than list, or delete, what wasn't asked for.

// validKey returns a label's key as a selector's string has it.
func validKey(key string) string {
	if _, err := labels.NewRequirement(key, selection.Exists, nil); err != nil {
		return strconv.Quote(key)
	}
	return key
}

// validRequirement returns a requirement of a label as a selector's string has
// it. One that isn't valid is of a set of labels, each of a value, as others
// are validated as they're made.
func validRequirement(r labels.Requirement) string {
	values := r.ValuesUnsorted()
	if _, err := labels.NewRequirement(r.Key(), r.Operator(), values); err != nil {
		return validKey(r.Key()) + "=" + strconv.Quote(strings.Join(values, ","))
	}
	return r.String()
}

// and returns a selector, of labels or fields, of the requirements of two:
// a selector's requirements are separated by commas, all of which must
// hold.
func and(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "," + b
}

// Limit lists at most a number of objects, with a continue token of the
// rest, which [Continue] lists. A cache lists them all.
type Limit int64

func (o Limit) ApplyToList(opts *ListOptions) { opts.Limit = int64(o) }
func (o Limit) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	o.ApplyToList(&opts.ListOptions)
}

// Continue lists the objects after those of the list whose continue token
// it is, of a [Limit]. A cache doesn't serve it.
type Continue string

func (o Continue) ApplyToList(opts *ListOptions) { opts.Continue = string(o) }

// ResourceVersion reads an object, or lists objects, as of a resource
// version, which [ResourceVersionMatch] says how to match; "0" is any. A
// watch watches from it. A cache serves only "" and "0".
type ResourceVersion string

func (o ResourceVersion) ApplyToGet(opts *GetOptions)   { opts.ResourceVersion = string(o) }
func (o ResourceVersion) ApplyToList(opts *ListOptions) { opts.ResourceVersion = string(o) }

// ResourceVersionMatch is how a list matches its [ResourceVersion]:
// metav1.ResourceVersionMatchNotOlderThan or
// metav1.ResourceVersionMatchExact, which a cache doesn't serve.
type ResourceVersionMatch metav1.ResourceVersionMatch

func (o ResourceVersionMatch) ApplyToList(opts *ListOptions) {
	opts.ResourceVersionMatch = metav1.ResourceVersionMatch(o)
}

// TimeoutSeconds ends a list or watch after a number of seconds.
type TimeoutSeconds int64

func (o TimeoutSeconds) ApplyToList(opts *ListOptions) {
	t := int64(o)
	opts.TimeoutSeconds = &t
}

// GracePeriodSeconds is how long a deleted object has to stop, such as a
// pod's containers, before it is deleted; 0 deletes it at once.
type GracePeriodSeconds int64

func (o GracePeriodSeconds) ApplyToDelete(opts *DeleteOptions) {
	s := int64(o)
	opts.GracePeriodSeconds = &s
}
func (o GracePeriodSeconds) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	s := int64(o)
	opts.GracePeriodSeconds = &s
}

// FieldValidation is how the server treats the fields of a write it
// doesn't know, or that are duplicated: [FieldValidationStrict] refuses
// the write, [FieldValidationWarn] warns of them, which the client logs,
// and [FieldValidationIgnore] drops them.
type FieldValidation string

const (
	FieldValidationIgnore FieldValidation = "Ignore"
	FieldValidationWarn   FieldValidation = "Warn"
	FieldValidationStrict FieldValidation = "Strict"
)

func (o FieldValidation) ApplyToCreate(opts *CreateOptions) { opts.FieldValidation = string(o) }
func (o FieldValidation) ApplyToUpdate(opts *UpdateOptions) { opts.FieldValidation = string(o) }
func (o FieldValidation) ApplyToPatch(opts *PatchOptions)   { opts.FieldValidation = string(o) }

// RequireResourceVersion refuses an update of an object without a resource
// version, before it is sent: an update of one would replace the object
// held whatever it is, as of an object made from a blank, rather than
// read. An update of one with a resource version conflicts if the object
// has changed since, as every update does.
var RequireResourceVersion = requireResourceVersion{}

type requireResourceVersion struct{}

func (requireResourceVersion) ApplyToUpdate(opts *UpdateOptions) { opts.RequireResourceVersion = true }

// OptimisticLock makes a patch or an apply conditional on the object's
// resource version, as an update is: it conflicts if the object has
// changed since. The client adds the resource version to the patch, as a
// test of a JSON patch, or else as the patch's
// metadata.resourceVersion.
type OptimisticLock string

func (o OptimisticLock) ApplyToPatch(opts *PatchOptions) { opts.OptimisticLock = string(o) }

// OptimisticLockOf returns the optimistic lock of an object as it was read,
// so that a patch of it conflicts if it has changed since:
//
//	pod, err = pods.Patch(ctx, client.KeyOf(pod), client.Intent(pod), client.OptimisticLockOf(pod))
func OptimisticLockOf(obj Object) OptimisticLock {
	return OptimisticLock(obj.GetResourceVersion())
}

// FieldOwner is the field manager of a write. Apply requires one.
type FieldOwner string

func (o FieldOwner) ApplyToCreate(opts *CreateOptions) { opts.FieldManager = string(o) }
func (o FieldOwner) ApplyToUpdate(opts *UpdateOptions) { opts.FieldManager = string(o) }
func (o FieldOwner) ApplyToPatch(opts *PatchOptions)   { opts.FieldManager = string(o) }

// ForceOwnership takes ownership of the fields an apply sets, from other
// managers.
var ForceOwnership = forceOwnership{}

type forceOwnership struct{}

func (forceOwnership) ApplyToPatch(opts *PatchOptions) {
	force := true
	opts.Force = &force
}

// MetadataOnly reads objects' metadata only: each is an unstructured
// object of its kind's apiVersion and kind, with only its metadata, as a
// metadata informer holds them. A typed client of
// *metav1.PartialObjectMetadata, or of its die, reads them so, without it,
// its lists a generic list of them: lists.List[*PartialObjectMetadataDie].
var MetadataOnly = metadataOnly{}

type metadataOnly struct{}

func (metadataOnly) ApplyToGet(opts *GetOptions)   { opts.MetadataOnly = true }
func (metadataOnly) ApplyToList(opts *ListOptions) { opts.MetadataOnly = true }

// Uncached reads from the API server, rather than the cache of a client
// that has one, such as reconciler.io/dies/client/v2/cache's, for a
// read that must be current. A client without a cache ignores it.
var Uncached = uncached{}

type uncached struct{}

func (uncached) ApplyToGet(opts *GetOptions)   { opts.Uncached = true }
func (uncached) ApplyToList(opts *ListOptions) { opts.Uncached = true }

// NoDeepCopy reads a cache's own objects, rather than copies of them, from
// a client with a cache, such as reconciler.io/dies/client/v2/cache's,
// sparing a copy of each. The objects are shared with the cache and every
// other reader of them: they must never be changed. A typed client of a Go
// type or a die converts the object, which copies it, so only a client of
// unstructured objects shares them. A client without a cache ignores it.
var NoDeepCopy = noDeepCopy{}

type noDeepCopy struct{}

func (noDeepCopy) ApplyToGet(opts *GetOptions)   { opts.NoDeepCopy = true }
func (noDeepCopy) ApplyToList(opts *ListOptions) { opts.NoDeepCopy = true }

// DryRunAll makes a write a dry run: it is validated but not persisted.
var DryRunAll = dryRunAll{}

type dryRunAll struct{}

func (dryRunAll) ApplyToCreate(opts *CreateOptions) { opts.DryRun = []string{metav1.DryRunAll} }
func (dryRunAll) ApplyToUpdate(opts *UpdateOptions) { opts.DryRun = []string{metav1.DryRunAll} }
func (dryRunAll) ApplyToPatch(opts *PatchOptions)   { opts.DryRun = []string{metav1.DryRunAll} }
func (dryRunAll) ApplyToDelete(opts *DeleteOptions) { opts.DryRun = []string{metav1.DryRunAll} }
func (dryRunAll) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	opts.DryRun = []string{metav1.DryRunAll}
}

// Preconditions are what must hold of an object for a delete to delete it:
// its uid, and its resource version, if set. A delete of an object they
// don't hold of conflicts.
type Preconditions metav1.Preconditions

func (o Preconditions) ApplyToDelete(opts *DeleteOptions) {
	p := metav1.Preconditions(o)
	opts.Preconditions = &p
}
func (o Preconditions) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	p := metav1.Preconditions(o)
	opts.Preconditions = &p
}

// PreconditionsOf returns the preconditions of an object as it was read: its
// uid and resource version, so that a delete of it conflicts if it has been
// replaced or changed since:
//
//	err := pods.Delete(ctx, client.KeyOf(pod), client.PreconditionsOf(pod))
func PreconditionsOf(obj Object) Preconditions {
	uid, rv := obj.GetUID(), obj.GetResourceVersion()
	return Preconditions{UID: &uid, ResourceVersion: &rv}
}

// PropagationPolicy is how a delete deletes the object's dependents.
type PropagationPolicy metav1.DeletionPropagation

func (o PropagationPolicy) ApplyToDelete(opts *DeleteOptions) {
	p := metav1.DeletionPropagation(o)
	opts.PropagationPolicy = &p
}
func (o PropagationPolicy) ApplyToDeleteAllOf(opts *DeleteAllOfOptions) {
	p := metav1.DeletionPropagation(o)
	opts.PropagationPolicy = &p
}

// The functions below collect options into the options of a request, for
// implementations of the client. Options later override those before.

// ApplyGetOptions returns the options of a Get.
func ApplyGetOptions(opts ...GetOption) GetOptions {
	var o GetOptions
	for _, opt := range opts {
		opt.ApplyToGet(&o)
	}
	return o
}

// ApplyListOptions returns the options of a List or a Watch.
func ApplyListOptions(opts ...ListOption) ListOptions {
	var o ListOptions
	for _, opt := range opts {
		opt.ApplyToList(&o)
	}
	return o
}

// ApplyCreateOptions returns the options of a Create.
func ApplyCreateOptions(opts ...CreateOption) CreateOptions {
	var o CreateOptions
	for _, opt := range opts {
		opt.ApplyToCreate(&o)
	}
	return o
}

// ApplyUpdateOptions returns the options of an Update.
func ApplyUpdateOptions(opts ...UpdateOption) UpdateOptions {
	var o UpdateOptions
	for _, opt := range opts {
		opt.ApplyToUpdate(&o)
	}
	return o
}

// ApplyPatchOptions returns the options of a Patch or an Apply.
func ApplyPatchOptions(opts ...PatchOption) PatchOptions {
	var o PatchOptions
	for _, opt := range opts {
		opt.ApplyToPatch(&o)
	}
	return o
}

// ApplyDeleteOptions returns the options of a Delete.
func ApplyDeleteOptions(opts ...DeleteOption) DeleteOptions {
	var o DeleteOptions
	for _, opt := range opts {
		opt.ApplyToDelete(&o)
	}
	return o
}

// ApplyDeleteAllOfOptions returns the options of a DeleteAllOf.
func ApplyDeleteAllOfOptions(opts ...DeleteAllOfOption) DeleteAllOfOptions {
	var o DeleteAllOfOptions
	for _, opt := range opts {
		opt.ApplyToDeleteAllOf(&o)
	}
	return o
}
