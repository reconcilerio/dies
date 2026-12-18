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
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	apiextensionsv1 "k8s.io/apiextensions-api/pkg/apis/apiextensions/v1"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	clienttesting "k8s.io/client-go/testing"
)

// A kind's objects are held once, of the version it stores, and served of
// each version it's requested as, converted, as the API server serves them:
// a custom resource's, of the version its definition stores, by its None
// conversion, which changes only their apiVersion, or, of a definition whose
// conversion is a webhook's, by the converter given WithConversion; and
// another kind's, such as a built-in kind's, only WithConversion, of the
// version it names. Otherwise, the fake has no conversions of a kind, and its
// versions are held apart.
//
// A request is served of the version requested: a write converts what's
// held to it, writes over it, as a patch or an apply does, and converts the
// result to the stored version to hold it, and the field manager converts a
// manager's fields between the versions they were written of, as the API
// server's does.

// Converter converts objects of a kind between its versions, as a CRD's
// conversion webhook or the API server's own conversions do: the JSON of an
// object of any version of the kind, to another. The conversion keeps the
// object's metadata, as the API server requires of a webhook.
// reconciler.io/dies/v2/die/conversion's Converter is one, of dies with a
// hub.
type Converter interface {
	Convert(obj []byte, to schema.GroupVersion) ([]byte, error)
}

// ConvertFunc is a function as a [Converter].
type ConvertFunc func(obj []byte, to schema.GroupVersion) ([]byte, error)

// Convert calls the function.
func (f ConvertFunc) Convert(obj []byte, to schema.GroupVersion) ([]byte, error) { return f(obj, to) }

// WebhookConverter is a [Converter] of a conversion webhook's handler,
// which is sent a ConversionReview of each object, as the API server sends
// a webhook's service: controller-runtime's webhook handler of a scheme's
// hubs and convertibles, or reconciler.io/dies/client/v2/conversion/webhook's
// of dies, say.
func WebhookConverter(h http.Handler) Converter {
	return ConvertFunc(func(obj []byte, to schema.GroupVersion) ([]byte, error) {
		review := apiextensionsv1.ConversionReview{
			TypeMeta: metav1.TypeMeta{APIVersion: apiextensionsv1.SchemeGroupVersion.String(), Kind: "ConversionReview"},
			Request: &apiextensionsv1.ConversionRequest{
				UID:               "00000000-0000-0000-0000-000000000000",
				DesiredAPIVersion: to.String(),
				Objects:           []runtime.RawExtension{{Raw: obj}},
			},
		}
		body, err := json.Marshal(review)
		if err != nil {
			return nil, err
		}
		req := httptest.NewRequest(http.MethodPost, "/convert", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			return nil, fmt.Errorf("conversion webhook: %d %s", rec.Code, rec.Body.String())
		}
		var resp apiextensionsv1.ConversionReview
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			return nil, fmt.Errorf("conversion webhook: %w", err)
		}
		switch {
		case resp.Response == nil:
			return nil, fmt.Errorf("conversion webhook: no response")
		case resp.Response.Result.Status != metav1.StatusSuccess:
			return nil, fmt.Errorf("conversion webhook: %s", resp.Response.Result.Message)
		case len(resp.Response.ConvertedObjects) != 1:
			return nil, fmt.Errorf("conversion webhook: %d objects converted, of 1", len(resp.Response.ConvertedObjects))
		}
		return resp.Response.ConvertedObjects[0].Raw, nil
	})
}

// WithConversion converts a kind's objects between its versions by a
// converter: they're held once, of the version storage names, and served of
// each version, converted. A custom resource is held of the version its
// definition stores, and converted by the converter only if its definition's
// conversion is a webhook's, which the fake otherwise only relabels, as it
// does a definition's None conversion. A built-in kind, whose versions the
// fake holds apart without one, needs the converter of all its versions it
// serves, such as one of its Go types' conversions of a test's own.
func WithConversion(storage schema.GroupVersionKind, c Converter) Option {
	return func(cfg *config) {
		if cfg.conversions == nil {
			cfg.conversions = map[schema.GroupKind]conversion{}
		}
		cfg.conversions[storage.GroupKind()] = conversion{storage: storage.Version, c: c}
	}
}

