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

package clienttest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-api/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/utils/ptr"

	"reconciler.io/dies/client/v2"
)

// logged returns a context of a logger, and the messages it logged.
func logged() (context.Context, func() []string) {
	var mu sync.Mutex
	var out []string
	ctx := logr.NewContext(context.Background(), funcr.New(func(_, args string) {
		mu.Lock()
		defer mu.Unlock()
		out = append(out, args)
	}, funcr.Options{}))
	return ctx, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), out...)
	}
}

var _ = register("FieldValidation", func(t *testing.T, s *suite) {
	cmGVK := corev1.SchemeGroupVersion.WithKind("ConfigMap")
	cms := client.ForKind[*unstructured.Unstructured](s.Client, cmGVK)
	withUnknown := func(name string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{Object: map[string]any{"data": map[string]any{"a": "1"}, "bogus": "x"}}
		u.SetGroupVersionKind(cmGVK)
		u.SetNamespace(s.namespace())
		u.SetName(name)
		return u
	}
	if _, err := cms.Create(s.ctx(), withUnknown("strict"), client.FieldValidationStrict); !apierrors.IsBadRequest(err) || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("strict: %v", err)
	}
	ctx, logs := logged()
	created, err := cms.Create(ctx, withUnknown("warn"), client.FieldValidationWarn)
	s.noError(err)
	if _, ok := created.Object["bogus"]; ok {
		t.Error("an unknown field was kept")
	}
	if l := logs(); len(l) != 1 || !strings.Contains(l[0], "bogus") {
		t.Errorf("logged %q", l)
	}
	ctx, logs = logged()
	_, err = cms.Create(ctx, withUnknown("ignore"), client.FieldValidationIgnore)
	s.noError(err)
	if l := logs(); len(l) != 0 {
		t.Errorf("logged %q", l)
	}
})

var _ = register("FieldSelectors", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	pods := client.For[*corev1.Pod](s.Client)
	for name, node := range map[string]string{"a": "node-1", "b": "node-2", "c": "node-1"} {
		_, err := pods.Create(ctx, &corev1.Pod{
			TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
			ObjectMeta: metav1.ObjectMeta{Namespace: s.namespace(), Name: name},
			Spec:       corev1.PodSpec{NodeName: node, Containers: []corev1.Container{{Name: "app", Image: "app:1"}}},
		})
		s.noError(err)
	}
	l, err := pods.List(ctx, client.InNamespace(s.namespace()), client.MatchingFields{"spec.nodeName": "node-1"})
	s.noError(err)
	var names []string
	for _, p := range l.Items {
		names = append(names, p.Name)
	}
	if !equal(sorted(names), []string{"a", "c"}) {
		t.Errorf("on node-1: %v", names)
	}
	if _, err := pods.List(ctx, client.InNamespace(s.namespace()), client.MatchingFields{"spec.bogus": "x"}); !apierrors.IsBadRequest(err) {
		t.Errorf("an unsupported field: %v", err)
	}

	// a custom resource's selectable fields
	crd := s.gadgets()
	crd.Spec.Versions[0].SelectableFields = []apiextensionsv1.SelectableField{{JSONPath: ".spec.color"}}
	s.installCRD(crd)
	gadgets := client.ForKind[*unstructured.Unstructured](s.Client, schema.GroupVersionKind{Group: s.group(), Version: "v1", Kind: "Gadget"})
	for name, color := range map[string]string{"red": "red", "blue": "blue"} {
		g := s.gadget("v1", name, 1)
		s.noError(unstructured.SetNestedField(g.Object, color, "spec", "color"))
		_, err := gadgets.Create(ctx, g)
		s.noError(err)
	}
	gl, err := gadgets.List(ctx, client.InNamespace(s.namespace()), client.MatchingFields{"spec.color": "red"})
	s.noError(err)
	if len(gl.Items) != 1 || gl.Items[0].GetName() != "red" {
		t.Errorf("red gadgets %v", gl.Items)
	}
	if _, err := gadgets.List(ctx, client.InNamespace(s.namespace()), client.MatchingFields{"spec.size": "1"}); !apierrors.IsBadRequest(err) {
		t.Errorf("a field that isn't selectable: %v", err)
	}
})

