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

	"fmt"
	"github.com/go-logr/logr"
	"maps"
	"strings"
	"sync"

	apiextensionsv1 "k8s.io/apiextensions-api/pkg/apis/apiextensions/v1"
	"k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	// the conversions between the v1 types and the internal ones, which
	// k8s.io/apiextensions-api, of the v1 types alone, doesn't have
	apiextensionsconversion "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	structuralschema "k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	apiextensionscel "k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	structuralpruning "k8s.io/apiextensions-apiserver/pkg/apiserver/schema/pruning"
	apiextensionsvalidation "k8s.io/apiextensions-apiserver/pkg/apiserver/validation"
	generatedopenapi "k8s.io/apiextensions-apiserver/pkg/generated/openapi"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/managedfields"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/apimachinery/pkg/watch"
	celconfig "k8s.io/apiserver/pkg/apis/cel"
	k8sdynamic "k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"

	"k8s.io/kube-openapi/pkg/validation/spec"
	"sigs.k8s.io/structured-merge-diff/v7/typed"

	"reconciler.io/dies/v2/die/schemes"
)

// A custom resource definition written to the fake defines its kinds, as
// the API server's does: each version it serves is served, of its names,
// scope and subresources, and it is accepted and established. Deleting it
// deletes its kinds' objects, and they are no longer served.

var crdGVR = apiextensionsv1.SchemeGroupVersion.WithResource("customresourcedefinitions")

// resource returns how a kind is served.
func (t *managedTracker) resource(gvk schema.GroupVersionKind) (schemes.Resource, bool) {
	t.rmu.RLock()
	defer t.rmu.RUnlock()
	r, ok := t.resources[gvk]
	return r, ok
}

// define serves the kinds of a custom resource definition written, and
// accepts and establishes it.
func (t *managedTracker) define(name string) error {
	obj, err := t.Get(crdGVR, "", name)
	if apierrors.IsNotFound(err) {
		return t.undefine(name)
	}
	if err != nil {
		return err
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return fmt.Errorf("fake: a custom resource definition held as a %T", obj)
	}
	if u.GetDeletionTimestamp() != nil {
		return nil
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.UnstructuredContent(), &crd); err != nil {
		return fmt.Errorf("fake: decoding the custom resource definition %s: %w", name, err)
	}
	kinds := map[schema.GroupVersionKind]schemes.Resource{}
	customs := map[schema.GroupVersionKind]*customKind{}
	var stored []string
	storage := ""
	for _, v := range crd.Spec.Versions {
		if v.Storage {
			stored = append(stored, v.Name)
			storage = v.Name
		}
	}
	for _, v := range crd.Spec.Versions {
		if !v.Served {
			continue
		}
		gvk := schema.GroupVersionKind{Group: crd.Spec.Group, Version: v.Name, Kind: crd.Spec.Names.Kind}
		ck, err := newCustomKind(&crd, v, gvk, storage)
		if err != nil {
			return apierrors.NewInvalid(apiextensionsv1.Kind("CustomResourceDefinition"), name, field.ErrorList{field.Invalid(field.NewPath("spec", "versions"), v.Name, err.Error())})
		}
		customs[gvk] = ck
		r := schemes.Resource{
			Plural:     crd.Spec.Names.Plural,
			Singular:   crd.Spec.Names.Singular,
			Namespaced: crd.Spec.Scope == apiextensionsv1.NamespaceScoped,
		}
		if sub := v.Subresources; sub != nil {
			if sub.Status != nil {
				r.Subresources = append(r.Subresources, "status")
			}
			if sc := sub.Scale; sc != nil {
				r.Subresources = append(r.Subresources, "scale")
				r.Scale = &schemes.Scale{SpecReplicasPath: sc.SpecReplicasPath, StatusReplicasPath: sc.StatusReplicasPath}
				if sc.LabelSelectorPath != nil {
					r.Scale.LabelSelectorPath = *sc.LabelSelectorPath
				}
			}
		}
		kinds[schema.GroupVersionKind{Group: crd.Spec.Group, Version: v.Name, Kind: crd.Spec.Names.Kind}] = r
	}

	t.rmu.Lock()
	for gvk := range t.defined[name] {
		delete(t.resources, gvk)
		delete(t.customs, gvk)
	}
	maps.Copy(t.resources, kinds)
	maps.Copy(t.customs, customs)
	t.defined[name] = kinds
	learned := map[schema.GroupVersionKind]schemes.Resource{}
	for _, ks := range t.defined {
		maps.Copy(learned, ks)
	}
	t.rmu.Unlock()
	if m, ok := t.mapper.(*learningMapper); ok {
		m.learn(learned)
	}

	// accepted and established, as the API server says once it serves it
	if established(&crd) {
		return nil
	}
	crd.Status.AcceptedNames = crd.Spec.Names
	crd.Status.StoredVersions = stored
	now := t.now()
	crd.Status.Conditions = []apiextensionsv1.CustomResourceDefinitionCondition{
		{Type: apiextensionsv1.NamesAccepted, Status: apiextensionsv1.ConditionTrue, Reason: "NoConflicts", Message: "no conflicts found", LastTransitionTime: now},
		{Type: apiextensionsv1.Established, Status: apiextensionsv1.ConditionTrue, Reason: "InitialNamesAccepted", Message: "the initial names have been accepted", LastTransitionTime: now},
	}
	status, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&crd.Status)
	if err != nil {
		return err
	}
	u = u.DeepCopy()
	u.Object["status"] = status
	u.SetResourceVersion(t.nextResourceVersion())
	return t.Update(crdGVR, u, "")
}

