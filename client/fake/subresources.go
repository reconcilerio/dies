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
	"strings"
	"time"

	jsonpatch "gopkg.in/evanphx/json-patch.v4"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/managedfields"
	clienttesting "k8s.io/client-go/testing"
)

// Subresources. The fake serves these, of a kind whose resource serves them:
//
//   - of the object's own type, each writing only its fields, which a write
//     of the main resource keeps: status, the status; approval, a
//     certificate signing request's conditions; finalize, a namespace's
//     finalizers; and ephemeralcontainers, a pod's ephemeral containers;
//   - scale, of an autoscaling/v1 Scale of the object's replicas, at a
//     built-in kind's .spec.replicas and .status.replicas, its selector
//     its .spec.selector's, or a custom resource's paths;
//   - eviction, which deletes the pod, as a delete would, without checking
//     disruption budgets;
//   - binding, which binds a pod to a node;
//   - token, which returns a token for a service account, of a counter,
//     so that tests can expect it.
//
// Others, such as a pod's resize, logs or exec, aren't served.

// sameType are the subresources of the object's own type the fake serves,
// by the path of the fields each writes.
var sameType = map[string][]string{
	"status":              {"status"},
	"approval":            {"status", "conditions"},
	"finalize":            {"spec", "finalizers"},
	"ephemeralcontainers": {"spec", "ephemeralContainers"},
}

// bodies are the subresources of another type the fake serves, by the verbs
// each serves.
var bodies = map[string][]string{
	"scale":    {"get", "update", "patch"},
	"eviction": {"create"},
	"binding":  {"create"},
	"token":    {"create"},
}

// written returns the paths of the fields that a kind's subresources of its
// own type write, which a write of the main resource keeps, by subresource.
func (t *managedTracker) written(gvk schema.GroupVersionKind) map[string][]string {
	r, ok := t.resource(gvk)
	if !ok {
		return nil
	}
	out := map[string][]string{}
	for _, sub := range r.Subresources {
		if p, ok := sameType[sub]; ok {
			out[sub] = p
		}
	}
	return out
}

// serveBody serves a request of a subresource of another type than the
// object's.
func (t *managedTracker) serveBody(action clienttesting.Action) (runtime.Object, error) {
	switch action.GetSubresource() {
	case "scale":
		return t.serveScale(action)
	case "eviction":
		return t.evict(action.(clienttesting.CreateActionImpl))
	case "binding":
		return t.bind(action.(clienttesting.CreateActionImpl))
	case "token":
		return t.token(action.(clienttesting.CreateActionImpl))
	}
	return nil, apierrors.NewMethodNotSupported(action.GetResource().GroupResource(), action.GetVerb())
}

// success is the Status of a subresource that responds with one.
func success() *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Status", "metadata": map[string]any{}, "status": metav1.StatusSuccess, "code": int64(201),
	}}
}

// body returns a request's body as an unstructured object, as an API
// server's JSON decodes it.
func body(obj runtime.Object) (*unstructured.Unstructured, error) {
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: content}
	return u, normalize(u)
}

// scalePaths returns where the values of a kind's scale subresource are.
func (t *managedTracker) scalePaths(gvk schema.GroupVersionKind) (spec, status []string, selector []string) {
	spec, status = []string{"spec", "replicas"}, []string{"status", "replicas"}
	if r, _ := t.resource(gvk); r.Scale != nil {
		sc := r.Scale
		if sc.SpecReplicasPath != "" {
			spec = jsonPath(sc.SpecReplicasPath)
		}
		if sc.StatusReplicasPath != "" {
			status = jsonPath(sc.StatusReplicasPath)
		}
		if sc.LabelSelectorPath != "" {
			selector = jsonPath(sc.LabelSelectorPath)
		}
	}
	return spec, status, selector
}

func jsonPath(p string) []string { return strings.Split(strings.TrimPrefix(p, "."), ".") }

