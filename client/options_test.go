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

package client_test

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"

	"reconciler.io/dies/client/v2"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Selector options each add their requirements.
func TestSelectors(t *testing.T) {
	o := client.ApplyListOptions(
		client.MatchingLabels{"app": "web"},
		client.HasLabels{"tier"},
		client.MatchingLabelsSelector{Selector: labels.SelectorFromSet(labels.Set{"env": "prod"})},
		client.MatchingFields{"spec.nodeName": "node-1"},
		client.MatchingFieldsSelector{Selector: fields.OneTermNotEqualSelector("metadata.namespace", "kube-system")},
		client.Limit(10),
		client.Continue("next"),
		client.ResourceVersion("7"),
		client.ResourceVersionMatch(metav1.ResourceVersionMatchNotOlderThan),
		client.TimeoutSeconds(30),
	)
	sel, err := labels.Parse(o.LabelSelector)
	dietesting.NoError(t, err)
	for _, set := range []labels.Set{{"app": "web", "tier": "x", "env": "prod"}} {
		if !sel.Matches(set) {
			t.Errorf("%q doesn't select %v", o.LabelSelector, set)
		}
	}
	if sel.Matches(labels.Set{"app": "web", "env": "prod"}) {
		t.Errorf("%q selects without tier", o.LabelSelector)
	}
	fs, err := fields.ParseSelector(o.FieldSelector)
	dietesting.NoError(t, err)
	if !fs.Matches(fields.Set{"spec.nodeName": "node-1", "metadata.namespace": "default"}) || fs.Matches(fields.Set{"spec.nodeName": "node-1", "metadata.namespace": "kube-system"}) {
		t.Errorf("field selector %q", o.FieldSelector)
	}
	if o.Limit != 10 || o.Continue != "next" || o.ResourceVersion != "7" || o.ResourceVersionMatch != metav1.ResourceVersionMatchNotOlderThan || *o.TimeoutSeconds != 30 {
		t.Errorf("options %+v", o)
	}

	d := client.ApplyDeleteAllOfOptions(client.HasLabels{"app"}, client.GracePeriodSeconds(0))
	if d.LabelSelector != "app" || *d.GracePeriodSeconds != 0 {
		t.Errorf("delete all of %+v", d)
	}
	if g := client.ApplyGetOptions(client.ResourceVersion("0")); g.ResourceVersion != "0" {
		t.Errorf("get %+v", g)
	}
	if c := client.ApplyCreateOptions(client.FieldValidationStrict); c.FieldValidation != "Strict" {
		t.Errorf("create %+v", c)
	}
	if p := client.ApplyPatchOptions(client.OptimisticLock("3")); p.OptimisticLock != "3" {
		t.Errorf("patch %+v", p)
	}
}

// Labels that aren't valid don't read as other requirements, or as none, but as
// a selector that doesn't parse, which says which label it is.
func TestInvalidLabels(t *testing.T) {
	for _, tc := range []struct {
		opt  client.ListOption
		want string
	}{
		{client.MatchingLabels{"app": "web,tier"}, `app="web,tier"`},
		{client.MatchingLabels{"app": "web,!tier", "env": "prod"}, `app="web,!tier",env=prod`},
		{client.MatchingLabels{"app": "=web"}, `app="=web"`},
		{client.MatchingLabels{"app": `"`}, `app="\""`},
		{client.MatchingLabels{"app,tier": "web"}, `"app,tier"="web"`},
		{client.HasLabels{"app", "!tier"}, `app,"!tier"`},
		{client.HasLabels{""}, `""`},
		{client.MatchingLabelsSelector{Selector: labels.SelectorFromSet(labels.Set{"app": "web,tier"})}, `app="web,tier"`},
	} {
		got := client.ApplyListOptions(client.MatchingLabels{"a": "b"}, tc.opt).LabelSelector
		if want := "a=b," + tc.want; got != want {
			t.Errorf("%#v: %s, want %s", tc.opt, got, want)
		}
		if sel, err := labels.Parse(got); err == nil {
			t.Errorf("%#v reads as %s", tc.opt, sel)
		}
	}
	// valid ones are as they were, of none too
	for want, opt := range map[string]client.ListOption{
		"":                                    client.MatchingLabels{},
		"app=":                                client.MatchingLabels{"app": ""},
		"dies.dev/app=web.1,tier=front_2":     client.MatchingLabels{"dies.dev/app": "web.1", "tier": "front_2"},
		"app in (api,web),n>1,!old,tier!=x,z": client.MatchingLabelsSelector{Selector: mustParse(t, "app in (web,api),n>1,!old,tier!=x,z")},
	} {
		if got := client.ApplyListOptions(opt).LabelSelector; got != want {
			t.Errorf("%#v: %q, want %q", opt, got, want)
		}
	}
}

