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
	"fmt"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/utils/ptr"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diemetav1 "reconciler.io/dies/apis/v2/meta/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/v2/die"
)

func (s *suite) configMap(name string, lbls map[string]string, data map[string]string) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{Namespace: s.namespace(), Name: name, Labels: lbls},
		Data:       data,
	}
}

func (s *suite) deployment(name string, replicas int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
		ObjectMeta: metav1.ObjectMeta{Namespace: s.namespace(), Name: name},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr.To(replicas),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": name}},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:1"}}},
			},
		},
	}
}

var _ = register("CRUD", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	created, err := cms.Create(ctx, s.configMap("web", nil, map[string]string{"a": "1"}))
	s.noError(err)
	if created.UID == "" || created.ResourceVersion == "" || created.CreationTimestamp.IsZero() {
		t.Errorf("created %+v", created.ObjectMeta)
	}
	if _, err := cms.Create(ctx, s.configMap("web", nil, nil)); !apierrors.IsAlreadyExists(err) {
		t.Errorf("a second create: %v", err)
	}
	got, err := cms.Get(ctx, s.key("web"))
	s.noError(err)
	got.Data["b"] = "2"
	updated, err := cms.Update(ctx, got)
	s.noError(err)
	if updated.Data["b"] != "2" || updated.ResourceVersion == got.ResourceVersion {
		t.Errorf("updated %v, resource version %s", updated.Data, updated.ResourceVersion)
	}
	patched, err := cms.Patch(ctx, s.key("web"), client.RawPatch(types.MergePatchType, []byte(`{"data":{"c":"3"}}`)))
	s.noError(err)
	if len(patched.Data) != 3 || patched.ResourceVersion == updated.ResourceVersion {
		t.Errorf("patched %v, resource version %s", patched.Data, patched.ResourceVersion)
	}
	s.noError(cms.Delete(ctx, s.key("web")))
	if _, err := cms.Get(ctx, s.key("web")); !apierrors.IsNotFound(err) {
		t.Errorf("after a delete: %v", err)
	}
	if err := cms.Delete(ctx, s.key("web")); !apierrors.IsNotFound(err) {
		t.Errorf("a second delete: %v", err)
	}
})

var _ = register("Dies", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*diecorev1.ConfigMapDie](s.Client)
	cm := diecorev1.ConfigMapDieBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) {
		m.Metadata().Namespace().Set(s.namespace())
		m.Metadata().Name().Set("web")
		m.Data().Set("a", "1")
	})
	created, err := cms.Create(ctx, cm)
	s.noError(err)
	changed := created.DieStamp(func(m *diecorev1.ConfigMapDieMut) { m.Data().Set("b", "2") })
	patched, err := cms.Patch(ctx, client.KeyOf(changed), client.Intent(changed))
	s.noError(err)
	if patched.Data().At("a") != "1" || patched.Data().At("b") != "2" {
		t.Errorf("patched %v", die.Release(patched).Data)
	}
	stamped := diecorev1.ConfigMapDieBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) {
		m.Metadata().Namespace().Set(s.namespace())
		m.Metadata().Name().Set("web")
		m.Data().Set("c", "3")
	})
	applied, err := cms.Apply(ctx, die.MustReleaseApplyConfiguration(stamped), client.FieldOwner("suite"))
	s.noError(err)
	if applied.Data().At("c") != "3" || applied.Data().At("a") != "1" {
		t.Errorf("applied %v", die.Release(applied).Data)
	}
})

var _ = register("LabelSelectors", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	for name, l := range map[string]map[string]string{
		"a": {"app": "web", "tier": "front"},
		"b": {"app": "web"},
		"c": {"app": "api", "tier": "back"},
	} {
		_, err := cms.Create(ctx, s.configMap(name, l, nil))
		s.noError(err)
	}
	names := func(opts ...client.ListOption) []string {
		t.Helper()
		l, err := cms.List(ctx, append([]client.ListOption{client.InNamespace(s.namespace())}, opts...)...)
		s.noError(err)
		var out []string
		for _, i := range l.Items {
			out = append(out, i.Name)
		}
		return sorted(out)
	}
	for name, tc := range map[string]struct {
		opts []client.ListOption
		want []string
	}{
		"matching":         {[]client.ListOption{client.MatchingLabels{"app": "web"}}, []string{"a", "b"}},
		"has":              {[]client.ListOption{client.HasLabels{"tier"}}, []string{"a", "c"}},
		"both":             {[]client.ListOption{client.MatchingLabels{"app": "web"}, client.HasLabels{"tier"}}, []string{"a"}},
		"selector":         {[]client.ListOption{client.MatchingLabelsSelector{Selector: mustSelector(t, "app in (web,api),tier!=back")}}, []string{"a", "b"}},
		"by name":          {[]client.ListOption{client.MatchingFields{"metadata.name": "c"}}, []string{"c"}},
		"by name, negated": {[]client.ListOption{client.MatchingFieldsSelector{Selector: mustFields(t, "metadata.name!=c")}}, []string{"a", "b"}},
		"nothing selected": {[]client.ListOption{client.MatchingLabels{"app": "none"}}, nil},
	} {
		if got := names(tc.opts...); !equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
})

