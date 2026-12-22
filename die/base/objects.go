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

// Dies for top-level objects embed one of these instead of DieBase or
// DieMutBase, so that they can be used where Kubernetes libraries expect
// objects:
//
//   - DieTypedBase and DieTypedMutBase implement runtime.Object, with the
//     DeepCopyObject the die declares, as it returns a die of its own type
//   - DieObjectBase and DieObjectMutBase also implement metav1.Object and
//     metav1.ObjectMetaAccessor, through the object's metadata
//
// Lists are not dies of their own, but lists of dies: see List.
//
// Their setters return nothing, so they change a die in place: a mutable
// die's do, and an immutable die's panic with ErrImmutable rather than lose
// the change.

// DieTyped is a die of any type with type metadata, immutable or mutable: a
// [Die] that is a [runtime.Object], as a typed die's base makes it.
// die.DieTypedOf and die.DieTypedMutOf have the rest, for generic code.
type DieTyped interface {
	Die
	runtime.Object
}

// DieObject is an object die of any type, immutable or mutable: a [DieTyped]
// that is a [metav1.Object], as an object die's base makes it.
// die.DieObjectOf and die.DieObjectMutOf have the rest, for generic code.
type DieObject interface {
	DieTyped
	metav1.Object
	metav1.ObjectMetaAccessor
}

func immutable(method string) error { return core.Errorf("die: %s: %w", method, core.ErrImmutable) }

func metadata(field string) Path { return Path{core.FieldStep("metadata"), core.FieldStep(field)} }

// DieTypedBase is the base of an immutable die for a type with type
// metadata. As with [DieBase], P is the pointer type of the die's value, and X
// of its other die: the mutable die of an immutable one's base, and the
// immutable die of a mutable one's.
type DieTypedBase[P, X any] struct {
	DieBase[P, X]
}

// DieTypedMutBase is the base of a mutable die for a type with type
// metadata.
type DieTypedMutBase[P, X any] struct {
	DieMutBase[P, X]
}

// GetObjectKind returns the die's apiVersion and kind, which can't be set.
func (b *DieTypedBase[P, X]) GetObjectKind() schema.ObjectKind {
	return &core.ObjectKind{H: hold[P](&b.state), At: b.at, ReadOnly: true}
}

// GetObjectKind returns the die's apiVersion and kind.
func (b *DieTypedMutBase[P, X]) GetObjectKind() schema.ObjectKind {
	return &core.ObjectKind{H: hold[P](&b.state), At: b.at}
}

// DieObjectBase is the base of an immutable die for an object with object
// metadata.
type DieObjectBase[P, X any] struct {
	DieTypedBase[P, X]
}

// DieObjectMutBase is the base of a mutable die for an object with object
// metadata.
type DieObjectMutBase[P, X any] struct {
	DieTypedMutBase[P, X]
}

var (
	_ metav1.Object             = (*DieObjectBase[*struct{}, *struct{}])(nil)
	_ metav1.ObjectMetaAccessor = (*DieObjectBase[*struct{}, *struct{}])(nil)
	_ metav1.Object             = (*DieObjectMutBase[*struct{}, *struct{}])(nil)
	_ metav1.ObjectMetaAccessor = (*DieObjectMutBase[*struct{}, *struct{}])(nil)
)

// The metav1.Object methods of immutable object dies, whose setters panic.

func (b *DieObjectBase[P, X]) GetObjectMeta() metav1.Object { return b }

func (b *DieObjectBase[P, X]) GetNamespace() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("namespace")))
}
func (b *DieObjectBase[P, X]) SetNamespace(string) { panic(immutable("SetNamespace")) }

func (b *DieObjectBase[P, X]) GetName() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("name")))
}
func (b *DieObjectBase[P, X]) SetName(string) { panic(immutable("SetName")) }

func (b *DieObjectBase[P, X]) GetGenerateName() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("generateName")))
}
func (b *DieObjectBase[P, X]) SetGenerateName(string) { panic(immutable("SetGenerateName")) }

func (b *DieObjectBase[P, X]) GetUID() types.UID {
	return core.Must(core.GetAt[types.UID](hold[P](&b.state), b.at, metadata("uid")))
}
func (b *DieObjectBase[P, X]) SetUID(types.UID) { panic(immutable("SetUID")) }