// scaleOf returns the Scale of an object.
func (t *managedTracker) scaleOf(gvk schema.GroupVersionKind, u *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	specPath, statusPath, selectorPath := t.scalePaths(gvk)
	s := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "autoscaling/v1", "kind": "Scale"}}
	s.SetName(u.GetName())
	s.SetNamespace(u.GetNamespace())
	s.SetUID(u.GetUID())
	s.SetResourceVersion(u.GetResourceVersion())
	s.SetCreationTimestamp(u.GetCreationTimestamp())
	spec, _, _ := unstructured.NestedFieldNoCopy(u.Object, specPath...)
	status, _, _ := unstructured.NestedFieldNoCopy(u.Object, statusPath...)
	_ = unstructured.SetNestedField(s.Object, replicas(spec), "spec", "replicas")
	_ = unstructured.SetNestedField(s.Object, replicas(status), "status", "replicas")
	var selector string
	if selectorPath != nil {
		selector, _, _ = unstructured.NestedString(u.Object, selectorPath...)
	} else if sel, ok, _ := unstructured.NestedFieldNoCopy(u.Object, "spec", "selector"); ok {
		m, _ := sel.(map[string]any)
		if _, ok := m["matchLabels"]; ok || m["matchExpressions"] != nil {
			var ls metav1.LabelSelector
			if err := runtime.DefaultUnstructuredConverter.FromUnstructured(m, &ls); err != nil {
				return nil, err
			}
			parsed, err := metav1.LabelSelectorAsSelector(&ls)
			if err != nil {
				return nil, err
			}
			selector = parsed.String()
		} else {
			set := labels.Set{}
			for k, v := range m {
				set[k], _ = v.(string)
			}
			selector = labels.SelectorFromSet(set).String()
		}
	}
	if selector != "" {
		_ = unstructured.SetNestedField(s.Object, selector, "status", "selector")
	}
	return s, nil
}

func replicas(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return 0
}

// serveScale gets, updates or patches the Scale of an object.
func (t *managedTracker) serveScale(action clienttesting.Action) (runtime.Object, error) {
	gvr, ns := action.GetResource(), action.GetNamespace()
	gvk, err := t.mapper.KindFor(gvr)
	if err != nil {
		return nil, err
	}
	var name, manager string
	var scale *unstructured.Unstructured
	switch a := action.(type) {
	case clienttesting.GetActionImpl:
		name = a.GetName()
	case clienttesting.UpdateActionImpl:
		if scale, err = body(a.GetObject()); err != nil {
			return nil, apierrors.NewBadRequest(err.Error())
		}
		name, manager = scale.GetName(), a.UpdateOptions.FieldManager
	case clienttesting.PatchActionImpl:
		name, manager = a.GetName(), a.PatchOptions.FieldManager
	default:
		return nil, apierrors.NewMethodNotSupported(gvr.GroupResource(), action.GetVerb())
	}
	live, exists, err := t.live(gvr, gvk, ns, name)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, apierrors.NewNotFound(gvr.GroupResource(), name)
	}
	current, err := t.scaleOf(gvk, live)
	if err != nil {
		return nil, err
	}
	switch a := action.(type) {
	case clienttesting.GetActionImpl:
		return current, nil
	case clienttesting.PatchActionImpl:
		if scale, err = patchScale(current, a.GetPatchType(), a.GetPatch()); err != nil {
			return nil, apierrors.NewBadRequest(err.Error())
		}
	}
	if rv := scale.GetResourceVersion(); rv != "" && rv != live.GetResourceVersion() {
		return nil, apierrors.NewConflict(gvr.GroupResource(), name, fmt.Errorf("the object has been modified; please apply your changes to the latest version and try again"))
	}
	n, _, _ := unstructured.NestedFieldNoCopy(scale.Object, "spec", "replicas")
	specPath, _, _ := t.scalePaths(gvk)
	scaled := live.DeepCopy()
	if err := unstructured.SetNestedField(scaled.Object, replicas(n), specPath...); err != nil {
		return nil, err
	}
	out, err := t.writeOver(gvr, ns, "scale", scaled, manager)
	if err != nil {
		return nil, err
	}
	return t.scaleOf(gvk, out)
}

// patchScale applies a patch to a Scale: a JSON patch, or, as a Scale has no
// lists, any other as a merge patch.
func patchScale(current *unstructured.Unstructured, pt types.PatchType, patch []byte) (*unstructured.Unstructured, error) {
	orig, err := current.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var patched []byte
	if pt == types.JSONPatchType {
		p, err := jsonpatch.DecodePatch(patch)
		if err != nil {
			return nil, err
		}
		if patched, err = p.Apply(orig); err != nil {
			return nil, err
		}
	} else if patched, err = jsonpatch.MergePatch(orig, patch); err != nil {
		return nil, err
	}
	out := &unstructured.Unstructured{}
	return out, out.UnmarshalJSON(patched)
}