var _ = register("Conflicts", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	_, err := cms.Create(ctx, s.configMap("web", nil, map[string]string{"v": "0"}))
	s.noError(err)
	read, err := cms.Get(ctx, s.key("web"))
	s.noError(err)
	first := read.DeepCopy()
	first.Data["v"] = "1"
	_, err = cms.Update(ctx, first)
	s.noError(err)
	stale := read.DeepCopy()
	stale.Data["v"] = "2"
	if _, err := cms.Update(ctx, stale); !apierrors.IsConflict(err) {
		t.Errorf("a stale update: %v", err)
	}
	// without a resource version, an update isn't conditional
	blind := read.DeepCopy()
	blind.ResourceVersion = ""
	blind.Data["v"] = "3"
	if _, err := cms.Update(ctx, blind); err != nil {
		t.Errorf("an update without a resource version: %v", err)
	}
})

var _ = register("OptimisticLock", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	read, err := cms.Create(ctx, s.configMap("web", nil, map[string]string{"v": "0"}))
	s.noError(err)
	merge := client.RawPatch(types.MergePatchType, []byte(`{"data":{"v":"1"}}`))
	patched, err := cms.Patch(ctx, s.key("web"), merge, client.OptimisticLockOf(read))
	s.noError(err)
	if patched.ResourceVersion == read.ResourceVersion {
		t.Error("the patch's resource version is the object's before")
	}
	if _, err := cms.Patch(ctx, s.key("web"), merge, client.OptimisticLockOf(read)); !apierrors.IsConflict(err) {
		t.Errorf("a stale merge patch: %v", err)
	}
	jsonPatch := client.RawPatch(types.JSONPatchType, []byte(`[{"op":"replace","path":"/data/v","value":"2"}]`))
	if _, err := cms.Patch(ctx, s.key("web"), jsonPatch, client.OptimisticLockOf(read)); err == nil {
		t.Error("a stale JSON patch patched")
	}
	patched, err = cms.Patch(ctx, s.key("web"), jsonPatch, client.OptimisticLockOf(patched))
	s.noError(err)
	stamped2 := diecorev1.ConfigMapDieBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) {
		m.Metadata().Namespace().Set(s.namespace())
		m.Metadata().Name().Set("web")
		m.Data().Set("w", "1")
	})
	ac := die.MustReleaseApplyConfiguration(stamped2)
	if _, err := cms.Apply(ctx, ac, client.FieldOwner("suite"), client.OptimisticLockOf(read)); !apierrors.IsConflict(err) {
		t.Errorf("a stale apply: %v", err)
	}
	if _, err := cms.Apply(ctx, ac, client.FieldOwner("suite"), client.OptimisticLockOf(patched)); err != nil {
		t.Errorf("an apply of the object as it is: %v", err)
	}
})

var _ = register("DryRun", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	dry, err := cms.Create(ctx, s.configMap("dry", nil, map[string]string{"a": "1"}), client.DryRunAll)
	s.noError(err)
	if dry.Name != "dry" || dry.Data["a"] != "1" {
		t.Errorf("a dry create returned %+v", dry)
	}
	if _, err := cms.Get(ctx, s.key("dry")); !apierrors.IsNotFound(err) {
		t.Errorf("a dry create created: %v", err)
	}
	created, err := cms.Create(ctx, s.configMap("web", nil, map[string]string{"a": "1"}))
	s.noError(err)
	changed := created.DeepCopy()
	changed.Data["a"] = "2"
	if _, err := cms.Update(ctx, changed, client.DryRunAll); err != nil {
		t.Errorf("a dry update: %v", err)
	}
	merge := client.RawPatch(types.MergePatchType, []byte(`{"data":{"a":"3"}}`))
	dryPatched, err := cms.Patch(ctx, s.key("web"), merge, client.DryRunAll)
	s.noError(err)
	if dryPatched.Data["a"] != "3" {
		t.Errorf("a dry patch returned %v", dryPatched.Data)
	}
	got, err := cms.Get(ctx, s.key("web"))
	s.noError(err)
	if got.Data["a"] != "1" || got.ResourceVersion != created.ResourceVersion {
		t.Errorf("dry writes wrote: %v, resource version %s, was %s", got.Data, got.ResourceVersion, created.ResourceVersion)
	}
	if err := cms.Delete(ctx, s.key("web"), client.DryRunAll); err != nil {
		t.Errorf("a dry delete: %v", err)
	}
	if _, err := cms.Get(ctx, s.key("web")); err != nil {
		t.Errorf("a dry delete deleted: %v", err)
	}
})

