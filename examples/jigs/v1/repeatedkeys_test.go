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

package v1_test

import (
	"encoding/json"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

const repeatedDeploy = `{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": {"name": "web"}, "spec": {"template": {"spec": {"containers": [
	{"name": "a", "image": "first", "future": 1}, {"name": "b"}, {"name": "a", "image": "last", "future": 2, "env": [{"name": "E", "value": "1"}, {"name": "E", "value": "2"}]}
]}}}}`

// TestJigsOfRepeatedKeys writes through jigs of sources whose lists repeat a
// key: a key reads the last element with it, and a write leaves one.
func TestJigsOfRepeatedKeys(t *testing.T) {
	const want = `{"containers":[{"env":[{"name":"E","value":"x"}],"future":2,"image":"new","name":"a"},{"name":"b"}]}`
	check := func(name string, b []byte, err error) {
		t.Helper()
		var v struct {
			Spec struct{ Template struct{ Spec any } }
		}
		if err != nil {
			t.Fatal(name, err)
		}
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		if m, ok := v.Spec.Template.Spec.(map[string]any); ok {
			delete(m, "x")
		}
		got, _ := json.Marshal(v.Spec.Template.Spec)
		if string(got) != want {
			t.Errorf("%s\n got %s\nwant %s", name, got, want)
		}
	}
	use := func(name string, cs *diecorev1.ContainerDieListMapMut) {
		t.Helper()
		if cs.Len() != 2 || cs.At("a").Image().Get() != "last" || cs.At("a").Env().At("E").Value().Get() != "2" {
			t.Errorf("%s reads %v", name, cs.Keys())
		}
		cs.At("a").Image().Set("new")
		cs.At("a").Env().At("E").Value().Set("x")
	}
	typedD := dieappsv1.DeploymentDieBlank.DieMutable()
	if err := json.Unmarshal([]byte(repeatedDeploy), typedD); err != nil {
		t.Fatal(err)
	}
	w, _, err := jigsv1.WorkloadJig.HoldMut(typedD)
	if err != nil {
		t.Fatal(err)
	}
	use("typed, aggregate", w.Containers())
	b, err := die.ReleaseJSON(typedD)
	check("typed, aggregate", b, err)

	au := unstructuredFromJSON(t, repeatedDeploy)
	aw, _, err := jigsv1.WorkloadJig.HoldUnstructured(au)
	if err != nil {
		t.Fatal(err)
	}
	use("unstructured, aggregate", aw.Containers())
	b, err = au.MarshalJSON()
	check("unstructured, aggregate", b, err)

	u := unstructuredFromJSON(t, repeatedDeploy)
	pu, _, err := jigsv1.PodSpecableJig.HoldUnstructured(u)
	if err != nil {
		t.Fatal(err)
	}
	use("unstructured object", pu.Template().Spec().Containers())
	b, err = u.MarshalJSON()
	check("unstructured object", b, err)

	d := dieunstructured.Blank.DieMutable()
	if err := die.FeedUnstructured(d, unstructuredFromJSON(t, repeatedDeploy)); err != nil {
		t.Fatal(err)
	}
	pd, _, err := jigsv1.PodSpecableJig.HoldMut(d)
	if err != nil {
		t.Fatal(err)
	}
	use("unstructured die", pd.Template().Spec().Containers())
	b, err = die.ReleaseJSON(d)
	check("unstructured die", b, err)
}
