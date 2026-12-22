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
//   - DieTypedBase and DieTypedMutBase implement runtime.Object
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
// metadata.
type DieTypedBase[P any, D dieP[P, D, M], M dieMutP[P, D, M]] struct {
	DieBase[P, D, M]
}

// DieTypedMutBase is the base of a mutable die for a type with type
// metadata.
type DieTypedMutBase[P any, D dieP[P, D, M], M dieMutP[P, D, M]] struct {
	DieMutBase[P, D, M]
}

var (
	_ runtime.Object = (*DieTypedBase[*struct{}, *typedCheck, *typedMutCheck])(nil)
	_ runtime.Object = (*DieTypedMutBase[*struct{}, *typedCheck, *typedMutCheck])(nil)
)

// AsTyped wraps the state of a die in a [DieTypedBase].
func AsTyped[P any, D dieP[P, D, M], M dieMutP[P, D, M]](b DieBase[P, D, M]) DieTypedBase[P, D, M] {
	return DieTypedBase[P, D, M]{DieBase: b}
}

// AsTypedMut wraps the state of a die in a [DieTypedMutBase].
func AsTypedMut[P any, D dieP[P, D, M], M dieMutP[P, D, M]](b DieMutBase[P, D, M]) DieTypedMutBase[P, D, M] {
	return DieTypedMutBase[P, D, M]{DieMutBase: b}
}

// GetObjectKind returns the die's apiVersion and kind, which can't be set.
func (b *DieTypedBase[P, D, M]) GetObjectKind() schema.ObjectKind {
	return &core.ObjectKind{H: hold[P](&b.state), At: b.at, ReadOnly: true}
}

// DeepCopyObject returns a copy of the die.
func (b *DieTypedBase[P, D, M]) DeepCopyObject() runtime.Object {
	return any(wrap[P, D, M](core.Must(ref[P](&b.state).CopyOf(false)), nil)).(runtime.Object)
}

// GetObjectKind returns the die's apiVersion and kind.
func (b *DieTypedMutBase[P, D, M]) GetObjectKind() schema.ObjectKind {
	return &core.ObjectKind{H: hold[P](&b.state), At: b.at}
}

// DeepCopyObject returns a copy of the die.
func (b *DieTypedMutBase[P, D, M]) DeepCopyObject() runtime.Object {
	return any(wrapMut[P, D, M](core.Must(ref[P](&b.state).CopyOf(true)), nil)).(runtime.Object)
}

// DieObjectBase is the base of an immutable die for an object with object
// metadata.
type DieObjectBase[P any, D dieP[P, D, M], M dieMutP[P, D, M]] struct {
	DieTypedBase[P, D, M]
}

// DieObjectMutBase is the base of a mutable die for an object with object
// metadata.
type DieObjectMutBase[P any, D dieP[P, D, M], M dieMutP[P, D, M]] struct {
	DieTypedMutBase[P, D, M]
}

var (
	_ DieObject = (*DieObjectBase[*struct{}, *objectCheck, *objectMutCheck])(nil)
	_ DieObject = (*DieObjectMutBase[*struct{}, *objectCheck, *objectMutCheck])(nil)
)

// AsObject wraps the state of a die in a [DieObjectBase].
func AsObject[P any, D dieP[P, D, M], M dieMutP[P, D, M]](b DieBase[P, D, M]) DieObjectBase[P, D, M] {
	return DieObjectBase[P, D, M]{DieTypedBase: AsTyped(b)}
}

// AsObjectMut wraps the state of a die in a [DieObjectMutBase].
func AsObjectMut[P any, D dieP[P, D, M], M dieMutP[P, D, M]](b DieMutBase[P, D, M]) DieObjectMutBase[P, D, M] {
	return DieObjectMutBase[P, D, M]{DieTypedMutBase: AsTypedMut(b)}
}

// The metav1.Object methods of immutable object dies, whose setters panic.

func (b *DieObjectBase[P, D, M]) GetObjectMeta() metav1.Object { return b }

func (b *DieObjectBase[P, D, M]) GetNamespace() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("namespace")))
}
func (b *DieObjectBase[P, D, M]) SetNamespace(string) { panic(immutable("SetNamespace")) }

func (b *DieObjectBase[P, D, M]) GetName() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("name")))
}
func (b *DieObjectBase[P, D, M]) SetName(string) { panic(immutable("SetName")) }

func (b *DieObjectBase[P, D, M]) GetGenerateName() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("generateName")))
}
func (b *DieObjectBase[P, D, M]) SetGenerateName(string) { panic(immutable("SetGenerateName")) }

func (b *DieObjectBase[P, D, M]) GetUID() types.UID {
	return core.Must(core.GetAt[types.UID](hold[P](&b.state), b.at, metadata("uid")))
}
func (b *DieObjectBase[P, D, M]) SetUID(types.UID) { panic(immutable("SetUID")) }

func (b *DieObjectBase[P, D, M]) GetResourceVersion() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("resourceVersion")))
}
func (b *DieObjectBase[P, D, M]) SetResourceVersion(string) { panic(immutable("SetResourceVersion")) }