var _ = register("MetadataOnly", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	_, err := client.For[*corev1.ConfigMap](s.Client).Create(ctx, s.configMap("web", map[string]string{"app": "web"}, map[string]string{"secret": "x"}))
	s.noError(err)
	cmGVK := corev1.SchemeGroupVersion.WithKind("ConfigMap")
	metas := client.ForKind[*metav1.PartialObjectMetadata](s.Client, cmGVK)
	m, err := metas.Get(ctx, s.key("web"))
	s.noError(err)
	if m.Name != "web" || m.Labels["app"] != "web" || m.Kind != "ConfigMap" || m.APIVersion != "v1" {
		t.Errorf("metadata %+v", m)
	}
	l, err := metas.List(ctx, client.InNamespace(s.namespace()))
	s.noError(err)
	if len(l.Items) != 1 {
		t.Errorf("listed %d", len(l.Items))
	}
	// or of its die, listed in a generic list
	dies := client.ForKind[*diemetav1.PartialObjectMetadataDie](s.Client, cmGVK)
	dl, err := dies.List(ctx, client.InNamespace(s.namespace()))
	s.noError(err)
	if len(dl.Items) != 1 || dl.Items[0].Metadata().Name().Get() != "web" || dl.Items[0].Metadata().Labels().At("app") != "web" {
		t.Errorf("listed dies %v", dl.Items)
	}
	md, err := dies.Get(ctx, s.key("web"))
	s.noError(err)
	if md.Kind().Get() != "ConfigMap" {
		t.Errorf("metadata die %v", md)
	}
	u, err := s.Client.Get(ctx, s.key("web"), client.OfKind(cmGVK), client.MetadataOnly)
	s.noError(err)
	if _, ok := u.Object["data"]; ok {
		t.Errorf("metadata has data: %v", u.Object)
	}
})

var _ = register("Watch", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	w, err := cms.Watch(ctx, client.InNamespace(s.namespace()))
	s.noError(err)
	defer w.Stop()
	_, err = cms.Create(ctx, s.configMap("web", nil, nil))
	s.noError(err)
	s.expectEvent(w, watch.Added, "web")
	_, err = cms.Patch(ctx, s.key("web"), client.RawPatch(types.MergePatchType, []byte(`{"data":{"a":"1"}}`)))
	s.noError(err)
	s.expectEvent(w, watch.Modified, "web")
	s.noError(cms.Delete(ctx, s.key("web")))
	s.expectEvent(w, watch.Deleted, "web")
})

// expectEvent waits for the next event of a watch, other than a bookmark.
// A watch by a selector is told of an object as added when it starts to match,
// and as deleted, at the version it did, when it stops.
var _ = register("WatchOfWhatIsSelected", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	w, err := cms.Watch(ctx, client.InNamespace(s.namespace()), client.MatchingLabels{"app": "web"})
	s.noError(err)
	defer w.Stop()
	_, err = cms.Create(ctx, s.configMap("one", nil, nil))
	s.noError(err)
	for i, step := range []struct {
		app  string
		told watch.EventType
	}{{"web", watch.Added}, {"web", watch.Modified}, {"api", watch.Deleted}, {"api", ""}, {"web", watch.Added}} {
		cm, err := cms.Patch(ctx, s.key("one"), client.RawPatch(types.MergePatchType, fmt.Appendf(nil, `{"metadata":{"labels":{"app":%q}},"data":{"i":"%d"}}`, step.app, i)))
		s.noError(err)
		if step.told == "" {
			continue
		}
		if e := s.expectEvent(w, step.told, "one"); e.ResourceVersion != cm.ResourceVersion {
			t.Errorf("%d: %s @%s, want @%s", i, step.told, e.ResourceVersion, cm.ResourceVersion)
		}
	}
})