// A field an object doesn't have is selected by the value the API server has of
// it: its type's zero, or its default, of a built-in kind, and "" of a custom
// resource's. A few fields are the value of another.
var _ = register("FieldSelectorsOfAbsentFields", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	template := `{"metadata":{"labels":{"app":"web"}},"spec":{"restartPolicy":"%s","containers":[{"name":"app","image":"app:1"}]}}`
	event := `"involvedObject":{"namespace":"` + s.namespace() + `"}`
	crd := s.gadgets()
	crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"].Properties["shape"] = apiextensionsv1.JSONSchemaProps{Type: "string", Nullable: true}
	crd.Spec.Versions[0].SelectableFields = []apiextensionsv1.SelectableField{{JSONPath: ".spec.color"}, {JSONPath: ".spec.size"}, {JSONPath: ".spec.shape"}}
	s.installCRD(crd)
	for name, tc := range map[string]struct {
		apiVersion, kind string
		cluster          bool
		object           string
		want             map[string]string
	}{
		"pod":                    {"v1", "Pod", false, `"spec":{"containers":[{"name":"app","image":"app:1"}]}`, map[string]string{"spec.hostNetwork": "false", "spec.restartPolicy": "Always", "spec.schedulerName": "default-scheduler", "status.phase": "Pending", "status.podIP": "", "status.podIPs": "", "status.nominatedNodeName": ""}},
		"pod of the host":        {"v1", "Pod", false, `"spec":{"hostNetwork":true,"restartPolicy":"Never","containers":[{"name":"app","image":"app:1"}]}`, map[string]string{"spec.hostNetwork": "true", "spec.restartPolicy": "Never"}},
		"node":                   {"v1", "Node", true, `"spec":{}`, map[string]string{"spec.unschedulable": "false"}},
		"cordoned node":          {"v1", "Node", true, `"spec":{"unschedulable":true}`, map[string]string{"spec.unschedulable": "true"}},
		"namespace":              {"v1", "Namespace", true, `"spec":{}`, map[string]string{"status.phase": "Active"}},
		"secret":                 {"v1", "Secret", false, `"data":{}`, map[string]string{"type": "Opaque"}},
		"service":                {"v1", "Service", false, `"spec":{"clusterIP":"None","ports":[{"port":80}]}`, map[string]string{"spec.type": "ClusterIP", "spec.clusterIP": "None"}},
		"replication controller": {"v1", "ReplicationController", false, `"spec":{"replicas":0,"selector":{"app":"web"},"template":` + fmt.Sprintf(template, "Always") + `}`, map[string]string{"status.replicas": "0"}},
		"job":                    {"batch/v1", "Job", false, `"spec":{"suspend":true,"template":` + fmt.Sprintf(template, "Never") + `}`, map[string]string{"status.successful": "0"}},
		"event":                  {"v1", "Event", false, event, map[string]string{"source": "", "reportingComponent": "", "reason": "", "involvedObject.kind": "", "involvedObject.namespace": s.namespace()}},
		"event of a source":      {"v1", "Event", false, event + `,"source":{"component":"kubelet"},"reportingComponent":"kubelet-2"`, map[string]string{"source": "kubelet", "reportingComponent": "kubelet-2"}},
		"event of a reporter":    {"v1", "Event", false, event + `,"reportingComponent":"kubelet"`, map[string]string{"source": "kubelet"}},
		"custom resource":        {s.group() + "/v1", "Gadget", false, `"spec":{"shape":null}`, map[string]string{"spec.color": "", "spec.size": "", "spec.shape": ""}},
		"custom resource, zero":  {s.group() + "/v1", "Gadget", false, `"spec":{"size":0}`, map[string]string{"spec.size": "0"}},
	} {
		u := &unstructured.Unstructured{}
		s.noError(json.Unmarshal(fmt.Appendf(nil, `{"apiVersion":%q,"kind":%q,%s}`, tc.apiVersion, tc.kind, tc.object), &u.Object))
		u.SetName("suite-" + suffix())
		opts := []client.ListOption{client.MatchingFields{"metadata.name": u.GetName()}}
		if !tc.cluster {
			u.SetNamespace(s.namespace())
			opts = append(opts, client.InNamespace(s.namespace()))
		}
		objects := client.ForKind[*unstructured.Unstructured](s.Client, u.GroupVersionKind())
		created, err := objects.Create(ctx, u)
		s.noError(err)
		if tc.cluster {
			t.Cleanup(func() { _ = objects.Delete(context.Background(), client.KeyOf(created)) })
		}
		for field, value := range tc.want {
			l, err := objects.List(ctx, append(opts, client.MatchingFields{field: value})...)
			s.noError(err)
			if len(l.Items) != 1 {
				t.Errorf("%s: not selected by %s=%s", name, field, value)
			}
			l, err = objects.List(ctx, append(opts, client.MatchingFieldsSelector{Selector: fields.OneTermNotEqualSelector(field, value)})...)
			s.noError(err)
			if len(l.Items) != 0 {
				t.Errorf("%s: selected by %s!=%s", name, field, value)
			}
		}
	}
})