func (b *DieObjectBase[P, X]) GetResourceVersion() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("resourceVersion")))
}
func (b *DieObjectBase[P, X]) SetResourceVersion(string) { panic(immutable("SetResourceVersion")) }

func (b *DieObjectBase[P, X]) GetGeneration() int64 {
	return core.Must(core.GetAt[int64](hold[P](&b.state), b.at, metadata("generation")))
}
func (b *DieObjectBase[P, X]) SetGeneration(int64) { panic(immutable("SetGeneration")) }

func (b *DieObjectBase[P, X]) GetSelfLink() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("selfLink")))
}
func (b *DieObjectBase[P, X]) SetSelfLink(string) { panic(immutable("SetSelfLink")) }

func (b *DieObjectBase[P, X]) GetCreationTimestamp() metav1.Time {
	return core.Must(core.GetAt[metav1.Time](hold[P](&b.state), b.at, metadata("creationTimestamp")))
}
func (b *DieObjectBase[P, X]) SetCreationTimestamp(metav1.Time) {
	panic(immutable("SetCreationTimestamp"))
}

func (b *DieObjectBase[P, X]) GetDeletionTimestamp() *metav1.Time {
	return core.Must(core.GetAt[*metav1.Time](hold[P](&b.state), b.at, metadata("deletionTimestamp")))
}
func (b *DieObjectBase[P, X]) SetDeletionTimestamp(*metav1.Time) {
	panic(immutable("SetDeletionTimestamp"))
}

func (b *DieObjectBase[P, X]) GetDeletionGracePeriodSeconds() *int64 {
	return core.Must(core.GetAt[*int64](hold[P](&b.state), b.at, metadata("deletionGracePeriodSeconds")))
}
func (b *DieObjectBase[P, X]) SetDeletionGracePeriodSeconds(*int64) {
	panic(immutable("SetDeletionGracePeriodSeconds"))
}

func (b *DieObjectBase[P, X]) GetLabels() map[string]string {
	return core.Must(core.GetAt[map[string]string](hold[P](&b.state), b.at, metadata("labels")))
}
func (b *DieObjectBase[P, X]) SetLabels(map[string]string) { panic(immutable("SetLabels")) }

func (b *DieObjectBase[P, X]) GetAnnotations() map[string]string {
	return core.Must(core.GetAt[map[string]string](hold[P](&b.state), b.at, metadata("annotations")))
}
func (b *DieObjectBase[P, X]) SetAnnotations(map[string]string) {
	panic(immutable("SetAnnotations"))
}

func (b *DieObjectBase[P, X]) GetFinalizers() []string {
	return core.Must(core.GetAt[[]string](hold[P](&b.state), b.at, metadata("finalizers")))
}
func (b *DieObjectBase[P, X]) SetFinalizers([]string) { panic(immutable("SetFinalizers")) }

func (b *DieObjectBase[P, X]) GetOwnerReferences() []metav1.OwnerReference {
	return core.Must(core.GetAt[[]metav1.OwnerReference](hold[P](&b.state), b.at, metadata("ownerReferences")))
}
func (b *DieObjectBase[P, X]) SetOwnerReferences([]metav1.OwnerReference) {
	panic(immutable("SetOwnerReferences"))
}

func (b *DieObjectBase[P, X]) GetManagedFields() []metav1.ManagedFieldsEntry {
	return core.Must(core.GetAt[[]metav1.ManagedFieldsEntry](hold[P](&b.state), b.at, metadata("managedFields")))
}
func (b *DieObjectBase[P, X]) SetManagedFields([]metav1.ManagedFieldsEntry) {
	panic(immutable("SetManagedFields"))
}

// The metav1.Object methods of mutable object dies.

func (b *DieObjectMutBase[P, X]) GetObjectMeta() metav1.Object { return b }

func (b *DieObjectMutBase[P, X]) GetNamespace() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("namespace")))
}
func (b *DieObjectMutBase[P, X]) SetNamespace(namespace string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetNamespace", metadata("namespace"), namespace))
}

func (b *DieObjectMutBase[P, X]) GetName() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("name")))
}
func (b *DieObjectMutBase[P, X]) SetName(name string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetName", metadata("name"), name))
}

func (b *DieObjectMutBase[P, X]) GetGenerateName() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("generateName")))
}
func (b *DieObjectMutBase[P, X]) SetGenerateName(name string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetGenerateName", metadata("generateName"), name))
}

