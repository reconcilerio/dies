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
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	jsonpatch "gopkg.in/evanphx/json-patch.v4"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	utiljson "k8s.io/apimachinery/pkg/util/json"
	"k8s.io/apimachinery/pkg/util/managedfields"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
	"k8s.io/apimachinery/pkg/util/validation/field"
	clienttesting "k8s.io/client-go/testing"
	"sigs.k8s.io/yaml"

	"reconciler.io/dies/v2/die/schemes"
)

// The fake serves writes as the API server does: dry runs hold nothing,
// unknown fields are dropped, with a warning, or refused, as a request's
// field validation says, and patches are merged by their type, a strategic
// merge patch by the kind's Go type.

// writeOptions are the options of a write that change how it's held.
type writeOptions struct {
	dryRun bool
	// validation is the request's field validation: Strict, Warn, the
	// default, or Ignore
	validation string
}

// warningsKey is the field of a response that carries the server's
// warnings of a request to the dynamic client the fake's client sends by,
// which logs them, as the client of a real server logs a response's
// warning headers. The fake dynamic client has no headers to carry them.
const warningsKey = "\x00warnings"

// withWarnings returns a response of an object, carrying warnings.
func withWarnings(out *unstructured.Unstructured, warnings []string) runtime.Object {
	if out == nil {
		return nil
	}
	if len(warnings) == 0 {
		return out
	}
	u := out.DeepCopy()
	ws := make([]any, len(warnings))
	for i, w := range warnings {
		ws[i] = w
	}
	u.Object[warningsKey] = ws
	return u
}