// Kinds are selected by the fields the API server selects them by, and no
// others.
var _ = register("SelectableFields", func(t *testing.T, s *suite) {
	for gvk, tc := range map[schema.GroupVersionKind]struct{ selectable, not []string }{
		{Version: "v1", Kind: "Pod"}:                                                     {[]string{"spec.nodeName", "spec.serviceAccountName", "status.podIPs"}, []string{"spec.hostPID"}},
		{Version: "v1", Kind: "Service"}:                                                 {[]string{"spec.clusterIP", "spec.type"}, []string{"spec.externalName"}},
		{Version: "v1", Kind: "ConfigMap"}:                                               {nil, []string{"immutable"}},
		{Group: "apps", Version: "v1", Kind: "ReplicaSet"}:                               {nil, []string{"status.replicas"}},
		{Group: "batch", Version: "v1", Kind: "Job"}:                                     {[]string{"status.successful"}, []string{"status.succeeded"}},
		{Version: "v1", Kind: "Event"}:                                                   {[]string{"involvedObject.uid", "source"}, []string{"regarding.uid", "reportingController"}},
		{Group: "events.k8s.io", Version: "v1", Kind: "Event"}:                           {[]string{"regarding.uid", "regarding.fieldPath", "reason", "reportingController", "type"}, []string{"involvedObject.uid", "source"}},
		{Group: "certificates.k8s.io", Version: "v1", Kind: "CertificateSigningRequest"}: {[]string{"spec.signerName"}, []string{"spec.username"}},
		{Group: "certificates.k8s.io", Version: "v1", Kind: "ClusterTrustBundle"}:        {[]string{"spec.signerName"}, nil},
		{Group: "certificates.k8s.io", Version: "v1", Kind: "PodCertificateRequest"}:     {[]string{"spec.nodeName", "spec.podName", "spec.signerName"}, []string{"spec.podUID"}},
		{Group: "resource.k8s.io", Version: "v1", Kind: "ResourceSlice"}:                 {[]string{"spec.driver", "spec.nodeName", "spec.pool.name"}, []string{"spec.allNodes"}},
	} {
		objects := client.ForKind[*unstructured.Unstructured](s.Client, gvk)
		for _, field := range tc.selectable {
			if _, err := objects.List(s.ctx(), client.MatchingFields{field: "x"}); err != nil {
				t.Errorf("%s by %s: %v", gvk.Kind, field, err)
			}
		}
		for _, field := range tc.not {
			if _, err := objects.List(s.ctx(), client.MatchingFields{field: "x"}); !apierrors.IsBadRequest(err) {
				t.Errorf("%s by %s, which it isn't selected by: %v", gvk.Kind, field, err)
			}
		}
	}
})

