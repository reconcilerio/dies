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

package unstructured

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	"reconciler.io/dies/v2/die/base"
)

// The methods of the dies as a runtime.Object and a metav1.Object, as
// generated object dies declare them.

func (d *Object) GetObjectKind() schema.ObjectKind { return base.ObjectKindOf(d) }
func (d *Object) GetObjectMeta() metav1.Object     { return d }

func (d *Object) GetNamespace() string  { return base.MetadataOf(d).GetNamespace() }
func (d *Object) SetNamespace(v string) { base.MetadataOf(d).SetNamespace(v) }

func (d *Object) GetName() string  { return base.MetadataOf(d).GetName() }
func (d *Object) SetName(v string) { base.MetadataOf(d).SetName(v) }

func (d *Object) GetGenerateName() string  { return base.MetadataOf(d).GetGenerateName() }
func (d *Object) SetGenerateName(v string) { base.MetadataOf(d).SetGenerateName(v) }

func (d *Object) GetUID() types.UID  { return base.MetadataOf(d).GetUID() }
func (d *Object) SetUID(v types.UID) { base.MetadataOf(d).SetUID(v) }

func (d *Object) GetResourceVersion() string  { return base.MetadataOf(d).GetResourceVersion() }
func (d *Object) SetResourceVersion(v string) { base.MetadataOf(d).SetResourceVersion(v) }

func (d *Object) GetGeneration() int64  { return base.MetadataOf(d).GetGeneration() }
func (d *Object) SetGeneration(v int64) { base.MetadataOf(d).SetGeneration(v) }

func (d *Object) GetSelfLink() string  { return base.MetadataOf(d).GetSelfLink() }
func (d *Object) SetSelfLink(v string) { base.MetadataOf(d).SetSelfLink(v) }

func (d *Object) GetCreationTimestamp() metav1.Time  { return base.MetadataOf(d).GetCreationTimestamp() }
func (d *Object) SetCreationTimestamp(v metav1.Time) { base.MetadataOf(d).SetCreationTimestamp(v) }

func (d *Object) GetDeletionTimestamp() *metav1.Time {
	return base.MetadataOf(d).GetDeletionTimestamp()
}
func (d *Object) SetDeletionTimestamp(v *metav1.Time) { base.MetadataOf(d).SetDeletionTimestamp(v) }

func (d *Object) GetDeletionGracePeriodSeconds() *int64 {
	return base.MetadataOf(d).GetDeletionGracePeriodSeconds()
}
func (d *Object) SetDeletionGracePeriodSeconds(v *int64) {
	base.MetadataOf(d).SetDeletionGracePeriodSeconds(v)
}

func (d *Object) GetLabels() map[string]string  { return base.MetadataOf(d).GetLabels() }
func (d *Object) SetLabels(v map[string]string) { base.MetadataOf(d).SetLabels(v) }

func (d *Object) GetAnnotations() map[string]string  { return base.MetadataOf(d).GetAnnotations() }
func (d *Object) SetAnnotations(v map[string]string) { base.MetadataOf(d).SetAnnotations(v) }

func (d *Object) GetFinalizers() []string  { return base.MetadataOf(d).GetFinalizers() }
func (d *Object) SetFinalizers(v []string) { base.MetadataOf(d).SetFinalizers(v) }

func (d *Object) GetOwnerReferences() []metav1.OwnerReference {
	return base.MetadataOf(d).GetOwnerReferences()
}
func (d *Object) SetOwnerReferences(v []metav1.OwnerReference) {
	base.MetadataOf(d).SetOwnerReferences(v)
}

func (d *Object) GetManagedFields() []metav1.ManagedFieldsEntry {
	return base.MetadataOf(d).GetManagedFields()
}
func (d *Object) SetManagedFields(v []metav1.ManagedFieldsEntry) {
	base.MetadataOf(d).SetManagedFields(v)
}