func mustParse(t *testing.T, s string) labels.Selector {
	t.Helper()
	sel, err := labels.Parse(s)
	dietesting.NoError(t, err)
	return sel
}

// A patch is locked to a resource version as its type allows.
func TestLockPatch(t *testing.T) {
	for name, tc := range map[string]struct {
		pt   types.PatchType
		data string
		want string
	}{
		"merge":           {types.MergePatchType, `{"spec":{"x":1}}`, `{"metadata":{"resourceVersion":"7"},"spec":{"x":1}}`},
		"merge, metadata": {types.MergePatchType, `{"metadata":{"labels":{"a":"b"}}}`, `{"metadata":{"labels":{"a":"b"},"resourceVersion":"7"}}`},
		"strategic merge": {types.StrategicMergePatchType, `{}`, `{"metadata":{"resourceVersion":"7"}}`},
		"apply, as YAML":  {types.ApplyYAMLPatchType, "apiVersion: v1\nkind: Pod\n", `{"apiVersion":"v1","kind":"Pod","metadata":{"resourceVersion":"7"}}`},
		"JSON patch":      {types.JSONPatchType, `[{"op":"remove","path":"/spec/x"}]`, `[{"op":"test","path":"/metadata/resourceVersion","value":"7"},{"op":"remove","path":"/spec/x"}]`},
		// numbers that a float64 can't hold
		"merge, numbers":      {types.MergePatchType, `{"metadata":{"generation":9007199254740993},"spec":{"x":9223372036854775807,"y":[0.10000000000000000001]}}`, `{"metadata":{"generation":9007199254740993,"resourceVersion":"7"},"spec":{"x":9223372036854775807,"y":[0.10000000000000000001]}}`},
		"apply, as JSON":      {types.ApplyYAMLPatchType, `{"spec":{"x":9007199254740993}}`, `{"metadata":{"resourceVersion":"7"},"spec":{"x":9007199254740993}}`},
		"apply, YAML numbers": {types.ApplyYAMLPatchType, "spec:\n  x: 9007199254740993\n", `{"metadata":{"resourceVersion":"7"},"spec":{"x":9007199254740993}}`},
		"JSON patch, numbers": {types.JSONPatchType, `[{"op":"test","path":"/spec/x","value":9007199254740993}]`, `[{"op":"test","path":"/metadata/resourceVersion","value":"7"},{"op":"test","path":"/spec/x","value":9007199254740993}]`},
		"merge, no metadata":  {types.MergePatchType, `{"metadata":null}`, `{"metadata":{"resourceVersion":"7"}}`},
	} {
		got, err := client.LockPatch(tc.pt, []byte(tc.data), "7")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
	if got, err := client.LockPatch(types.MergePatchType, []byte(`{"metadata":"web"}`), "7"); err == nil {
		t.Errorf("a patch whose metadata isn't an object is locked: %s", got)
	}
	if got, _ := client.LockPatch(types.MergePatchType, []byte("{}"), ""); string(got) != "{}" {
		t.Errorf("unlocked: %s", got)
	}
}