// A selector of nothing selects nothing, rather than everything, whose string is
// the same.
var _ = register("SelectorsOfNothing", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	_, err := cms.Create(ctx, s.configMap("web", map[string]string{"app": "web"}, nil))
	s.noError(err)
	for name, nothing := range map[string]interface {
		client.ListOption
		client.DeleteAllOfOption
	}{
		"labels": client.MatchingLabelsSelector{Selector: labels.Nothing()},
		"fields": client.MatchingFieldsSelector{Selector: fields.Nothing()},
	} {
		l, err := cms.List(ctx, client.InNamespace(s.namespace()), nothing)
		s.noError(err)
		if len(l.Items) != 0 {
			t.Errorf("%s: nothing selected %d", name, len(l.Items))
		}
		s.noError(cms.DeleteAllOf(ctx, client.InNamespace(s.namespace()), nothing))
		if _, err := cms.Get(ctx, s.key("web")); err != nil {
			t.Errorf("%s: a delete of nothing: %v", name, err)
		}
	}
})

// Labels that aren't valid, which no object has, are refused, rather than read
// as other requirements, such as a value with a comma, or of none, such as a
// key of "".
var _ = register("InvalidLabels", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	_, err := cms.Create(ctx, s.configMap("web", map[string]string{"app": "web", "tier": "front"}, nil))
	s.noError(err)
	for name, invalid := range map[string]interface {
		client.ListOption
		client.DeleteAllOfOption
	}{
		"a value with a comma":              client.MatchingLabels{"app": "web,tier"},
		"a value with a comma, and another": client.MatchingLabels{"app": "web,!other", "tier": "front"},
		"a value with a space":              client.MatchingLabels{"app": "web "},
		"a value with a quote":              client.MatchingLabels{"app": `"web"`},
		"a key with a comma":                client.MatchingLabels{"tier,app": "web"},
		"a key of nothing":                  client.MatchingLabels{"": "web"},
		"has a key with a comma":            client.HasLabels{"app,tier"},
		"has a key negated":                 client.HasLabels{"!other"},
		"has a key with a value":            client.HasLabels{"app=web"},
		"has a key of nothing":              client.HasLabels{""},
		"a selector":                        client.MatchingLabelsSelector{Selector: labels.SelectorFromSet(labels.Set{"app": "web,tier"})},
	} {
		if l, err := cms.List(ctx, client.InNamespace(s.namespace()), invalid); !apierrors.IsBadRequest(err) {
			t.Errorf("%s: listed %v, %v", name, l, err)
		}
		if w, err := cms.Watch(ctx, client.InNamespace(s.namespace()), invalid); !apierrors.IsBadRequest(err) {
			t.Errorf("%s: watched: %v", name, err)
			if err == nil {
				w.Stop()
			}
		}
		if err := cms.DeleteAllOf(ctx, client.InNamespace(s.namespace()), invalid); !apierrors.IsBadRequest(err) {
			t.Errorf("%s: deleted: %v", name, err)
			_, _ = cms.Create(ctx, s.configMap("web", map[string]string{"app": "web", "tier": "front"}, nil))
		}
	}
})

// A delete of a collection by a field is only of the objects with it.
var _ = register("DeleteAllOfByField", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	secrets := client.For[*corev1.Secret](s.Client)
	for name, typ := range map[string]corev1.SecretType{"one": "acme.dev/a", "two": "acme.dev/b"} {
		_, err := secrets.Create(ctx, &corev1.Secret{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"}, ObjectMeta: metav1.ObjectMeta{Namespace: s.namespace(), Name: name}, Type: typ})
		s.noError(err)
	}
	s.noError(secrets.DeleteAllOf(ctx, client.InNamespace(s.namespace()), client.MatchingFields{"type": "acme.dev/a"}))
	if _, err := secrets.Get(ctx, s.key("one")); !apierrors.IsNotFound(err) {
		t.Errorf("one, of the field: %v", err)
	}
	if _, err := secrets.Get(ctx, s.key("two")); err != nil {
		t.Errorf("two, of another: %v", err)
	}
})

func (s *suite) expectEvent(w client.Watcher[*corev1.ConfigMap], typ watch.EventType, name string) *corev1.ConfigMap {
	s.t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case e, ok := <-w.ResultChan():
			if !ok {
				s.t.Fatalf("the watch ended, want %s %s", typ, name)
			}
			if e.Type == watch.Bookmark {
				continue
			}
			if e.Err != nil || e.Type != typ || e.Object.Name != name {
				s.t.Fatalf("event %s %v %v, want %s %s", e.Type, e.Object, e.Err, typ, name)
			}
			return e.Object
		case <-timeout:
			s.t.Fatalf("no event, want %s %s", typ, name)
			return nil
		}
	}
}

func mustSelector(t *testing.T, s string) labels.Selector {
	t.Helper()
	sel, err := labels.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return sel
}

var _ = context.Background