func (b *DieObjectBase[P, D, M]) GetGeneration() int64 {
	return core.Must(core.GetAt[int64](hold[P](&b.state), b.at, metadata("generation")))
}
func (b *DieObjectBase[P, D, M]) SetGeneration(int64) { panic(immutable("SetGeneration")) }

func (b *DieObjectBase[P, D, M]) GetSelfLink() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("selfLink")))
}
func (b *DieObjectBase[P, D, M]) SetSelfLink(string) { panic(immutable("SetSelfLink")) }

func (b *DieObjectBase[P, D, M]) GetCreationTimestamp() metav1.Time {
	return core.Must(core.GetAt[metav1.Time](hold[P](&b.state), b.at, metadata("creationTimestamp")))
}
func (b *DieObjectBase[P, D, M]) SetCreationTimestamp(metav1.Time) {
	panic(immutable("SetCreationTimestamp"))
}

func (b *DieObjectBase[P, D, M]) GetDeletionTimestamp() *metav1.Time {
	return core.Must(core.GetAt[*metav1.Time](hold[P](&b.state), b.at, metadata("deletionTimestamp")))
}
func (b *DieObjectBase[P, D, M]) SetDeletionTimestamp(*metav1.Time) {
	panic(immutable("SetDeletionTimestamp"))
}

func (b *DieObjectBase[P, D, M]) GetDeletionGracePeriodSeconds() *int64 {
	return core.Must(core.GetAt[*int64](hold[P](&b.state), b.at, metadata("deletionGracePeriodSeconds")))
}
func (b *DieObjectBase[P, D, M]) SetDeletionGracePeriodSeconds(*int64) {
	panic(immutable("SetDeletionGracePeriodSeconds"))
}

func (b *DieObjectBase[P, D, M]) GetLabels() map[string]string {
	return core.Must(core.GetAt[map[string]string](hold[P](&b.state), b.at, metadata("labels")))
}
func (b *DieObjectBase[P, D, M]) SetLabels(map[string]string) { panic(immutable("SetLabels")) }

func (b *DieObjectBase[P, D, M]) GetAnnotations() map[string]string {
	return core.Must(core.GetAt[map[string]string](hold[P](&b.state), b.at, metadata("annotations")))
}
func (b *DieObjectBase[P, D, M]) SetAnnotations(map[string]string) {
	panic(immutable("SetAnnotations"))
}

func (b *DieObjectBase[P, D, M]) GetFinalizers() []string {
	return core.Must(core.GetAt[[]string](hold[P](&b.state), b.at, metadata("finalizers")))
}
func (b *DieObjectBase[P, D, M]) SetFinalizers([]string) { panic(immutable("SetFinalizers")) }

func (b *DieObjectBase[P, D, M]) GetOwnerReferences() []metav1.OwnerReference {
	return core.Must(core.GetAt[[]metav1.OwnerReference](hold[P](&b.state), b.at, metadata("ownerReferences")))
}
func (b *DieObjectBase[P, D, M]) SetOwnerReferences([]metav1.OwnerReference) {
	panic(immutable("SetOwnerReferences"))
}

func (b *DieObjectBase[P, D, M]) GetManagedFields() []metav1.ManagedFieldsEntry {
	return core.Must(core.GetAt[[]metav1.ManagedFieldsEntry](hold[P](&b.state), b.at, metadata("managedFields")))
}
func (b *DieObjectBase[P, D, M]) SetManagedFields([]metav1.ManagedFieldsEntry) {
	panic(immutable("SetManagedFields"))
}

// The metav1.Object methods of mutable object dies.

func (b *DieObjectMutBase[P, D, M]) GetObjectMeta() metav1.Object { return b }

func (b *DieObjectMutBase[P, D, M]) GetNamespace() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("namespace")))
}
func (b *DieObjectMutBase[P, D, M]) SetNamespace(namespace string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetNamespace", metadata("namespace"), namespace))
}

func (b *DieObjectMutBase[P, D, M]) GetName() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("name")))
}
func (b *DieObjectMutBase[P, D, M]) SetName(name string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetName", metadata("name"), name))
}

func (b *DieObjectMutBase[P, D, M]) GetGenerateName() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("generateName")))
}
func (b *DieObjectMutBase[P, D, M]) SetGenerateName(name string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetGenerateName", metadata("generateName"), name))
}

func (b *DieObjectMutBase[P, D, M]) GetUID() types.UID {
	return core.Must(core.GetAt[types.UID](hold[P](&b.state), b.at, metadata("uid")))
}
func (b *DieObjectMutBase[P, D, M]) SetUID(uid types.UID) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetUID", metadata("uid"), uid))
}

func (b *DieObjectMutBase[P, D, M]) GetResourceVersion() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("resourceVersion")))
}
func (b *DieObjectMutBase[P, D, M]) SetResourceVersion(version string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetResourceVersion", metadata("resourceVersion"), version))
}

func (b *DieObjectMutBase[P, D, M]) GetGeneration() int64 {
	return core.Must(core.GetAt[int64](hold[P](&b.state), b.at, metadata("generation")))
}
func (b *DieObjectMutBase[P, D, M]) SetGeneration(generation int64) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetGeneration", metadata("generation"), generation))
}