// takeWarnings removes the warnings a response carries, and returns them.
func takeWarnings(u *unstructured.Unstructured) []string {
	if u == nil {
		return nil
	}
	ws, ok := u.Object[warningsKey].([]any)
	delete(u.Object, warningsKey)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		if s, ok := w.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (v view) create(gvr schema.GroupVersionResource, obj runtime.Object, ns string, o metav1.CreateOptions) (*unstructured.Unstructured, []string, error) {
	acc, err := meta.Accessor(obj)
	if err != nil {
		return nil, nil, err
	}
	if acc.GetResourceVersion() != "" {
		return nil, nil, apierrors.NewBadRequest("resourceVersion can not be set for Create requests")
	}
	if acc.GetName() == "" {
		gvk, _ := v.mapper.KindFor(gvr)
		if acc.GetGenerateName() == "" {
			return nil, nil, apierrors.NewInvalid(gvk.GroupKind(), "", field.ErrorList{field.Required(field.NewPath("metadata", "name"), "name or generateName is required")})
		}
		// the name the reaction returns the object by: generated as the API
		// server does, but of a counter of the client's, rather than a
		// random suffix, so that tests can expect it, as reconciler.io/runtime's
		// test client generates names
		acc.SetName(fmt.Sprintf("%s%03d", acc.GetGenerateName(), v.generated.Add(1)))
	}
	wo := writeOptions{dryRun: isDryRun(o.DryRun), validation: o.FieldValidation}
	out, exists, warnings, err := v.write(gvr, ns, v.sub, obj, wo, func(mgr *managedfields.FieldManager, live runtime.Object) (runtime.Object, error) {
		return mgr.Update(live, obj, o.FieldManager)
	})
	if err != nil {
		return nil, nil, err
	}
	if exists {
		return nil, nil, apierrors.NewAlreadyExists(gvr.GroupResource(), acc.GetName())
	}
	if wo.dryRun {
		return out, warnings, nil
	}
	if err := v.ObjectTracker.Create(gvr, out, ns, o); err != nil {
		return nil, nil, err
	}
	v.record(gvr, out.GroupVersionKind())
	return out, warnings, nil
}

func (v view) update(gvr schema.GroupVersionResource, obj runtime.Object, ns string, o metav1.UpdateOptions) (*unstructured.Unstructured, []string, error) {
	wo := writeOptions{dryRun: isDryRun(o.DryRun), validation: o.FieldValidation}
	out, exists, warnings, err := v.write(gvr, ns, v.sub, obj, wo, func(mgr *managedfields.FieldManager, live runtime.Object) (runtime.Object, error) {
		return mgr.Update(live, obj, o.FieldManager)
	})
	if err != nil {
		return nil, nil, err
	}
	if !exists {
		acc, _ := meta.Accessor(obj)
		return nil, nil, apierrors.NewNotFound(gvr.GroupResource(), acc.GetName())
	}
	if wo.dryRun {
		return out, warnings, nil
	}
	return out, warnings, v.ObjectTracker.Update(gvr, out, ns, o)
}

// patched holds an object a patch made of the held object.
func (v view) patched(gvr schema.GroupVersionResource, patched runtime.Object, ns string, o metav1.PatchOptions) (*unstructured.Unstructured, []string, error) {
	wo := writeOptions{dryRun: isDryRun(o.DryRun), validation: o.FieldValidation}
	out, _, warnings, err := v.write(gvr, ns, v.sub, patched, wo, func(mgr *managedfields.FieldManager, live runtime.Object) (runtime.Object, error) {
		return mgr.Update(live, patched, o.FieldManager)
	})
	if err != nil {
		return nil, nil, err
	}
	if wo.dryRun {
		return out, warnings, nil
	}
	return out, warnings, v.ObjectTracker.Update(gvr, out, ns, metav1.UpdateOptions{FieldManager: o.FieldManager})
}

// apply applies an apply configuration over the held object, or a new one.
func (v view) apply(gvr schema.GroupVersionResource, ac runtime.Object, ns string, o metav1.PatchOptions) (*unstructured.Unstructured, []string, error) {
	force := o.Force != nil && *o.Force
	wo := writeOptions{dryRun: isDryRun(o.DryRun), validation: o.FieldValidation}
	out, exists, warnings, err := v.write(gvr, ns, v.sub, ac, wo, func(mgr *managedfields.FieldManager, live runtime.Object) (runtime.Object, error) {
		return mgr.Apply(live, ac, o.FieldManager, force)
	})
	if err != nil {
		return nil, nil, err
	}
	if wo.dryRun {
		return out, warnings, nil
	}
	if !exists {
		if err := v.ObjectTracker.Create(gvr, out, ns, metav1.CreateOptions{FieldManager: o.FieldManager}); err != nil {
			return nil, nil, err
		}
		v.record(gvr, out.GroupVersionKind())
		return out, warnings, nil
	}
	return out, warnings, v.ObjectTracker.Update(gvr, out, ns, metav1.UpdateOptions{FieldManager: o.FieldManager})
}

// serveCreate serves a create, responding with the object created.
func (t *managedTracker) serveCreate(a clienttesting.CreateActionImpl) (runtime.Object, error) {
	obj := a.GetObject().DeepCopyObject()
	out, warnings, err := view{t, a.GetSubresource()}.create(a.GetResource(), obj, a.GetNamespace(), a.CreateOptions)
	return withWarnings(out, warnings), err
}

// serveUpdate serves an update, responding with the object updated.
func (t *managedTracker) serveUpdate(a clienttesting.UpdateActionImpl) (runtime.Object, error) {
	obj := a.GetObject().DeepCopyObject()
	out, warnings, err := view{t, a.GetSubresource()}.update(a.GetResource(), obj, a.GetNamespace(), a.UpdateOptions)
	return withWarnings(out, warnings), err
}

// servePatch serves a patch, of any type, responding with the object
// patched: an apply applies; a JSON patch and a merge patch patch the held
// object's JSON; a strategic merge patch merges by the kind's Go type, and
// is unsupported of a kind without one, as a custom resource is.
func (t *managedTracker) servePatch(a clienttesting.PatchActionImpl) (runtime.Object, error) {
	gvr, ns, v := a.GetResource(), a.GetNamespace(), view{t, a.GetSubresource()}
	if a.PatchType == types.ApplyPatchType {
		ac := &unstructured.Unstructured{}
		data, err := yaml.YAMLToJSON(a.Patch)
		if err == nil {
			// integers as int64, which a float64 rounds
			err = utiljson.Unmarshal(data, &ac.Object)
		}
		if err != nil {
			return nil, apierrors.NewBadRequest(fmt.Sprintf("decoding an apply configuration: %v", err))
		}
		out, warnings, err := v.apply(gvr, ac, ns, a.PatchOptions)
		return withWarnings(out, warnings), err
	}
	gvk, err := t.mapper.KindFor(gvr)
	if err != nil {
		return nil, err
	}
	live, exists, err := t.live(gvr, gvk, ns, a.Name)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, apierrors.NewNotFound(gvr.GroupResource(), a.Name)
	}
	old, err := json.Marshal(live)
	if err != nil {
		return nil, err
	}
	var modified []byte
	switch a.PatchType {
	case types.JSONPatchType:
		patch, err := jsonpatch.DecodePatch(a.Patch)
		if err != nil {
			return nil, apierrors.NewBadRequest(err.Error())
		}
		if modified, err = patch.Apply(old); err != nil {
			return nil, apierrors.NewInvalid(gvk.GroupKind(), a.Name, field.ErrorList{field.Invalid(field.NewPath(""), string(a.Patch), err.Error())})
		}
	case types.MergePatchType:
		if modified, err = jsonpatch.MergePatch(old, a.Patch); err != nil {
			return nil, apierrors.NewBadRequest(err.Error())
		}
	case types.StrategicMergePatchType:
		goType, err := t.scheme.NewFor(gvk, schemes.Types)
		if err != nil || t.isCustom(gvk) {
			return nil, &apierrors.StatusError{ErrStatus: metav1.Status{
				Status:  metav1.StatusFailure,
				Code:    415,
				Reason:  metav1.StatusReasonUnsupportedMediaType,
				Message: fmt.Sprintf("the body of the request was in an unknown format - accepted media types include: %s, %s, %s", types.JSONPatchType, types.MergePatchType, types.ApplyPatchType),
			}}
		}
		if modified, err = strategicpatch.StrategicMergePatch(old, a.Patch, goType); err != nil {
			return nil, apierrors.NewBadRequest(err.Error())
		}
	default:
		return nil, apierrors.NewBadRequest(fmt.Sprintf("patch type %s is not supported", a.PatchType))
	}
	patched := &unstructured.Unstructured{}
	if err := patched.UnmarshalJSON(modified); err != nil {
		return nil, apierrors.NewBadRequest(err.Error())
	}
	out, warnings, err := v.patched(gvr, patched, ns, a.PatchOptions)
	return withWarnings(out, warnings), err
}

