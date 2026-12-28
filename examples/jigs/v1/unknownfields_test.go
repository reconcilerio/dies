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

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/jigs"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// f is a field the Go types don't have, as of a newer API.
const futureBatch = `{
	"containers": [
		{"name": "extract", "image": "extract:1", "tty": false, "f": 1},
		{"name": "load", "image": "load:1", "env": [{"name": "A", "value": "a", "f": 2}], "f": 3}
	],
	"init": {"name": "prepare", "f": 4}
}`

func futureBatchDie(t *testing.T) *jigsv1.BatchDieMut {
	t.Helper()
	d := jigsv1.BatchDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, []byte(futureBatch)))
	return d
}

// A write through a jig to an element of an atomic list keeps the unknown
// fields of every element.
func TestJigKeepsUnknownFieldsOfAnAtomicList(t *testing.T) {
	batch := futureBatchDie(t)
	w, _ := jigsv1.WorkloadJig.MustHoldMut(batch)
	w.Containers().At("load").Env().At("B").Value().Set("b")
	w.Containers().At("report").Image().Set("report:1")
	w.Containers().At("extract").Image().Set("extract:2")
	die.StampValue(w.Containers().At("load"), func(c *corev1.Container) { c.Image = "load:2" })
	w.Containers().At("prepare").Image().Set("prepare:1")
	got, err := die.ReleaseJSON(batch)
	assertJSON(t, got, err, `{
		"containers": [
			{"name": "extract", "image": "extract:2", "tty": false, "f": 1},
			{"name": "load", "image": "load:2", "env": [{"name": "A", "value": "a", "f": 2}, {"name": "B", "value": "b"}], "f": 3},
			{"name": "report", "image": "report:1"}
		],
		"init": {"name": "prepare", "image": "prepare:1", "f": 4}
	}`)
	w.Containers().Remove("extract")
	w.Containers().Remove("report")
	got, err = die.ReleaseJSON(batch.Containers().At(0))
	assertJSON(t, got, err, `{"name": "load", "image": "load:2", "env": [{"name": "A", "value": "a", "f": 2}, {"name": "B", "value": "b"}], "f": 3}`)
}

// What a jig presents has its source's unknown fields: as it's encoded, and
// copied, to a die of its own or into another.
func TestJigPresentsUnknownFields(t *testing.T) {
	batch := futureBatchDie(t)
	w, _ := jigsv1.WorkloadJig.MustHoldMut(batch)
	const load = `{"name": "load", "image": "load:1", "env": [{"name": "A", "value": "a", "f": 2}], "f": 3}`
	const all = `{"containers": [{"name": "extract", "image": "extract:1", "tty": false, "f": 1}, ` + load + `, {"name": "prepare", "f": 4}]}`
	for name, d := range map[string]die.Die{"the jig": w, "a copy": die.DeepCopy(w), "an immutable copy": w.DieImmutable()} {
		b, err := die.ReleaseJSON(d)
		var m map[string]any
		dietesting.NoError(t, err, json.Unmarshal(b, &m))
		delete(m, "metadata")
		b, err = json.Marshal(m)
		t.Log(name)
		assertJSON(t, b, err, all)
	}
	got, err := die.ReleaseJSON(die.DeepCopy(w.Containers().At("load")))
	assertJSON(t, got, err, load)

	to := dieappsv1.DeploymentDieBlank.DieMutable()
	die.Replace(to.Spec().Template().Spec().Containers().At("load"), w.Containers().At("load"))
	got, err = die.ReleaseJSON(to.Spec().Template().Spec().Containers().At("load"))
	assertJSON(t, got, err, load)

	// and out of a die, through a jig, into its source
	fresh := jigsv1.BatchDieBlank.DieMutable()
	into, _ := jigsv1.WorkloadJig.MustHoldMut(fresh)
	die.Replace(into.Containers().At("load"), batch.Containers().At(1))
	got, err = die.ReleaseJSON(fresh)
	assertJSON(t, got, err, `{"containers": [`+load+`]}`)
}