var _ = register("Paging", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		_, err := cms.Create(ctx, s.configMap(name, nil, nil))
		s.noError(err)
	}
	var names []string
	cont := ""
	pages := 0
	for {
		opts := []client.ListOption{client.InNamespace(s.namespace()), client.Limit(2)}
		if cont != "" {
			opts = append(opts, client.Continue(cont))
		}
		l, err := cms.List(ctx, opts...)
		s.noError(err)
		pages++
		if len(l.Items) > 2 {
			t.Fatalf("a page of %d", len(l.Items))
		}
		for _, i := range l.Items {
			names = append(names, i.Name)
		}
		if pages == 1 && (l.RemainingItemCount == nil || *l.RemainingItemCount != 3) {
			t.Errorf("remaining %v", l.RemainingItemCount)
		}
		if cont = l.Continue; cont == "" {
			break
		}
	}
	if pages != 3 || !equal(names, []string{"a", "b", "c", "d", "e"}) {
		t.Errorf("%d pages of %v", pages, names)
	}
})

var _ = register("WatchFromResourceVersion", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	created, err := cms.Create(ctx, s.configMap("web", nil, nil))
	s.noError(err)
	_, err = cms.Patch(ctx, s.key("web"), client.RawPatch(types.MergePatchType, []byte(`{"data":{"a":"1"}}`)))
	s.noError(err)
	// a watch from the create sees what happened since
	w, err := cms.Watch(ctx, client.InNamespace(s.namespace()), client.ResourceVersion(created.ResourceVersion))
	s.noError(err)
	defer w.Stop()
	if got := s.expectEvent(w, watch.Modified, "web"); got.Data["a"] != "1" {
		t.Errorf("modified %v", got.Data)
	}
})

var _ = register("StreamingLists", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	for _, name := range []string{"a", "b"} {
		_, err := cms.Create(ctx, s.configMap(name, nil, nil))
		s.noError(err)
	}
	w, err := cms.Watch(ctx, client.InNamespace(s.namespace()), client.ListOptions{GVK: corev1.SchemeGroupVersion.WithKind("ConfigMap"), Namespace: s.namespace(), ListOptions: metav1.ListOptions{
		SendInitialEvents:    ptr.To(true),
		ResourceVersionMatch: metav1.ResourceVersionMatchNotOlderThan,
		AllowWatchBookmarks:  true,
	}})
	s.noError(err)
	defer w.Stop()
	var added []string
	timeout := time.After(10 * time.Second)
	for {
		select {
		case e := <-w.ResultChan():
			s.noError(e.Err)
			switch e.Type {
			case watch.Added:
				added = append(added, e.Object.Name)
				continue
			case watch.Bookmark:
				if e.Object.Annotations[metav1.InitialEventsAnnotationKey] != "true" {
					continue
				}
				if !equal(sorted(added), []string{"a", "b"}) {
					t.Errorf("initial events of %v", added)
				}
				return
			default:
				t.Fatalf("event %s", e.Type)
			}
		case <-timeout:
			t.Fatalf("no end of the initial events, after %v", added)
		}
	}
})

