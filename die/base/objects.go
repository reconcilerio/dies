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

package base

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	"reconciler.io/dies/v2/die/internal/core"
)

// Object dies are used where Kubernetes libraries expect objects: a die of a
// type with type metadata is a runtime.Object, and one with object metadata
// is also a metav1.Object and a metav1.ObjectMetaAccessor. As the rest of a
// die's methods, theirs are declared by the die, over the functions here.
//
// Lists are not dies of their own, but lists of dies: see List.

// DieTyped is a die of any type with type metadata, immutable or mutable: a
// [Die] that is a [runtime.Object], as a typed die's methods make it.
// die.DieTypedOf and die.DieTypedMutOf have the rest, for generic code.
type DieTyped interface {
	Die
	runtime.Object
}

// DieObject is an object die of any type, immutable or mutable: a [DieTyped]
// that is a [metav1.Object], as an object die's methods make it.
// die.DieObjectOf and die.DieObjectMutOf have the rest, for generic code.
type DieObject interface {
	DieTyped
	metav1.Object
	metav1.ObjectMetaAccessor
}

func metadata(field string) Path { return Path{core.FieldStep("metadata"), core.FieldStep(field)} }

// ObjectKindOf returns the apiVersion and kind of a die with type metadata,
// which can't be set on an immutable die.
func ObjectKindOf(d any) schema.ObjectKind {
	r := mustRef(d)
	return &core.ObjectKind{H: r.H, At: r.At, ReadOnly: !IsMutable(d)}
}

// Metadata is the object metadata of a die, with the methods an object die
// declares to be a metav1.Object. Its setters return nothing, so they change
// the die in place: a mutable die's do, and an immutable die's panic with
// ErrImmutable rather than lose the change.
type Metadata struct{ d any }

// MetadataOf returns the object metadata of a die that has it.
func MetadataOf(d any) Metadata { return Metadata{d} }

var _ metav1.Object = Metadata{}

func getMeta[V any](m Metadata, field string) V {
	r := mustRef(m.d)
	return core.Must(core.GetAt[V](r.H, r.At, metadata(field)))
}

func setMeta[V any](m Metadata, method, field string, v V) {
	if !IsMutable(m.d) {
		panic(core.Errorf("die: %s: %w", method, core.ErrImmutable))
	}
	r := mustRef(m.d)
	core.Check(core.SetAt(r.H, r.At, method, metadata(field), v))
}

func (m Metadata) GetNamespace() string  { return getMeta[string](m, "namespace") }
func (m Metadata) SetNamespace(v string) { setMeta(m, "SetNamespace", "namespace", v) }

func (m Metadata) GetName() string  { return getMeta[string](m, "name") }
func (m Metadata) SetName(v string) { setMeta(m, "SetName", "name", v) }

func (m Metadata) GetGenerateName() string  { return getMeta[string](m, "generateName") }
func (m Metadata) SetGenerateName(v string) { setMeta(m, "SetGenerateName", "generateName", v) }

func (m Metadata) GetUID() types.UID  { return getMeta[types.UID](m, "uid") }
func (m Metadata) SetUID(v types.UID) { setMeta(m, "SetUID", "uid", v) }

func (m Metadata) GetResourceVersion() string { return getMeta[string](m, "resourceVersion") }
func (m Metadata) SetResourceVersion(v string) {
	setMeta(m, "SetResourceVersion", "resourceVersion", v)
}

func (m Metadata) GetGeneration() int64  { return getMeta[int64](m, "generation") }
func (m Metadata) SetGeneration(v int64) { setMeta(m, "SetGeneration", "generation", v) }

func (m Metadata) GetSelfLink() string  { return getMeta[string](m, "selfLink") }
func (m Metadata) SetSelfLink(v string) { setMeta(m, "SetSelfLink", "selfLink", v) }

func (m Metadata) GetCreationTimestamp() metav1.Time {
	return getMeta[metav1.Time](m, "creationTimestamp")
}
func (m Metadata) SetCreationTimestamp(v metav1.Time) {
	setMeta(m, "SetCreationTimestamp", "creationTimestamp", v)
}

func (m Metadata) GetDeletionTimestamp() *metav1.Time {
	return getMeta[*metav1.Time](m, "deletionTimestamp")
}
func (m Metadata) SetDeletionTimestamp(v *metav1.Time) {
	setMeta(m, "SetDeletionTimestamp", "deletionTimestamp", v)
}

func (m Metadata) GetDeletionGracePeriodSeconds() *int64 {
	return getMeta[*int64](m, "deletionGracePeriodSeconds")
}
func (m Metadata) SetDeletionGracePeriodSeconds(v *int64) {
	setMeta(m, "SetDeletionGracePeriodSeconds", "deletionGracePeriodSeconds", v)
}

func (m Metadata) GetLabels() map[string]string  { return getMeta[map[string]string](m, "labels") }
func (m Metadata) SetLabels(v map[string]string) { setMeta(m, "SetLabels", "labels", v) }

func (m Metadata) GetAnnotations() map[string]string {
	return getMeta[map[string]string](m, "annotations")
}
func (m Metadata) SetAnnotations(v map[string]string) { setMeta(m, "SetAnnotations", "annotations", v) }

func (m Metadata) GetFinalizers() []string  { return getMeta[[]string](m, "finalizers") }
func (m Metadata) SetFinalizers(v []string) { setMeta(m, "SetFinalizers", "finalizers", v) }

func (m Metadata) GetOwnerReferences() []metav1.OwnerReference {
	return getMeta[[]metav1.OwnerReference](m, "ownerReferences")
}
func (m Metadata) SetOwnerReferences(v []metav1.OwnerReference) {
	setMeta(m, "SetOwnerReferences", "ownerReferences", v)
}

func (m Metadata) GetManagedFields() []metav1.ManagedFieldsEntry {
	return getMeta[[]metav1.ManagedFieldsEntry](m, "managedFields")
}
func (m Metadata) SetManagedFields(v []metav1.ManagedFieldsEntry) {
	setMeta(m, "SetManagedFields", "managedFields", v)
}