// A value stamped through a jig keeps what its source has, of a die or an
// object without types too.
func TestStampValueThroughAJigKeepsUnknownFields(t *testing.T) {
	const spec = `{"f": 1, "containers": [{"name": "app", "f": 2}], "tolerations": [{"key": "a", "f": 3}, {"key": "b", "value": "", "f": 4}]}`
	const source = `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": ` + spec + `}}}`
	const want = `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": {"f": 1, "containers": [{"name": "app", "image": "app:1", "f": 2}],
		"tolerations": [{"key": "b", "value": "", "effect": "NoExecute", "f": 4}, {"key": "c"}]}}}}`
	stamp := func(p *jigsv1.PodSpecableDieMut) {
		die.StampValue(p.Template().Spec(), func(s *corev1.PodSpec) {
			s.Containers[0].Image = "app:1"
			s.Tolerations = append(s.Tolerations[1:], corev1.Toleration{Key: "c"})
			s.Tolerations[0].Effect = corev1.TaintEffectNoExecute
		})
	}
	typed := dieappsv1.DeploymentDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(typed, []byte(source)))
	through, _ := jigsv1.PodSpecableJig.MustHoldMut(typed)
	stamp(through)
	got, err := die.ReleaseJSON(typed)
	assertJSON(t, got, err, want)

	untyped := dieunstructured.Blank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(untyped, []byte(source)))
	through, _ = jigsv1.PodSpecableJig.MustHoldMut(untyped)
	stamp(through)
	got, err = die.ReleaseJSON(untyped)
	assertJSON(t, got, err, want)

	u := &unstructured.Unstructured{}
	dietesting.NoError(t, u.UnmarshalJSON([]byte(source)))
	p, _, err := jigsv1.PodSpecableJig.HoldUnstructured(u)
	dietesting.NoError(t, err)
	stamp(p)
	got, err = u.MarshalJSON()
	assertJSON(t, got, err, want)

	// a copy of what's presented has them, whatever the source
	got, err = die.ReleaseJSON(die.DeepCopy(p.Template().Spec().Tolerations().At(0)))
	assertJSON(t, got, err, `{"key": "b", "value": "", "effect": "NoExecute", "f": 4}`)

	// and so does what's replaced, of the fields only the source has too
	from := diecorev1.PodSpecDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(from, []byte(`{"g": 1, "tolerations": [{"key": "a", "g": 9007199254740993}]}`)))
	die.Replace(p.Template().Spec(), from)
	got, err = u.MarshalJSON()
	assertJSON(t, got, err, `{"apiVersion": "apps/v1", "kind": "Deployment", "spec": {"template": {"spec": {"f": 1, "g": 1, "tolerations": [{"key": "a", "g": 9007199254740993}]}}}}`)
}

// The elements of an atomic list presented by a jig of their own are written
// through it.
func TestJigOfTheElementsOfAnAtomicListWrites(t *testing.T) {
	containers := jigs.NewJig(diecorev1.ContainerDieBlank).
		MustClamp(diecorev1.ContainerDieBlank,
			jigs.Bind(diecorev1.ContainerDieBlank.Name(), diecorev1.ContainerDieBlank.Name()),
			jigs.Bind(diecorev1.ContainerDieBlank.Image(), diecorev1.ContainerDieBlank.Image()),
		)
	jig := jigs.NewJig(jigsv1.WorkloadDieBlank).
		MustClamp(jigsv1.BatchDieBlank,
			jigs.BindAll(jigsv1.WorkloadDieBlank.Containers(), jigs.EachVia(jigsv1.BatchDieBlank.Containers(), containers)),
		)
	batch := futureBatchDie(t)
	w, _ := jig.MustHoldMut(batch)
	w.Containers().At("load").Image().Set("load:2")
	if got := w.Containers().At("load").Image().Get(); got != "load:2" {
		t.Errorf("the jig reads %q", got)
	}
	w.Containers().At("report").Image().Set("report:1")
	w.Containers().Remove("extract")
	got, err := die.ReleaseJSON(batch)
	assertJSON(t, got, err, `{
		"containers": [
			{"name": "load", "image": "load:2", "env": [{"name": "A", "value": "a", "f": 2}], "f": 3},
			{"name": "report", "image": "report:1"}
		],
		"init": {"name": "prepare", "f": 4}
	}`)
}