var _ = register("StrategicMergePatch", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	deployments := client.For[*appsv1.Deployment](s.Client)
	d := s.deployment("web", 1)
	d.Spec.Template.Spec.Containers = append(d.Spec.Template.Spec.Containers, corev1.Container{Name: "sidecar", Image: "sidecar:1"})
	_, err := deployments.Create(ctx, d)
	s.noError(err)
	// containers merge by name
	patched, err := deployments.Patch(ctx, s.key("web"), client.RawPatch(types.StrategicMergePatchType, []byte(`{"spec":{"template":{"spec":{"containers":[{"name":"app","image":"app:2"}]}}}}`)))
	s.noError(err)
	cs := patched.Spec.Template.Spec.Containers
	if len(cs) != 2 || cs[0].Image != "app:2" || cs[1].Image != "sidecar:1" {
		t.Errorf("containers %+v", cs)
	}
	// a custom resource has no strategy to merge by
	s.installCRD(s.gadgets())
	gadgets := client.ForKind[*unstructured.Unstructured](s.Client, schema.GroupVersionKind{Group: s.group(), Version: "v1", Kind: "Gadget"})
	_, err = gadgets.Create(ctx, s.gadget("v1", "web", 1))
	s.noError(err)
	if _, err := gadgets.Patch(ctx, s.key("web"), client.RawPatch(types.StrategicMergePatchType, []byte(`{"spec":{"size":2}}`))); !apierrors.IsUnsupportedMediaType(err) {
		t.Errorf("a strategic merge patch of a custom resource: %v", err)
	}
})

var _ = register("CustomResourceVersions", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	s.installCRD(s.gadgets("v1", "v2"))
	gk := schema.GroupKind{Group: s.group(), Kind: "Gadget"}
	v1 := client.ForKind[*unstructured.Unstructured](s.Client, gk.WithVersion("v1"))
	v2 := client.ForKind[*unstructured.Unstructured](s.Client, gk.WithVersion("v2"))
	_, err := v1.Create(ctx, s.gadget("v1", "web", 2))
	s.noError(err)
	// one object, of each version
	got, err := v2.Get(ctx, s.key("web"))
	s.noError(err)
	if got.GetAPIVersion() != s.group()+"/v2" {
		t.Errorf("apiVersion %s", got.GetAPIVersion())
	}
	if size, _, _ := unstructured.NestedInt64(got.Object, "spec", "size"); size != 2 {
		t.Errorf("size %d", size)
	}
	_, err = v2.Patch(ctx, s.key("web"), client.RawPatch(types.MergePatchType, []byte(`{"spec":{"size":3}}`)))
	s.noError(err)
	again, err := v1.Get(ctx, s.key("web"))
	s.noError(err)
	if size, _, _ := unstructured.NestedInt64(again.Object, "spec", "size"); size != 3 || again.GetAPIVersion() != s.group()+"/v1" {
		t.Errorf("%s size %d", again.GetAPIVersion(), size)
	}
	l, err := v2.List(ctx, client.InNamespace(s.namespace()))
	s.noError(err)
	if len(l.Items) != 1 || l.Items[0].GetAPIVersion() != s.group()+"/v2" {
		t.Errorf("listed %v", l.Items)
	}
})