// conversion is a kind's conversion: its storage version, and its
// converter.
type conversion struct {
	storage string
	c       Converter
}

// converter converts an object to a version.
type converter func(u *unstructured.Unstructured, to schema.GroupVersion) (*unstructured.Unstructured, error)

// converterOf returns the converter of a kind's versions, and the version
// it's held as, or false if its versions are held apart.
func (t *managedTracker) converterOf(gvk schema.GroupVersionKind) (converter, string, bool) {
	conv, given := t.conversions[gvk.GroupKind()]
	if ck := t.custom(gvk); ck != nil && ck.storage != "" {
		if ck.webhook && given {
			return converting(conv.c), ck.storage, true
		}
		return relabeling, ck.storage, true
	}
	if given {
		return converting(conv.c), conv.storage, true
	}
	return nil, "", false
}

// storageOf returns the resource a request is held as, and the converter of
// its objects, or false if it's held as requested.
func (t *managedTracker) storageOf(gvr schema.GroupVersionResource) (schema.GroupVersionResource, converter, bool) {
	gvk, err := t.mapper.KindFor(gvr)
	if err != nil {
		return gvr, nil, false
	}
	conv, storage, ok := t.converterOf(gvk)
	if !ok || storage == gvr.Version {
		return gvr, nil, false
	}
	stored := gvr
	stored.Version = storage
	return stored, conv, true
}

// relabeling converts an object as a None conversion does, changing only
// its apiVersion.
func relabeling(u *unstructured.Unstructured, to schema.GroupVersion) (*unstructured.Unstructured, error) {
	out := u.DeepCopy()
	out.SetAPIVersion(to.String())
	return out, nil
}

// converting converts objects by a converter, of their JSON.
func converting(c Converter) converter {
	return func(u *unstructured.Unstructured, to schema.GroupVersion) (*unstructured.Unstructured, error) {
		if u.GroupVersionKind().GroupVersion() == to {
			return u.DeepCopy(), nil
		}
		in, err := json.Marshal(u)
		if err != nil {
			return nil, err
		}
		data, err := c.Convert(in, to)
		if err != nil {
			return nil, apierrors.NewInternalError(fmt.Errorf("converting %s %s to %s: %w", u.GroupVersionKind(), u.GetName(), to, err))
		}
		out := &unstructured.Unstructured{}
		if err := out.UnmarshalJSON(data); err != nil {
			return nil, apierrors.NewInternalError(fmt.Errorf("converting %s %s to %s: %w", u.GroupVersionKind(), u.GetName(), to, err))
		}
		if gv := out.GroupVersionKind().GroupVersion(); gv != to {
			return nil, apierrors.NewInternalError(fmt.Errorf("converting %s %s to %s: converted to %s", u.GroupVersionKind(), u.GetName(), to, gv))
		}
		return out, nil
	}
}

// convertObject converts an object, or a list of them, to a version.
func convertObject(obj runtime.Object, conv converter, to schema.GroupVersion) (runtime.Object, error) {
	switch o := obj.(type) {
	case *unstructured.Unstructured:
		return conv(o, to)
	case *unstructured.UnstructuredList:
		l := o.DeepCopy()
		l.SetAPIVersion(to.String())
		for i := range l.Items {
			c, err := conv(&l.Items[i], to)
			if err != nil {
				return nil, err
			}
			l.Items[i] = *c
		}
		return l, nil
	}
	return obj, nil
}

// versioned is the tracker of the objects held, of the versions requested:
// it holds each object of the version its kind stores, converted.
type versioned struct {
	clienttesting.ObjectTracker
	t *managedTracker
}

