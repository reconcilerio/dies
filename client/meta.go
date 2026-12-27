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
	"fmt"
	"slices"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/base"
)

// Finalizers are added and removed by patches of the object as it was read,
// which test what they change: a patch conflicts only if the finalizers
// changed since, not of any other write, and leaves those of others as they
// are, whatever the object's other fields. A patch whose test fails is
// refused as invalid (422), for the caller to read the object again.
//
// A die's server-side apply of its finalizers adds and removes them too, as
// each field manager owns those it applies:
//
//	d := blank.DieStamp(func(m *XDieMut) {
//		m.Metadata().Finalizers().AppendValue("example.dev/cleanup")
//	})
//	ac := die.MustReleaseApplyConfiguration(d)

// HasFinalizer reports whether an object has a finalizer.
func HasFinalizer(obj metav1.Object, finalizer string) bool {
	return slices.Contains(obj.GetFinalizers(), finalizer)
}

// AddFinalizer returns a patch adding a finalizer to an object, as it was
// read, or false if it has it already:
//
//	if p, ok := client.AddFinalizer(d, "example.dev/cleanup"); ok {
//		d, err = deployments.Patch(ctx, client.KeyOf(d), p)
//	}
//
// The patch tests the object's finalizers are as they were read; of an
// object that had none, which a JSON patch can't test, its resource version.
func AddFinalizer(obj metav1.Object, finalizer string) (Patch, bool) {
	finalizers := obj.GetFinalizers()
	if slices.Contains(finalizers, finalizer) {
		return nil, false
	}
	p := JSONPatch()
	if len(finalizers) == 0 {
		if rv := obj.GetResourceVersion(); rv != "" {
			p.Test("/metadata/resourceVersion", rv)
		}
		return p.Add("/metadata/finalizers", []string{finalizer}), true
	}
	return p.Test("/metadata/finalizers", finalizers).Add("/metadata/finalizers/-", finalizer), true
}

// RemoveFinalizer returns a patch removing a finalizer from an object, as
// it was read, or false if it hasn't it. The patch tests the finalizer is
// where it was read.
func RemoveFinalizer(obj metav1.Object, finalizer string) (Patch, bool) {
	i := slices.Index(obj.GetFinalizers(), finalizer)
	if i < 0 {
		return nil, false
	}
	path := JSONPointer("metadata", "finalizers", i)
	return JSONPatch().Test(path, finalizer).Remove(path), true
}

// OwnerReferenceOf returns a reference to an owner, for an object it owns:
// of the owner's kind, as the client's scheme says, its name and uid. It
// errs if the owner can't own the object, as the garbage collector would
// ignore the reference: a namespaced owner of a cluster-scoped object, or
// of an object of another namespace; or an owner not yet created, without
// a uid.
func OwnerReferenceOf(c Retypeable, owner, obj Object) (metav1.OwnerReference, error) {
	u := c.Untyped()
	gvk, err := KindOf(u.Scheme(), owner)
	if err != nil {
		return metav1.OwnerReference{}, err
	}
	if owner.GetName() == "" || owner.GetUID() == "" {
		return metav1.OwnerReference{}, fmt.Errorf("client: an owner needs a name and uid, as it has once created: %s %s/%s", gvk, owner.GetNamespace(), owner.GetName())
	}
	ownerScoped, err := namespaced(u, gvk)
	if err != nil {
		return metav1.OwnerReference{}, err
	}
	if ownerScoped {
		objGVK, err := KindOf(u.Scheme(), obj)
		if err != nil {
			return metav1.OwnerReference{}, err
		}
		objScoped, err := namespaced(u, objGVK)
		if err != nil {
			return metav1.OwnerReference{}, err
		}
		if !objScoped {
			return metav1.OwnerReference{}, fmt.Errorf("client: %s %s/%s is namespaced, so it can't own the cluster-scoped %s %s", gvk, owner.GetNamespace(), owner.GetName(), objGVK, obj.GetName())
		}
		if owner.GetNamespace() != obj.GetNamespace() {
			return metav1.OwnerReference{}, fmt.Errorf("client: %s %s/%s can't own %s %s/%s of another namespace", gvk, owner.GetNamespace(), owner.GetName(), objGVK, obj.GetNamespace(), obj.GetName())
		}
	}
	apiVersion, kind := gvk.ToAPIVersionAndKind()
	return metav1.OwnerReference{APIVersion: apiVersion, Kind: kind, Name: owner.GetName(), UID: owner.GetUID()}, nil
}