func (d *ObjectMut) GetObjectKind() schema.ObjectKind { return base.ObjectKindOf(d) }
func (d *ObjectMut) GetObjectMeta() metav1.Object     { return d }

func (d *ObjectMut) GetNamespace() string  { return base.MetadataOf(d).GetNamespace() }
func (d *ObjectMut) SetNamespace(v string) { base.MetadataOf(d).SetNamespace(v) }

func (d *ObjectMut) GetName() string  { return base.MetadataOf(d).GetName() }
func (d *ObjectMut) SetName(v string) { base.MetadataOf(d).SetName(v) }

func (d *ObjectMut) GetGenerateName() string  { return base.MetadataOf(d).GetGenerateName() }
func (d *ObjectMut) SetGenerateName(v string) { base.MetadataOf(d).SetGenerateName(v) }

func (d *ObjectMut) GetUID() types.UID  { return base.MetadataOf(d).GetUID() }
func (d *ObjectMut) SetUID(v types.UID) { base.MetadataOf(d).SetUID(v) }

func (d *ObjectMut) GetResourceVersion() string  { return base.MetadataOf(d).GetResourceVersion() }
func (d *ObjectMut) SetResourceVersion(v string) { base.MetadataOf(d).SetResourceVersion(v) }

func (d *ObjectMut) GetGeneration() int64  { return base.MetadataOf(d).GetGeneration() }
func (d *ObjectMut) SetGeneration(v int64) { base.MetadataOf(d).SetGeneration(v) }

func (d *ObjectMut) GetSelfLink() string  { return base.MetadataOf(d).GetSelfLink() }
func (d *ObjectMut) SetSelfLink(v string) { base.MetadataOf(d).SetSelfLink(v) }

func (d *ObjectMut) GetCreationTimestamp() metav1.Time {
	return base.MetadataOf(d).GetCreationTimestamp()
}
func (d *ObjectMut) SetCreationTimestamp(v metav1.Time) { base.MetadataOf(d).SetCreationTimestamp(v) }

func (d *ObjectMut) GetDeletionTimestamp() *metav1.Time {
	return base.MetadataOf(d).GetDeletionTimestamp()
}
func (d *ObjectMut) SetDeletionTimestamp(v *metav1.Time) { base.MetadataOf(d).SetDeletionTimestamp(v) }

func (d *ObjectMut) GetDeletionGracePeriodSeconds() *int64 {
	return base.MetadataOf(d).GetDeletionGracePeriodSeconds()
}
func (d *ObjectMut) SetDeletionGracePeriodSeconds(v *int64) {
	base.MetadataOf(d).SetDeletionGracePeriodSeconds(v)
}

func (d *ObjectMut) GetLabels() map[string]string  { return base.MetadataOf(d).GetLabels() }
func (d *ObjectMut) SetLabels(v map[string]string) { base.MetadataOf(d).SetLabels(v) }

func (d *ObjectMut) GetAnnotations() map[string]string  { return base.MetadataOf(d).GetAnnotations() }
func (d *ObjectMut) SetAnnotations(v map[string]string) { base.MetadataOf(d).SetAnnotations(v) }

func (d *ObjectMut) GetFinalizers() []string  { return base.MetadataOf(d).GetFinalizers() }
func (d *ObjectMut) SetFinalizers(v []string) { base.MetadataOf(d).SetFinalizers(v) }

func (d *ObjectMut) GetOwnerReferences() []metav1.OwnerReference {
	return base.MetadataOf(d).GetOwnerReferences()
}
func (d *ObjectMut) SetOwnerReferences(v []metav1.OwnerReference) {
	base.MetadataOf(d).SetOwnerReferences(v)
}

func (d *ObjectMut) GetManagedFields() []metav1.ManagedFieldsEntry {
	return base.MetadataOf(d).GetManagedFields()
}
func (d *ObjectMut) SetManagedFields(v []metav1.ManagedFieldsEntry) {
	base.MetadataOf(d).SetManagedFields(v)
}
