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
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	clienttesting "k8s.io/client-go/testing"
)

// delete deletes an object, as the API server does:
//
//   - its preconditions, of uid and resource version, must hold;
//   - it is validated, as by an admission webhook of the delete;
//   - an object with finalizers is held, with a deletion timestamp, until a
//     write removes the last of them;
//   - one without is removed, and the objects it owns are collected, as its
//     propagation policy says: deleted, by default or in the background, or
//     first, in the foreground; or orphaned.
func (t *managedTracker) delete(gvr schema.GroupVersionResource, ns, name string, o metav1.DeleteOptions) error {
	live, exists, err := t.live(gvr, schema.GroupVersionKind{}, ns, name)
	if err != nil {
		return err
	}
	if !exists {
		return apierrors.NewNotFound(gvr.GroupResource(), name)
	}
	if p := o.Preconditions; p != nil {
		if p.UID != nil && *p.UID != live.GetUID() {
			return apierrors.NewConflict(gvr.GroupResource(), name, fmt.Errorf("the UID in the precondition (%s) does not match the UID in record (%s); the object might have been deleted and then recreated", *p.UID, live.GetUID()))
		}
		if p.ResourceVersion != nil && *p.ResourceVersion != live.GetResourceVersion() {
			return apierrors.NewConflict(gvr.GroupResource(), name, fmt.Errorf("the ResourceVersion in the precondition (%s) does not match the ResourceVersion in record (%s); the object might have been modified", *p.ResourceVersion, live.GetResourceVersion()))
		}
	}
	if err := t.admitDelete(live); err != nil {
		return err
	}
	if isDryRun(o.DryRun) {
		return nil
	}
	policy := metav1.DeletePropagationBackground
	if o.PropagationPolicy != nil {
		policy = *o.PropagationPolicy
	}
	if policy == metav1.DeletePropagationForeground {
		if err := t.collect(live.GetUID(), policy); err != nil {
			return err
		}
	}
	if len(live.GetFinalizers()) == 0 {
		return t.remove(gvr, live, policy)
	}
	if live.GetDeletionTimestamp() != nil {
		return nil
	}
	held := live.DeepCopy()
	now := t.now()
	held.SetDeletionTimestamp(&now)
	grace := int64(0)
	if o.GracePeriodSeconds != nil {
		grace = *o.GracePeriodSeconds
	}
	held.SetDeletionGracePeriodSeconds(&grace)
	held.SetResourceVersion(t.nextResourceVersion())
	return t.Update(gvr, held, ns)
}

// remove removes an object, and collects the objects it owns, as policy
// says.
func (t *managedTracker) remove(gvr schema.GroupVersionResource, obj *unstructured.Unstructured, policy metav1.DeletionPropagation) error {
	if err := t.Delete(gvr, obj.GetNamespace(), obj.GetName()); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return t.collect(obj.GetUID(), policy)
}

// collect collects the objects an owner owns, as the garbage collector
// does, but at once: deleting them, as their own deletes would, so that
// those with finalizers are held, and the objects they own are collected
// too; or, orphaning them, removing their references to the owner.
func (t *managedTracker) collect(owner types.UID, policy metav1.DeletionPropagation) error {
	t.mu.Lock()
	held := make(map[schema.GroupVersionResource]schema.GroupVersionKind, len(t.held))
	for gvr, gvk := range t.held {
		held[gvr] = gvk
	}
	t.mu.Unlock()
	for gvr, gvk := range held {
		list, err := t.List(gvr, gvk, "")
		if err != nil {
			return err
		}
		items, err := meta.ExtractList(list)
		if err != nil {
			return err
		}
		for _, item := range items {
			u, ok := item.(*unstructured.Unstructured)
			if !ok {
				continue
			}
			refs := u.GetOwnerReferences()
			i := slices.IndexFunc(refs, func(r metav1.OwnerReference) bool { return r.UID == owner })
			if i < 0 {
				continue
			}
			if policy == metav1.DeletePropagationOrphan {
				orphan := u.DeepCopy()
				orphan.SetOwnerReferences(slices.Delete(slices.Clone(refs), i, i+1))
				orphan.SetResourceVersion(t.nextResourceVersion())
				if err := t.Update(gvr, orphan, orphan.GetNamespace()); err != nil {
					return err
				}
				continue
			}
			// dependents are deleted in the background, as the garbage
			// collector deletes them, or in the foreground, as their owner was
			dependents := metav1.DeletePropagationBackground
			if policy == metav1.DeletePropagationForeground {
				dependents = policy
			}
			if err := t.delete(gvr, u.GetNamespace(), u.GetName(), metav1.DeleteOptions{PropagationPolicy: &dependents}); err != nil && !apierrors.IsNotFound(err) {
				return err
			}
		}
	}
	return nil
}

// deleteCollection deletes the objects of a collection that its label and
// field selectors select, each as [managedTracker.delete] deletes it.
func (t *managedTracker) deleteCollection(action clienttesting.DeleteCollectionActionImpl) error {
	gvr := action.GetResource()
	gvk, err := t.mapper.KindFor(gvr)
	if err != nil {
		return err
	}
	list, err := t.List(gvr, gvk, action.GetNamespace())
	if err != nil {
		return err
	}
	items, err := meta.ExtractList(list)
	if err != nil {
		return err
	}
	selected := action.GetListRestrictions()
	if selected.Labels == nil {
		selected.Labels = labels.Everything()
	}
	if selected.Fields == nil {
		selected.Fields = fields.Everything()
	}
	for _, item := range items {
		u, ok := item.(*unstructured.Unstructured)
		if !ok {
			continue
		}
		if !selected.Labels.Matches(labels.Set(u.GetLabels())) || !selected.Fields.Matches(fields.Set{"metadata.name": u.GetName(), "metadata.namespace": u.GetNamespace()}) {
			continue
		}
		if err := t.delete(gvr, u.GetNamespace(), u.GetName(), action.GetDeleteOptions()); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}