// writeOver writes an object made of the held object to a subresource, as
// manager, and holds it.
func (t *managedTracker) writeOver(gvr schema.GroupVersionResource, ns, sub string, obj *unstructured.Unstructured, manager string) (*unstructured.Unstructured, error) {
	out, _, _, err := t.write(gvr, ns, sub, obj, writeOptions{}, func(mgr *managedfields.FieldManager, live runtime.Object) (runtime.Object, error) {
		return mgr.Update(live, obj, manager)
	})
	if err != nil {
		return nil, err
	}
	return out, t.Update(gvr, out, ns, metav1.UpdateOptions{FieldManager: manager})
}

// evict deletes a pod, as its Eviction's delete options say.
func (t *managedTracker) evict(action clienttesting.CreateActionImpl) (runtime.Object, error) {
	eviction, err := body(action.GetObject())
	if err != nil {
		return nil, apierrors.NewBadRequest(err.Error())
	}
	var opts metav1.DeleteOptions
	if raw, ok, _ := unstructured.NestedMap(eviction.Object, "deleteOptions"); ok {
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &opts); err != nil {
			return nil, apierrors.NewBadRequest(err.Error())
		}
	}
	if err := t.delete(action.GetResource(), action.GetNamespace(), action.Name, opts); err != nil {
		return nil, err
	}
	return success(), nil
}

// bind binds a pod to the node of its Binding's target, unless it is bound.
func (t *managedTracker) bind(action clienttesting.CreateActionImpl) (runtime.Object, error) {
	binding, err := body(action.GetObject())
	if err != nil {
		return nil, apierrors.NewBadRequest(err.Error())
	}
	gvr, ns, name := action.GetResource(), action.GetNamespace(), action.Name
	node, _, _ := unstructured.NestedString(binding.Object, "target", "name")
	if node == "" {
		return nil, apierrors.NewBadRequest("a binding needs a target")
	}
	live, exists, err := t.live(gvr, schema.GroupVersionKind{}, ns, name)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, apierrors.NewNotFound(gvr.GroupResource(), name)
	}
	if bound, _, _ := unstructured.NestedString(live.Object, "spec", "nodeName"); bound != "" {
		return nil, apierrors.NewConflict(gvr.GroupResource(), name, fmt.Errorf("pod %s is already assigned to node %q", name, bound))
	}
	bound := live.DeepCopy()
	if err := unstructured.SetNestedField(bound.Object, node, "spec", "nodeName"); err != nil {
		return nil, err
	}
	if _, err := t.writeOver(gvr, ns, "binding", bound, action.CreateOptions.FieldManager); err != nil {
		return nil, err
	}
	return success(), nil
}

// token returns a TokenRequest of a service account, with a token of a
// counter, so that tests can expect it, expiring as it asks, or in an hour.
func (t *managedTracker) token(action clienttesting.CreateActionImpl) (runtime.Object, error) {
	request, err := body(action.GetObject())
	if err != nil {
		return nil, apierrors.NewBadRequest(err.Error())
	}
	gvr, ns, name := action.GetResource(), action.GetNamespace(), action.Name
	if _, exists, err := t.live(gvr, schema.GroupVersionKind{}, ns, name); err != nil {
		return nil, err
	} else if !exists {
		return nil, apierrors.NewNotFound(gvr.GroupResource(), name)
	}
	seconds, ok, _ := unstructured.NestedInt64(request.Object, "spec", "expirationSeconds")
	if !ok || seconds == 0 {
		seconds = 3600
		_ = unstructured.SetNestedField(request.Object, seconds, "spec", "expirationSeconds")
	}
	request.SetName(name)
	request.SetNamespace(ns)
	expires := metav1.NewTime(t.now().Add(time.Duration(seconds) * time.Second))
	ts, err := json.Marshal(expires)
	if err != nil {
		return nil, err
	}
	_ = unstructured.SetNestedField(request.Object, fmt.Sprintf("fake-token-%s-%s-%03d", ns, name, t.tokens.Add(1)), "status", "token")
	_ = unstructured.SetNestedField(request.Object, strings.Trim(string(ts), "\""), "status", "expirationTimestamp")
	return request, nil
}
