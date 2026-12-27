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
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clienttesting "k8s.io/client-go/testing"

	"reconciler.io/dies/client/v2/internal/selectable"
)

// The fake lists as the API server does: of the objects its label and field
// selectors select, by the fields each kind is selected by, in pages of a
// limit, continued by a token, in the order of their namespaces and names.

// fieldsOf returns the fields of an object that field selectors select by,
// of its kind.
func (t *managedTracker) fieldsOf(gvk schema.GroupVersionKind, u *unstructured.Unstructured) fields.Set {
	set := fields.Set{"metadata.name": u.GetName(), "metadata.namespace": u.GetNamespace()}
	for _, f := range t.selectable(gvk) {
		set[f] = selectable.Value(gvk.GroupKind(), f, u)
	}
	return set
}

// selectable returns the fields a kind's objects are selected by, other
// than metadata.name and metadata.namespace.
func (t *managedTracker) selectable(gvk schema.GroupVersionKind) []string {
	if ck := t.custom(gvk); ck != nil {
		return ck.selectable
	}
	return selectable.Fields(gvk.GroupKind())
}

// checkSelectors refuses selectors that don't parse, as the API server does,
// where client-go's fake actions panic.
func checkSelectors(opts metav1.ListOptions) error {
	if _, err := labels.Parse(opts.LabelSelector); err != nil {
		return apierrors.NewBadRequest(err.Error())
	}
	if _, err := fields.ParseSelector(opts.FieldSelector); err != nil {
		return apierrors.NewBadRequest(err.Error())
	}
	return nil
}

// checkFields refuses a field selector of a field the kind isn't selected
// by, as the API server does.
func (t *managedTracker) checkFields(gvk schema.GroupVersionKind, sel fields.Selector) error {
	if sel == nil {
		return nil
	}
	known := t.selectable(gvk)
	for _, r := range sel.Requirements() {
		if r.Field == "metadata.name" || r.Field == "metadata.namespace" || slices.Contains(known, r.Field) {
			continue
		}
		return apierrors.NewBadRequest(fmt.Sprintf("field label not supported: %s", r.Field))
	}
	return nil
}

// selects returns whether an object is selected by label and field
// selectors.
func (t *managedTracker) selects(gvk schema.GroupVersionKind, u *unstructured.Unstructured, ls labels.Selector, fs fields.Selector) bool {
	if ls != nil && !ls.Matches(labels.Set(u.GetLabels())) {
		return false
	}
	return fs == nil || fs.Empty() || fs.Matches(t.fieldsOf(gvk, u))
}

// continueToken is where a list's next page starts: after the object of
// a key, of the list's resource version.
type continueToken struct {
	ResourceVersion string `json:"rv"`
	After           string `json:"after"`
}

// serveList lists the objects of a resource its selectors select, in a
// page if it has a limit.
func (t *managedTracker) serveList(a clienttesting.ListActionImpl) (runtime.Object, error) {
	gvr, ns, gvk := a.GetResource(), a.GetNamespace(), a.GetKind()
	ls, fs := a.ListRestrictions.Labels, a.ListRestrictions.Fields
	if err := t.checkFields(gvk, fs); err != nil {
		return nil, err
	}
	obj, err := t.List(gvr, gvk, ns)
	if err != nil {
		return nil, err
	}
	all, ok := obj.(*unstructured.UnstructuredList)
	if !ok {
		return nil, fmt.Errorf("fake: listed a %T", obj)
	}
	out := &unstructured.UnstructuredList{Object: all.Object}
	out.SetGroupVersionKind(gvk.GroupVersion().WithKind(gvk.Kind + "List"))
	for _, item := range all.Items {
		if t.selects(gvk, &item, ls, fs) {
			out.Items = append(out.Items, item)
		}
	}
	key := func(u *unstructured.Unstructured) string { return u.GetNamespace() + "/" + u.GetName() }
	slices.SortFunc(out.Items, func(a, b unstructured.Unstructured) int { return strings.Compare(key(&a), key(&b)) })
	rv := strconv.FormatInt(t.rv.Load(), 10)
	opts := a.ListOptions
	if opts.Continue != "" {
		raw, err := base64.RawURLEncoding.DecodeString(opts.Continue)
		var tok continueToken
		if err != nil || json.Unmarshal(raw, &tok) != nil {
			return nil, apierrors.NewBadRequest("continue key is not valid")
		}
		rv = tok.ResourceVersion
		i := slices.IndexFunc(out.Items, func(u unstructured.Unstructured) bool { return key(&u) > tok.After })
		if i < 0 {
			i = len(out.Items)
		}
		out.Items = out.Items[i:]
	}
	out.SetResourceVersion(rv)
	out.SetContinue("")
	if opts.Limit > 0 && int64(len(out.Items)) > opts.Limit {
		rest := int64(len(out.Items)) - opts.Limit
		out.Items = out.Items[:opts.Limit]
		raw, _ := json.Marshal(continueToken{ResourceVersion: rv, After: key(&out.Items[len(out.Items)-1])})
		out.SetContinue(base64.RawURLEncoding.EncodeToString(raw))
		out.SetRemainingItemCount(&rest)
	}
	return out, nil
}