// admitFields drops an object's unknown fields, those its kind's Go type or
// a custom resource's schema doesn't have, and returns a warning of each,
// or, for field validation Strict, refuses them, as the API server does; and
// defaults a custom resource by its schema.
func (t *managedTracker) admitFields(gvk schema.GroupVersionKind, obj runtime.Object, validation string) ([]string, error) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return nil, nil
	}
	var unknown []string
	if ck := t.custom(gvk); ck != nil {
		unknown = ck.prune(u)
		ck.defaults(u)
		// defaults are decoded as JSON's numbers, as float64s
		if err := normalize(u); err != nil {
			return nil, err
		}
	} else if goType, err := t.scheme.NewFor(gvk, schemes.Types); err == nil {
		unknown = pruneUnknown(reflect.TypeOf(goType), u.Object, "", true)
	}
	if len(unknown) == 0 {
		return nil, nil
	}
	slices.Sort(unknown)
	msgs := make([]string, len(unknown))
	for i, p := range unknown {
		msgs[i] = fmt.Sprintf("unknown field %q", p)
	}
	switch validation {
	case metav1.FieldValidationStrict:
		return nil, apierrors.NewBadRequest(fmt.Sprintf("%s in version %q cannot be handled as a %s: strict decoding error: %s", gvk.Kind, gvk.Version, gvk.Kind, strings.Join(msgs, ", ")))
	case metav1.FieldValidationIgnore:
		return nil, nil
	}
	return msgs, nil
}

// leaves are the types of a Go type's values that are values, rather than
// objects of fields: those of their own JSON encoding.
var unmarshaler = reflect.TypeFor[json.Unmarshaler]()

// pruneUnknown returns the paths of a value's fields that a type doesn't
// have, removing them if prune, as the API server drops the fields a
// request's object has that its Go type doesn't.
func pruneUnknown(t reflect.Type, v any, path string, prune bool) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(unmarshaler) || t.Implements(unmarshaler) {
		return nil
	}
	var out []string
	switch t.Kind() {
	case reflect.Struct:
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		fields := jsonFields(t)
		for k, val := range m {
			p := k
			if path != "" {
				p = path + "." + k
			}
			ft, ok := fields[k]
			if !ok {
				out = append(out, p)
				if prune {
					delete(m, k)
				}
				continue
			}
			out = append(out, pruneUnknown(ft, val, p, prune)...)
		}
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		for k, val := range m {
			out = append(out, pruneUnknown(t.Elem(), val, path+"."+k, prune)...)
		}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		items, ok := v.([]any)
		if !ok {
			return nil
		}
		for i, item := range items {
			out = append(out, pruneUnknown(t.Elem(), item, path+"["+strconv.Itoa(i)+"]", prune)...)
		}
	}
	return out
}

// jsonFields returns the types of a struct's fields, by their JSON names,
// of those it embeds inline too.
func jsonFields(t reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if (f.Anonymous && name == "") || strings.Contains(opts, "inline") {
			if ft.Kind() == reflect.Struct {
				for k, v := range jsonFields(ft) {
					out[k] = v
				}
			}
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out[name] = f.Type
	}
	return out
}

// asStored returns an object as the API server stores it: of a kind with a
// Go type, other than a custom resource's, decoded into it and encoded
// again, so that it has what its type always encodes, such as a
// container's empty resources, as a write of it read back from the server
// has, and that a write of what was read changes nothing.
func (t *managedTracker) asStored(gvk schema.GroupVersionKind, u *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	if t.isCustom(gvk) {
		return u, nil
	}
	typed, err := t.scheme.NewFor(gvk, schemes.Types)
	if err != nil {
		return u, nil
	}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, typed); err != nil {
		return nil, apierrors.NewBadRequest(fmt.Sprintf("decoding %s %s: %v", gvk, u.GetName(), err))
	}
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(typed)
	if err != nil {
		return nil, err
	}
	out := &unstructured.Unstructured{Object: content}
	out.SetGroupVersionKind(gvk)
	return out, normalize(out)
}