func established(crd *apiextensionsv1.CustomResourceDefinition) bool {
	for _, c := range crd.Status.Conditions {
		if c.Type == apiextensionsv1.Established && c.Status == apiextensionsv1.ConditionTrue {
			return crd.Status.AcceptedNames.Kind == crd.Spec.Names.Kind
		}
	}
	return false
}

// undefine no longer serves the kinds of a custom resource definition
// deleted, and deletes their objects.
func (t *managedTracker) undefine(name string) error {
	t.rmu.Lock()
	kinds := t.defined[name]
	delete(t.defined, name)
	for gvk := range kinds {
		delete(t.resources, gvk)
		delete(t.customs, gvk)
	}
	learned := map[schema.GroupVersionKind]schemes.Resource{}
	for _, ks := range t.defined {
		maps.Copy(learned, ks)
	}
	t.rmu.Unlock()
	for gvk, r := range kinds {
		gvr := gvk.GroupVersion().WithResource(r.Named(gvk).Plural)
		l, err := t.List(gvr, gvk, "")
		if err != nil {
			continue
		}
		items, err := meta.ExtractList(l)
		if err != nil {
			return err
		}
		for _, item := range items {
			o, err := meta.Accessor(item)
			if err != nil {
				return err
			}
			if err := t.Delete(gvr, o.GetNamespace(), o.GetName()); err != nil && !apierrors.IsNotFound(err) {
				return err
			}
		}
	}
	if m, ok := t.mapper.(*learningMapper); ok {
		m.learn(learned)
	}
	return nil
}

// learningMapper maps kinds by those learned, of the custom resource
// definitions written, and then by another mapper.
type learningMapper struct {
	base meta.RESTMapper

	mu      sync.RWMutex
	learned meta.RESTMapper
}

var _ meta.RESTMapper = (*learningMapper)(nil)