// widgets returns a custom resource definition of a structural schema,
// without unknown fields, with a default and a list map.
func (s *suite) widgets() *apiextensionsv1.CustomResourceDefinition {
	return &apiextensionsv1.CustomResourceDefinition{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apiextensions.k8s.io/v1", Kind: "CustomResourceDefinition"},
		ObjectMeta: metav1.ObjectMeta{Name: "widgets." + s.group()},
		Spec: apiextensionsv1.CustomResourceDefinitionSpec{
			Group: s.group(),
			Names: apiextensionsv1.CustomResourceDefinitionNames{Plural: "widgets", Singular: "widget", Kind: "Widget", ListKind: "WidgetList"},
			Scope: apiextensionsv1.NamespaceScoped,
			Versions: []apiextensionsv1.CustomResourceDefinitionVersion{{
				Name: "v1", Served: true, Storage: true,
				Schema: &apiextensionsv1.CustomResourceValidation{OpenAPIV3Schema: &apiextensionsv1.JSONSchemaProps{
					Type: "object",
					Properties: map[string]apiextensionsv1.JSONSchemaProps{
						"spec": {Type: "object", XValidations: apiextensionsv1.ValidationRules{
							{Rule: "!has(self.minSize) || self.minSize <= self.size", Message: "minSize may not exceed size"},
						}, Properties: map[string]apiextensionsv1.JSONSchemaProps{
							"size":    {Type: "integer", Default: &apiextensionsv1.JSON{Raw: []byte("3")}, Minimum: ptr.To(1.0)},
							"minSize": {Type: "integer"},
							"color":   {Type: "string"},
							"host":    {Type: "string", Format: "k8s-short-name"},
							"mode": {Type: "string", XValidations: apiextensionsv1.ValidationRules{
								{Rule: "self == oldSelf", Message: "mode is immutable"},
							}},
							"ports": {
								Type:         "array",
								XListType:    ptr.To("map"),
								XListMapKeys: []string{"name"},
								Items: &apiextensionsv1.JSONSchemaPropsOrArray{Schema: &apiextensionsv1.JSONSchemaProps{
									Type:     "object",
									Required: []string{"name"},
									Properties: map[string]apiextensionsv1.JSONSchemaProps{
										"name": {Type: "string"},
										"port": {Type: "integer"},
									},
								}},
							},
						}},
					},
				}},
			}},
		},
	}
}

var _ = register("CustomResourceSchemas", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	s.installCRD(s.widgets())
	gvk := schema.GroupVersionKind{Group: s.group(), Version: "v1", Kind: "Widget"}
	widgets := client.ForKind[*unstructured.Unstructured](s.Client, gvk)
	widget := func(name string, spec map[string]any) *unstructured.Unstructured {
		u := &unstructured.Unstructured{Object: map[string]any{"spec": spec}}
		u.SetGroupVersionKind(gvk)
		u.SetNamespace(s.namespace())
		u.SetName(name)
		return u
	}
	// unknown fields are pruned, and defaults applied
	created, err := widgets.Create(ctx, widget("web", map[string]any{"color": "red", "bogus": "x"}))
	s.noError(err)
	if _, ok, _ := unstructured.NestedFieldNoCopy(created.Object, "spec", "bogus"); ok {
		t.Error("an unknown field was kept")
	}
	if size, _, _ := unstructured.NestedInt64(created.Object, "spec", "size"); size != 3 {
		t.Errorf("default size %d", size)
	}
	// and objects validated
	if _, err := widgets.Create(ctx, widget("invalid", map[string]any{"size": int64(0)})); !apierrors.IsInvalid(err) {
		t.Errorf("an invalid size: %v", err)
	}
	if _, err := widgets.Create(ctx, widget("strict", map[string]any{"bogus": "x"}), client.FieldValidationStrict); !apierrors.IsBadRequest(err) {
		t.Errorf("strict: %v", err)
	}
	// a list map merges by its keys
	apply := func(owner, port string, n int64) {
		t.Helper()
		ac := widget("web", map[string]any{"ports": []any{map[string]any{"name": port, "port": n}}})
		_, err := widgets.Apply(ctx, applyConfiguration{ac}, client.FieldOwner(owner))
		s.noError(err)
	}
	apply("a", "http", 80)
	apply("b", "https", 443)
	got, err := widgets.Get(ctx, s.key("web"))
	s.noError(err)
	if ports, _, _ := unstructured.NestedSlice(got.Object, "spec", "ports"); len(ports) != 2 {
		t.Errorf("ports %v", ports)
	}
})