func namespaced(c Client, gvk schema.GroupVersionKind) (bool, error) {
	m, err := c.RESTMapper().RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return false, err
	}
	return m.Scope.Name() == meta.RESTScopeNameNamespace, nil
}

// ControllerReferenceOf returns a reference to an object's controller, as
// [OwnerReferenceOf] does, which blocks the owner's deletion, in the
// foreground, until the object is deleted. It errs, with an
// [AlreadyOwnedError], if the object has another controller.
func ControllerReferenceOf(c Retypeable, owner, obj Object) (metav1.OwnerReference, error) {
	ref, err := OwnerReferenceOf(c, owner, obj)
	if err != nil {
		return ref, err
	}
	if other := ControllerOf(obj); other != nil && other.UID != ref.UID {
		return metav1.OwnerReference{}, &AlreadyOwnedError{Object: KeyOf(obj), Owner: *other}
	}
	yes := true
	ref.Controller, ref.BlockOwnerDeletion = &yes, &yes
	return ref, nil
}

// AlreadyOwnedError is the error of an object that has another controller.
type AlreadyOwnedError struct {
	Object ObjectKey
	Owner  metav1.OwnerReference
}

func (e *AlreadyOwnedError) Error() string {
	return fmt.Sprintf("client: %s is already controlled by %s %s", e.Object, e.Owner.Kind, e.Owner.Name)
}

// WithOwnerReference returns a copy of an object with an owner reference,
// replacing one of the same uid. The object given isn't changed, as the
// client never changes what it's given: an immutable die's copy is
// immutable too. A die may set it directly, as of its intent:
//
//	d = d.DieStamp(func(m *XDieMut) { m.Metadata().OwnerReferences().Set(ref) })
func WithOwnerReference[O Object](obj O, ref metav1.OwnerReference) O {
	set := func(o metav1.Object) {
		refs := slices.Clone(o.GetOwnerReferences())
		if i := slices.IndexFunc(refs, func(r metav1.OwnerReference) bool { return r.UID == ref.UID }); i >= 0 {
			refs[i] = ref
		} else {
			refs = append(refs, ref)
		}
		o.SetOwnerReferences(refs)
	}
	if d, ok := any(obj).(die.ImmutableDie); ok {
		m := base.MutableOf(d)
		set(m.(metav1.Object))
		return base.ImmutableOf(m).(O)
	}
	out := obj.DeepCopyObject().(O)
	set(out)
	return out
}

// ControllerOf returns the reference to an object's controller, or nil.
func ControllerOf(obj metav1.Object) *metav1.OwnerReference {
	for _, r := range obj.GetOwnerReferences() {
		if r.Controller != nil && *r.Controller {
			return &r
		}
	}
	return nil
}

// IsControlledBy reports whether an object's controller is an owner, by
// its uid.
func IsControlledBy(obj, owner metav1.Object) bool {
	r := ControllerOf(obj)
	return r != nil && r.UID == owner.GetUID()
}

// OwnersOf returns the keys of an object's owners of a kind, of any version,
// in the object's namespace, or none, of a cluster-scoped kind: for a
// handler of owned objects to reconcile their owners.
func OwnersOf(c Retypeable, obj metav1.Object, gk schema.GroupKind) ([]ObjectKey, error) {
	var out []ObjectKey
	var scoped *bool
	for _, r := range obj.GetOwnerReferences() {
		gv, err := schema.ParseGroupVersion(r.APIVersion)
		if err != nil || gv.Group != gk.Group || r.Kind != gk.Kind {
			continue
		}
		if scoped == nil {
			// of any version, as a reference may be of one no longer served
			m, err := c.Untyped().RESTMapper().RESTMapping(gk)
			if err != nil {
				return nil, err
			}
			ns := m.Scope.Name() == meta.RESTScopeNameNamespace
			scoped = &ns
		}
		key := ObjectKey{Name: r.Name}
		if *scoped {
			key.Namespace = obj.GetNamespace()
		}
		out = append(out, key)
	}
	return out, nil
}