func (b *DieObjectMutBase[P, D, M]) GetSelfLink() string {
	return core.Must(core.GetAt[string](hold[P](&b.state), b.at, metadata("selfLink")))
}
func (b *DieObjectMutBase[P, D, M]) SetSelfLink(selfLink string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetSelfLink", metadata("selfLink"), selfLink))
}

func (b *DieObjectMutBase[P, D, M]) GetCreationTimestamp() metav1.Time {
	return core.Must(core.GetAt[metav1.Time](hold[P](&b.state), b.at, metadata("creationTimestamp")))
}
func (b *DieObjectMutBase[P, D, M]) SetCreationTimestamp(timestamp metav1.Time) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetCreationTimestamp", metadata("creationTimestamp"), timestamp))
}

func (b *DieObjectMutBase[P, D, M]) GetDeletionTimestamp() *metav1.Time {
	return core.Must(core.GetAt[*metav1.Time](hold[P](&b.state), b.at, metadata("deletionTimestamp")))
}
func (b *DieObjectMutBase[P, D, M]) SetDeletionTimestamp(timestamp *metav1.Time) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetDeletionTimestamp", metadata("deletionTimestamp"), timestamp))
}

func (b *DieObjectMutBase[P, D, M]) GetDeletionGracePeriodSeconds() *int64 {
	return core.Must(core.GetAt[*int64](hold[P](&b.state), b.at, metadata("deletionGracePeriodSeconds")))
}
func (b *DieObjectMutBase[P, D, M]) SetDeletionGracePeriodSeconds(seconds *int64) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetDeletionGracePeriodSeconds", metadata("deletionGracePeriodSeconds"), seconds))
}

func (b *DieObjectMutBase[P, D, M]) GetLabels() map[string]string {
	return core.Must(core.GetAt[map[string]string](hold[P](&b.state), b.at, metadata("labels")))
}
func (b *DieObjectMutBase[P, D, M]) SetLabels(labels map[string]string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetLabels", metadata("labels"), labels))
}

func (b *DieObjectMutBase[P, D, M]) GetAnnotations() map[string]string {
	return core.Must(core.GetAt[map[string]string](hold[P](&b.state), b.at, metadata("annotations")))
}
func (b *DieObjectMutBase[P, D, M]) SetAnnotations(annotations map[string]string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetAnnotations", metadata("annotations"), annotations))
}

func (b *DieObjectMutBase[P, D, M]) GetFinalizers() []string {
	return core.Must(core.GetAt[[]string](hold[P](&b.state), b.at, metadata("finalizers")))
}
func (b *DieObjectMutBase[P, D, M]) SetFinalizers(finalizers []string) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetFinalizers", metadata("finalizers"), finalizers))
}

func (b *DieObjectMutBase[P, D, M]) GetOwnerReferences() []metav1.OwnerReference {
	return core.Must(core.GetAt[[]metav1.OwnerReference](hold[P](&b.state), b.at, metadata("ownerReferences")))
}
func (b *DieObjectMutBase[P, D, M]) SetOwnerReferences(references []metav1.OwnerReference) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetOwnerReferences", metadata("ownerReferences"), references))
}

func (b *DieObjectMutBase[P, D, M]) GetManagedFields() []metav1.ManagedFieldsEntry {
	return core.Must(core.GetAt[[]metav1.ManagedFieldsEntry](hold[P](&b.state), b.at, metadata("managedFields")))
}
func (b *DieObjectMutBase[P, D, M]) SetManagedFields(managedFields []metav1.ManagedFieldsEntry) {
	core.Check(core.SetAt(hold[P](&b.state), b.at, "SetManagedFields", metadata("managedFields"), managedFields))
}

// bases implement their interfaces. Generated dies take the same shape.
type (
	typedCheck struct {
		DieTypedBase[*struct{}, *typedCheck, *typedMutCheck]
	}
	typedMutCheck struct {
		DieTypedMutBase[*struct{}, *typedCheck, *typedMutCheck]
	}
	objectCheck struct {
		DieObjectBase[*struct{}, *objectCheck, *objectMutCheck]
	}
	objectMutCheck struct {
		DieObjectMutBase[*struct{}, *objectCheck, *objectMutCheck]
	}
)

func (*typedCheck) DieFrom(b DieBase[*struct{}, *typedCheck, *typedMutCheck]) *typedCheck {
	return &typedCheck{AsTyped(b)}
}

func (*typedMutCheck) DieFrom(b DieMutBase[*struct{}, *typedCheck, *typedMutCheck]) *typedMutCheck {
	return &typedMutCheck{AsTypedMut(b)}
}

func (*objectCheck) DieFrom(b DieBase[*struct{}, *objectCheck, *objectMutCheck]) *objectCheck {
	return &objectCheck{AsObject(b)}
}

func (*objectMutCheck) DieFrom(b DieMutBase[*struct{}, *objectCheck, *objectMutCheck]) *objectMutCheck {
	return &objectMutCheck{AsObjectMut(b)}
}
