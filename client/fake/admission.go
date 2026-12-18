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
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/schemes"
)

// Admission: a kind with dies is validated by them, and defaulted if asked
// (see WithDefaulting), as the API server and its admission webhooks would,
// in part: die.Default sets the
// defaults of its markers and calls its dies' DieDefault, and
// die.ValidateCreate or die.ValidateUpdate check its markers, ratcheting on
// an update, and call its dies' DieValidate. A kind without dies, such as
// one held by unstructured dies, isn't.

// dieOf returns a new mutable die of a kind fed an object, or false for a
// kind without dies.
func (t *managedTracker) dieOf(gvk schema.GroupVersionKind, u *unstructured.Unstructured) (interface {
	die.MutableDie
	die.DieObject
}, bool, error) {
	n, err := t.scheme.NewFor(gvk, schemes.DieMuts)
	if err != nil {
		return nil, false, nil
	}
	m, ok := n.(interface {
		die.MutableDie
		die.DieObject
	})
	if !ok {
		return nil, false, nil
	}
	if err := die.FeedUnstructured(m, u); err != nil {
		return nil, false, apierrors.NewBadRequest(err.Error())
	}
	return m, true, nil
}

// admit returns an object to be held, written over old, or nil for a new
// object, defaulted and validated by its kind's dies.
func (t *managedTracker) admit(gvk schema.GroupVersionKind, out, old *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	defaulting, validation := t.defaulting.on(gvk), t.validation.on(gvk)
	if !defaulting && !validation {
		return out, nil
	}
	m, ok, err := t.dieOf(gvk, out)
	if err != nil || !ok {
		return out, err
	}
	ctx := context.Background()
	if defaulting {
		if err := die.Default(ctx, m); err != nil {
			return nil, apierrors.NewInternalError(err)
		}
	}
	if validation {
		d := base.ImmutableOf(m)
		var errs field.ErrorList
		if old == nil {
			errs, err = die.ValidateCreate(ctx, d)
		} else {
			o, _, ferr := t.dieOf(gvk, old)
			if ferr != nil {
				return nil, ferr
			}
			errs, err = die.ValidateUpdate(ctx, d, base.ImmutableOf(o))
		}
		if err != nil {
			return nil, apierrors.NewInternalError(err)
		}
		if len(errs) > 0 {
			return nil, apierrors.NewInvalid(gvk.GroupKind(), out.GetName(), errs)
		}
	}
	if !defaulting {
		return out, nil
	}
	return die.ReleaseUnstructured(m)
}

// admitDelete validates an object to be deleted by its kind's dies, as an
// admission webhook of the delete would.
func (t *managedTracker) admitDelete(live *unstructured.Unstructured) error {
	gvk := live.GroupVersionKind()
	if !t.validation.on(gvk) {
		return nil
	}
	m, ok, err := t.dieOf(gvk, live)
	if err != nil || !ok {
		return err
	}
	errs, err := die.ValidateDelete(context.Background(), base.ImmutableOf(m))
	if err != nil {
		return apierrors.NewInternalError(err)
	}
	if len(errs) > 0 {
		return apierrors.NewInvalid(gvk.GroupKind(), live.GetName(), errs)
	}
	return nil
}