func (b *DieObjectMutBase[P, X]) GetUID() types.UID {
	return core.Must(core.GetAt[types.UID](hold[P](&b.state), b.at, metadata("uid")))
}
func (b *DieObjectMutBase[P, X]) SetUID(uid types.UID) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetUID", metadata("uid"), uid))
}

func (b *DieObjectMutBase[P, X]) GetResourceVersion() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("resourceVersion")))
}
func (b *DieObjectMutBase[P, X]) SetResourceVersion(version string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetResourceVersion", metadata("resourceVersion"), version))
}

func (b *DieObjectMutBase[P, X]) GetGeneration() int64 {
	return core.Must(core.GetAt[int64](hold[P](&b.state), b.at, metadata("generation")))
}
func (b *DieObjectMutBase[P, X]) SetGeneration(generation int64) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetGeneration", metadata("generation"), generation))
}

func (b *DieObjectMutBase[P, X]) GetSelfLink() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("selfLink")))
}
func (b *DieObjectMutBase[P, X]) SetSelfLink(selfLink string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetSelfLink", metadata("selfLink"), selfLink))
}

func (b *DieObjectMutBase[P, X]) GetCreationTimestamp() metav1.Time {
	return core.Must(core.GetAt[metav1.Time](hold[P](&b.state), b.at, metadata("creationTimestamp")))
}
func (b *DieObjectMutBase[P, X]) SetCreationTimestamp(timestamp metav1.Time) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetCreationTimestamp", metadata("creationTimestamp"), timestamp))
}

func (b *DieObjectMutBase[P, X]) GetDeletionTimestamp() *metav1.Time {
	return core.Must(core.GetAt[*metav1.Time](hold[P](&b.state), b.at, metadata("deletionTimestamp")))
}
func (b *DieObjectMutBase[P, X]) SetDeletionTimestamp(timestamp *metav1.Time) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetDeletionTimestamp", metadata("deletionTimestamp"), timestamp))
}

func (b *DieObjectMutBase[P, X]) GetDeletionGracePeriodSeconds() *int64 {
	return core.Must(core.GetAt[*int64](hold[P](&b.state), b.at, metadata("deletionGracePeriodSeconds")))
}
func (b *DieObjectMutBase[P, X]) SetDeletionGracePeriodSeconds(seconds *int64) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetDeletionGracePeriodSeconds", metadata("deletionGracePeriodSeconds"), seconds))
}

func (b *DieObjectMutBase[P, X]) GetLabels() map[string]string {
	return core.Must(core.GetAt[map[string]string](hold[P](&b.state), b.at, metadata("labels")))
}
func (b *DieObjectMutBase[P, X]) SetLabels(labels map[string]string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetLabels", metadata("labels"), labels))
}

func (b *DieObjectMutBase[P, X]) GetAnnotations() map[string]string {
	return core.Must(core.GetAt[map[string]string](hold[P](&b.state), b.at, metadata("annotations")))
}
func (b *DieObjectMutBase[P, X]) SetAnnotations(annotations map[string]string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetAnnotations", metadata("annotations"), annotations))
}

func (b *DieObjectMutBase[P, X]) GetFinalizers() []string {
	return core.Must(core.GetAt[[]string](hold[P](&b.state), b.at, metadata("finalizers")))
}
func (b *DieObjectMutBase[P, X]) SetFinalizers(finalizers []string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetFinalizers", metadata("finalizers"), finalizers))
}

func (b *DieObjectMutBase[P, X]) GetOwnerReferences() []metav1.OwnerReference {
	return core.Must(core.GetAt[[]metav1.OwnerReference](hold[P](&b.state), b.at, metadata("ownerReferences")))
}
func (b *DieObjectMutBase[P, X]) SetOwnerReferences(references []metav1.OwnerReference) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetOwnerReferences", metadata("ownerReferences"), references))
}

func (b *DieObjectMutBase[P, X]) GetManagedFields() []metav1.ManagedFieldsEntry {
	return core.Must(core.GetAt[[]metav1.ManagedFieldsEntry](hold[P](&b.state), b.at, metadata("managedFields")))
}
func (b *DieObjectMutBase[P, X]) SetManagedFields(managedFields []metav1.ManagedFieldsEntry) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetManagedFields", metadata("managedFields"), managedFields))
}