func (v *versioned) Get(gvr schema.GroupVersionResource, ns, name string, opts ...metav1.GetOptions) (runtime.Object, error) {
	stored, conv, ok := v.t.storageOf(gvr)
	if !ok {
		return v.ObjectTracker.Get(gvr, ns, name, opts...)
	}
	obj, err := v.ObjectTracker.Get(stored, ns, name, opts...)
	if err != nil {
		return nil, err
	}
	return convertObject(obj, conv, gvr.GroupVersion())
}

func (v *versioned) List(gvr schema.GroupVersionResource, gvk schema.GroupVersionKind, ns string, opts ...metav1.ListOptions) (runtime.Object, error) {
	stored, conv, ok := v.t.storageOf(gvr)
	if !ok {
		return v.ObjectTracker.List(gvr, gvk, ns, opts...)
	}
	sgvk := gvk
	sgvk.Version = stored.Version
	obj, err := v.ObjectTracker.List(stored, sgvk, ns, opts...)
	if err != nil {
		return nil, err
	}
	return convertObject(obj, conv, gvr.GroupVersion())
}

// held returns an object as it's held, of the version its kind stores.
func (v *versioned) held(gvr schema.GroupVersionResource, obj runtime.Object) (schema.GroupVersionResource, runtime.Object, error) {
	stored, conv, ok := v.t.storageOf(gvr)
	if !ok {
		return gvr, obj, nil
	}
	out, err := convertObject(obj, conv, stored.GroupVersion())
	return stored, out, err
}

func (v *versioned) Create(gvr schema.GroupVersionResource, obj runtime.Object, ns string, opts ...metav1.CreateOptions) error {
	gvr, obj, err := v.held(gvr, obj)
	if err != nil {
		return err
	}
	return v.ObjectTracker.Create(gvr, obj, ns, opts...)
}

func (v *versioned) Update(gvr schema.GroupVersionResource, obj runtime.Object, ns string, opts ...metav1.UpdateOptions) error {
	gvr, obj, err := v.held(gvr, obj)
	if err != nil {
		return err
	}
	return v.ObjectTracker.Update(gvr, obj, ns, opts...)
}

func (v *versioned) Patch(gvr schema.GroupVersionResource, obj runtime.Object, ns string, opts ...metav1.PatchOptions) error {
	gvr, obj, err := v.held(gvr, obj)
	if err != nil {
		return err
	}
	return v.ObjectTracker.Patch(gvr, obj, ns, opts...)
}

func (v *versioned) Delete(gvr schema.GroupVersionResource, ns, name string, opts ...metav1.DeleteOptions) error {
	stored, _, _ := v.t.storageOf(gvr)
	return v.ObjectTracker.Delete(stored, ns, name, opts...)
}

func (v *versioned) Watch(gvr schema.GroupVersionResource, ns string, opts ...metav1.ListOptions) (watch.Interface, error) {
	stored, conv, ok := v.t.storageOf(gvr)
	if !ok {
		return v.ObjectTracker.Watch(gvr, ns, opts...)
	}
	w, err := v.ObjectTracker.Watch(stored, ns, opts...)
	if err != nil {
		return nil, err
	}
	return convertWatch(w, conv, gvr.GroupVersion()), nil
}

// convertWatch returns a watch of objects converted to a version; an object
// that can't be is an error event.
func convertWatch(w watch.Interface, conv converter, to schema.GroupVersion) watch.Interface {
	return watch.Filter(w, func(e watch.Event) (watch.Event, bool) {
		if e.Object == nil || e.Type == watch.Error || e.Type == watch.Bookmark {
			if e.Type == watch.Bookmark && e.Object != nil {
				if u, ok := e.Object.(*unstructured.Unstructured); ok {
					u = u.DeepCopy()
					u.SetAPIVersion(to.String())
					e.Object = u
				}
			}
			return e, true
		}
		obj, err := convertObject(e.Object, conv, to)
		if err != nil {
			return watch.Event{Type: watch.Error, Object: &apierrors.NewInternalError(err).ErrStatus}, true
		}
		e.Object = obj
		return e, true
	})
}