// learn maps by the kinds learned, of all the definitions written.
func (m *learningMapper) learn(kinds map[schema.GroupVersionKind]schemes.Resource) {
	var learned meta.RESTMapper
	if len(kinds) > 0 {
		learned = schemes.MapperOf(kinds)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.learned = learned
}

func (m *learningMapper) current() meta.RESTMapper {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.learned == nil {
		return m.base
	}
	return meta.FirstHitRESTMapper{MultiRESTMapper: meta.MultiRESTMapper{m.learned, m.base}}
}

func (m *learningMapper) KindFor(resource schema.GroupVersionResource) (schema.GroupVersionKind, error) {
	return m.current().KindFor(resource)
}

func (m *learningMapper) KindsFor(resource schema.GroupVersionResource) ([]schema.GroupVersionKind, error) {
	return m.current().KindsFor(resource)
}

func (m *learningMapper) ResourceFor(input schema.GroupVersionResource) (schema.GroupVersionResource, error) {
	return m.current().ResourceFor(input)
}

func (m *learningMapper) ResourcesFor(input schema.GroupVersionResource) ([]schema.GroupVersionResource, error) {
	return m.current().ResourcesFor(input)
}

func (m *learningMapper) RESTMapping(gk schema.GroupKind, versions ...string) (*meta.RESTMapping, error) {
	return m.current().RESTMapping(gk, versions...)
}

func (m *learningMapper) RESTMappings(gk schema.GroupKind, versions ...string) ([]*meta.RESTMapping, error) {
	return m.current().RESTMappings(gk, versions...)
}

func (m *learningMapper) ResourceSingularizer(resource string) (string, error) {
	return m.current().ResourceSingularizer(resource)
}

// anyKind is the scheme of the objects the tracker holds: unstructured
// objects of any kind, so that kinds defined later are held too.
type anyKind struct{}

var _ clienttesting.ObjectScheme = anyKind{}

func (anyKind) New(gvk schema.GroupVersionKind) (runtime.Object, error) {
	if strings.HasSuffix(gvk.Kind, "List") {
		l := &unstructured.UnstructuredList{}
		l.SetGroupVersionKind(gvk)
		return l, nil
	}
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(gvk)
	return u, nil
}

func (anyKind) ObjectKinds(obj runtime.Object) ([]schema.GroupVersionKind, bool, error) {
	gvk := obj.GetObjectKind().GroupVersionKind()
	if gvk.Empty() {
		return nil, false, fmt.Errorf("fake: a %T without a kind", obj)
	}
	return []schema.GroupVersionKind{gvk}, false, nil
}

func (anyKind) Recognizes(schema.GroupVersionKind) bool { return true }

// lister is the fake dynamic client, of which lists of any resource the
// mapper knows are served, rather than only those it was made knowing,
// and others panic; and the warnings of a write's response are logged by
// the logger of its context, as a real server's are, and recorded.
type lister struct {
	*dynamicfake.FakeDynamicClient
	mapper   meta.RESTMapper
	warnings *warningLog
}

func (l lister) Resource(gvr schema.GroupVersionResource) k8sdynamic.NamespaceableResourceInterface {
	return listerResource{NamespaceableResourceInterface: l.FakeDynamicClient.Resource(gvr), l: l, gvr: gvr}
}

type listerResource struct {
	k8sdynamic.NamespaceableResourceInterface
	l   lister
	gvr schema.GroupVersionResource
}

func (r listerResource) Namespace(ns string) k8sdynamic.ResourceInterface {
	return namespacedLister{ResourceInterface: r.NamespaceableResourceInterface.Namespace(ns), l: r.l, gvr: r.gvr, namespace: ns}
}

func (r listerResource) List(ctx context.Context, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	return r.l.list(r.gvr, "", opts)
}

func (r listerResource) Watch(ctx context.Context, opts metav1.ListOptions) (watch.Interface, error) {
	if err := checkSelectors(opts); err != nil {
		return nil, err
	}
	return endWith(ctx)(r.NamespaceableResourceInterface.Watch(ctx, opts))
}

func (r listerResource) DeleteCollection(ctx context.Context, opts metav1.DeleteOptions, listOpts metav1.ListOptions) error {
	if err := checkSelectors(listOpts); err != nil {
		return err
	}
	return r.NamespaceableResourceInterface.DeleteCollection(ctx, opts, listOpts)
}

func (r listerResource) Create(ctx context.Context, obj *unstructured.Unstructured, opts metav1.CreateOptions, subresources ...string) (*unstructured.Unstructured, error) {
	return r.l.warned(ctx)(r.NamespaceableResourceInterface.Create(ctx, obj, opts, subresources...))
}

func (r listerResource) Update(ctx context.Context, obj *unstructured.Unstructured, opts metav1.UpdateOptions, subresources ...string) (*unstructured.Unstructured, error) {
	return r.l.warned(ctx)(r.NamespaceableResourceInterface.Update(ctx, obj, opts, subresources...))
}

func (r listerResource) Patch(ctx context.Context, name string, pt types.PatchType, data []byte, opts metav1.PatchOptions, subresources ...string) (*unstructured.Unstructured, error) {
	return r.l.warned(ctx)(r.NamespaceableResourceInterface.Patch(ctx, name, pt, data, opts, subresources...))
}

type namespacedLister struct {
	k8sdynamic.ResourceInterface
	l         lister
	gvr       schema.GroupVersionResource
	namespace string
}

func (r namespacedLister) List(ctx context.Context, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	return r.l.list(r.gvr, r.namespace, opts)
}

func (r namespacedLister) Watch(ctx context.Context, opts metav1.ListOptions) (watch.Interface, error) {
	if err := checkSelectors(opts); err != nil {
		return nil, err
	}
	return endWith(ctx)(r.ResourceInterface.Watch(ctx, opts))
}

func (r namespacedLister) DeleteCollection(ctx context.Context, opts metav1.DeleteOptions, listOpts metav1.ListOptions) error {
	if err := checkSelectors(listOpts); err != nil {
		return err
	}
	return r.ResourceInterface.DeleteCollection(ctx, opts, listOpts)
}

func (r namespacedLister) Create(ctx context.Context, obj *unstructured.Unstructured, opts metav1.CreateOptions, subresources ...string) (*unstructured.Unstructured, error) {
	return r.l.warned(ctx)(r.ResourceInterface.Create(ctx, obj, opts, subresources...))
}

func (r namespacedLister) Update(ctx context.Context, obj *unstructured.Unstructured, opts metav1.UpdateOptions, subresources ...string) (*unstructured.Unstructured, error) {
	return r.l.warned(ctx)(r.ResourceInterface.Update(ctx, obj, opts, subresources...))
}

func (r namespacedLister) Patch(ctx context.Context, name string, pt types.PatchType, data []byte, opts metav1.PatchOptions, subresources ...string) (*unstructured.Unstructured, error) {
	return r.l.warned(ctx)(r.ResourceInterface.Patch(ctx, name, pt, data, opts, subresources...))
}

// endWith returns a function that stops a watch once a request's context is
// done, as the connection of a real server's watch ends with it, which the
// fake dynamic client's doesn't.
func endWith(ctx context.Context) func(watch.Interface, error) (watch.Interface, error) {
	return func(w watch.Interface, err error) (watch.Interface, error) {
		if err != nil {
			return nil, err
		}
		return &contextWatch{Interface: w, forget: context.AfterFunc(ctx, w.Stop)}, nil
	}
}

type contextWatch struct {
	watch.Interface
	forget func() bool
}

func (w *contextWatch) Stop() {
	w.forget()
	w.Interface.Stop()
}

// warned returns a function that takes the warnings of a response, and
// logs them by the logger of a request's context, as the dynamic client's
// WarningLogger logs a real server's, and records them.
func (l lister) warned(ctx context.Context) func(*unstructured.Unstructured, error) (*unstructured.Unstructured, error) {
	return func(u *unstructured.Unstructured, err error) (*unstructured.Unstructured, error) {
		for _, w := range takeWarnings(u) {
			logr.FromContextOrDiscard(ctx).Info("warning from the API server", "warning", w, "agent", "fake")
			l.warnings.add(w)
		}
		return u, err
	}
}

// warningLog is the warnings of the fake's responses.
type warningLog struct {
	mu   sync.Mutex
	list []string
}

func (w *warningLog) add(s string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.list = append(w.list, s)
}

// IsWatchListSemanticsUnSupported reports that the fake streams lists, as
// the API server does, so that informers' reflectors stream them.
func (l lister) IsWatchListSemanticsUnSupported() bool { return false }

// list lists a resource by the fake's reactions, as the fake dynamic client
// does, of the kind the mapper maps it to.
func (l lister) list(gvr schema.GroupVersionResource, namespace string, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	if err := checkSelectors(opts); err != nil {
		return nil, err
	}
	gvk, err := l.mapper.KindFor(gvr)
	if err != nil {
		return nil, err
	}
	var action clienttesting.Action
	if namespace == "" {
		action = clienttesting.NewRootListActionWithOptions(gvr, gvk, opts)
	} else {
		action = clienttesting.NewListActionWithOptions(gvr, gvk, namespace, opts)
	}
	obj, err := l.Invokes(action, &metav1.Status{Status: "dynamic list fail"})
	if obj == nil || err != nil {
		return nil, err
	}
	all, ok := obj.(*unstructured.UnstructuredList)
	if !ok {
		return nil, fmt.Errorf("fake: listed a %T", obj)
	}
	sel, _, _ := clienttesting.ExtractFromListOptions(opts)
	if sel == nil {
		sel = labels.Everything()
	}
	out := &unstructured.UnstructuredList{Object: all.Object}
	out.SetGroupVersionKind(gvk.GroupVersion().WithKind(gvk.Kind + "List"))
	for _, item := range all.Items {
		if sel.Matches(labels.Set(item.GetLabels())) {
			out.Items = append(out.Items, item)
		}
	}
	return out, nil
}

// customKind is a kind a custom resource definition defines, of a version
// it serves: its schema, which prunes, defaults and validates its objects,
// and merges their fields, its selectable fields, and the version its
// objects are stored as.
type customKind struct {
	gvk     schema.GroupVersionKind
	storage string
	// webhook is set for a definition whose conversion is a webhook's,
	// which the fake calls only if given one, WithConversion
	webhook bool
	// structural is the version's schema, or nil if it has none
	structural      *structuralschema.Structural
	preserveUnknown bool
	// validator validates by the schema, as the API server does: ratcheting
	// an update, of the formats the server supports; rules by its CEL rules
	validator apiextensionsvalidation.SchemaValidator
	rules     *apiextensionscel.Validator
	types     managedfields.TypeConverter
	// selectable are the fields, other than metadata.name and
	// metadata.namespace, its objects are selected by
	selectable []string
}

func newCustomKind(crd *apiextensionsv1.CustomResourceDefinition, v apiextensionsv1.CustomResourceDefinitionVersion, gvk schema.GroupVersionKind, storage string) (*customKind, error) {
	ck := &customKind{gvk: gvk, storage: storage, preserveUnknown: crd.Spec.PreserveUnknownFields}
	ck.webhook = crd.Spec.Conversion != nil && crd.Spec.Conversion.Strategy == apiextensionsv1.WebhookConverter
	for _, f := range v.SelectableFields {
		ck.selectable = append(ck.selectable, strings.TrimPrefix(f.JSONPath, "."))
	}
	if v.Schema == nil || v.Schema.OpenAPIV3Schema == nil {
		return ck, nil
	}
	internal := &apiextensions.CustomResourceValidation{}
	if err := apiextensionsconversion.Convert_v1_CustomResourceValidation_To_apiextensions_CustomResourceValidation(v.Schema, internal, nil); err != nil {
		return nil, err
	}
	s, err := structuralschema.NewStructural(internal.OpenAPIV3Schema)
	if err != nil {
		if ck.preserveUnknown {
			return ck, nil
		}
		return nil, err
	}
	ck.structural = s
	if ck.validator, _, err = apiextensionsvalidation.NewSchemaValidator(internal.OpenAPIV3Schema); err != nil {
		return nil, err
	}
	ck.rules = apiextensionscel.NewValidator(s, true, celconfig.PerCallLimit)
	if ck.types, err = customTypeConverter(gvk, s, ck.preserveUnknown); err != nil {
		return nil, err
	}
	return ck, nil
}

// customTypeConverter returns the type converter of a kind's schema, of
// which the field manager merges its objects' fields: its list maps by
// their keys, its metadata by ObjectMeta's, and so on, as the API server's
// is built, of the version's schema, as its OpenAPI has it, and meta/v1's.
func customTypeConverter(gvk schema.GroupVersionKind, s *structuralschema.Structural, preserveUnknown bool) (managedfields.TypeConverter, error) {
	root := s.ToKubeOpenAPI()
	if root.Properties == nil {
		root.Properties = map[string]spec.Schema{}
	}
	str := spec.Schema{SchemaProps: spec.SchemaProps{Type: []string{"string"}}}
	root.Properties["apiVersion"] = str
	root.Properties["kind"] = str
	root.Properties["metadata"] = spec.Schema{SchemaProps: spec.SchemaProps{Ref: spec.MustCreateRef("#/components/schemas/" + metav1.ObjectMeta{}.OpenAPIModelName())}}
	root.AddExtension("x-kubernetes-group-version-kind", []any{map[string]any{"group": gvk.Group, "version": gvk.Version, "kind": gvk.Kind}})
	models := maps.Clone(metaModels())
	models[strings.Join([]string{gvk.Group, gvk.Version, gvk.Kind}, ".")] = root
	return managedfields.NewTypeConverter(models, preserveUnknown)
}

// metaModels are the OpenAPI models of meta/v1's types, which a custom
// resource's refer to, of its metadata, as the API server has them.
var metaModels = sync.OnceValue(func() map[string]*spec.Schema {
	ref := func(name string) spec.Ref { return spec.MustCreateRef("#/components/schemas/" + name) }
	out := map[string]*spec.Schema{}
	for name, def := range generatedopenapi.GetOpenAPIDefinitions(ref) {
		if strings.HasPrefix(name, "io.k8s.apimachinery.pkg.apis.meta.v1.") {
			s := def.Schema
			out[name] = &s
		}
	}
	return out
})

// prune drops the fields of an object its schema doesn't have, and returns
// their paths.
func (ck *customKind) prune(u *unstructured.Unstructured) []string {
	if ck.structural == nil || ck.preserveUnknown {
		return nil
	}
	opts := structuralschema.UnknownFieldPathOptions{TrackUnknownFieldPaths: true}
	return structuralpruning.PruneWithOptions(u.Object, ck.structural, true, opts)
}

// defaults sets the defaults of an object's schema, as the API server does:
// of each field absent whose schema has a default.
func (ck *customKind) defaults(u *unstructured.Unstructured) {
	setDefaults(u.Object, ck.structural)
}

func setDefaults(x any, s *structuralschema.Structural) {
	if s == nil {
		return
	}
	switch x := x.(type) {
	case map[string]any:
		for k := range s.Properties {
			prop := s.Properties[k]
			if _, ok := x[k]; !ok && prop.Default.Object != nil {
				x[k] = runtime.DeepCopyJSONValue(prop.Default.Object)
			}
			if v, ok := x[k]; ok {
				setDefaults(v, &prop)
			}
		}
		if ap := s.AdditionalProperties; ap != nil && ap.Structural != nil {
			for k, v := range x {
				if _, known := s.Properties[k]; !known {
					setDefaults(v, ap.Structural)
				}
			}
		}
	case []any:
		for _, v := range x {
			setDefaults(v, s.Items)
		}
	}
}

// custom returns the kind a custom resource definition defines, or nil.
func (t *managedTracker) custom(gvk schema.GroupVersionKind) *customKind {
	t.rmu.RLock()
	defer t.rmu.RUnlock()
	return t.customs[gvk]
}

// isCustom reports whether a kind is of a custom resource definition.
func (t *managedTracker) isCustom(gvk schema.GroupVersionKind) bool { return t.custom(gvk) != nil }

// validateSchema validates a custom resource by its schema, and its CEL
// rules, as the API server does: an update of old, ratcheting, with
// transition rules of oldSelf.
func (t *managedTracker) validateSchema(gvk schema.GroupVersionKind, u, old *unstructured.Unstructured) error {
	ck := t.custom(gvk)
	if ck == nil || ck.validator == nil {
		return nil
	}
	var errs field.ErrorList
	var oldObj any
	if old == nil {
		errs = apiextensionsvalidation.ValidateCustomResource(nil, u.UnstructuredContent(), ck.validator)
	} else {
		oldObj = old.UnstructuredContent()
		errs = apiextensionsvalidation.ValidateCustomResourceUpdate(nil, u.UnstructuredContent(), oldObj, ck.validator)
	}
	if ck.rules != nil {
		rerrs, _ := ck.rules.Validate(context.Background(), nil, ck.structural, u.UnstructuredContent(), oldObj, celconfig.RuntimeCELCostBudget)
		errs = append(errs, rerrs...)
	}
	if len(errs) == 0 {
		return nil
	}
	return apierrors.NewInvalid(gvk.GroupKind(), u.GetName(), errs)
}

// customTypes converts the objects of the kinds of custom resource
// definitions for the field manager, by their schemas.
type customTypes struct{ t *managedTracker }

func (c customTypes) ObjectToTyped(obj runtime.Object, opts ...typed.ValidationOptions) (*typed.TypedValue, error) {
	ck := c.t.custom(obj.GetObjectKind().GroupVersionKind())
	if ck == nil || ck.types == nil {
		return nil, fmt.Errorf("fake: %s isn't a custom resource with a schema", obj.GetObjectKind().GroupVersionKind())
	}
	return ck.types.ObjectToTyped(obj, opts...)
}

func (c customTypes) TypedToObject(*typed.TypedValue) (runtime.Object, error) {
	return nil, fmt.Errorf("fake: converted by another")
}