// A custom resource is validated by its schema as the API server validates
// it: by its CEL rules, transition rules of oldSelf on an update, and the
// formats the server supports, Kubernetes' own among them.
var _ = register("CustomResourceRules", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	s.installCRD(s.widgets())
	gvk := schema.GroupVersionKind{Group: s.group(), Version: "v1", Kind: "Widget"}
	widgets := client.ForKind[*unstructured.Unstructured](s.Client, gvk)
	widget := func(name string, spec map[string]any) *unstructured.Unstructured {
		u := &unstructured.Unstructured{Object: map[string]any{"spec": spec}}
		u.SetGroupVersionKind(gvk)
		u.SetNamespace(s.namespace())
		u.SetName(name)
		return u
	}
	invalid := func(what string, err error, msg string) {
		t.Helper()
		if !apierrors.IsInvalid(err) || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want invalid: %s", what, err, msg)
		}
	}
	_, err := widgets.Create(ctx, widget("over", map[string]any{"size": int64(2), "minSize": int64(5)}))
	invalid("a rule", err, "minSize may not exceed size")
	_, err = widgets.Create(ctx, widget("host", map[string]any{"host": "Not_A_Name"}))
	invalid("a Kubernetes format", err, "spec.host")

	created, err := widgets.Create(ctx, widget("web", map[string]any{"mode": "fast"}))
	s.noError(err)
	changed := created.DeepCopy()
	s.noError(unstructured.SetNestedField(changed.Object, "slow", "spec", "mode"))
	_, err = widgets.Update(ctx, changed)
	invalid("a transition rule", err, "mode is immutable")
	same := created.DeepCopy()
	s.noError(unstructured.SetNestedField(same.Object, "blue", "spec", "color"))
	if _, err := widgets.Update(ctx, same); err != nil {
		t.Errorf("an update keeping the mode: %v", err)
	}
})

// A custom resource's metadata merges by ObjectMeta's schema, as the API
// server merges it: two managers' finalizers, a set, are both kept.
var _ = register("CustomResourceMetadataMerges", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	s.installCRD(s.gadgets())
	gvk := schema.GroupVersionKind{Group: s.group(), Version: "v1", Kind: "Gadget"}
	gadgets := client.ForKind[*unstructured.Unstructured](s.Client, gvk)
	apply := func(owner, finalizer, label string) {
		t.Helper()
		g := s.gadget("v1", "web", 1)
		g.SetFinalizers([]string{finalizer})
		g.SetLabels(map[string]string{label: owner})
		_, err := gadgets.Apply(ctx, applyConfiguration{g}, client.FieldOwner(owner))
		s.noError(err)
	}
	apply("a", "suite.dies.dev/a", "a")
	apply("b", "suite.dies.dev/b", "b")
	got, err := gadgets.Get(ctx, s.key("web"))
	s.noError(err)
	if f := got.GetFinalizers(); len(f) != 2 {
		t.Errorf("finalizers %v", f)
	}
	if l := got.GetLabels(); len(l) != 2 {
		t.Errorf("labels %v", l)
	}
	// let it go
	for _, owner := range []string{"a", "b"} {
		g := s.gadget("v1", "web", 1)
		_, err := gadgets.Apply(ctx, applyConfiguration{g}, client.FieldOwner(owner))
		s.noError(err)
	}
})

// applyConfiguration is an unstructured object as an apply configuration.
type applyConfiguration struct{ *unstructured.Unstructured }

func (applyConfiguration) IsApplyConfiguration() {}

func (a applyConfiguration) MarshalJSON() ([]byte, error) { return a.Unstructured.MarshalJSON() }

var _ = register("CustomResourceDefinitionDeleted", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	crd := s.gadgets()
	s.installCRD(crd)
	gvk := schema.GroupVersionKind{Group: s.group(), Version: "v1", Kind: "Gadget"}
	gadgets := client.ForKind[*unstructured.Unstructured](s.Client, gvk)
	_, err := gadgets.Create(ctx, s.gadget("v1", "web", 1))
	s.noError(err)
	s.noError(client.For[*apiextensionsv1.CustomResourceDefinition](s.Client).Delete(ctx, client.KeyOf(crd)))
	s.eventually("its kind is no longer served", func() bool {
		_, err := gadgets.Get(ctx, s.key("web"))
		return meta.IsNoMatchError(err) || apierrors.IsNotFound(err)
	})
})
