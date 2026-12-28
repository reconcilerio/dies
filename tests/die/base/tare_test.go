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

package base_test

import (
	"encoding/json"
	"reflect"
	"testing"

	autoscalingv2 "k8s.io/api/autoscaling/v2"

	dieautoscalingv2 "reconciler.io/dies/apis/v2/autoscaling/v2"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/jigs"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// scalers returns dies of a value whose type encodes most of its fields though
// they're empty, one fed from Go and one decoded.
func scalers(t *testing.T) map[string]*dieautoscalingv2.HorizontalPodAutoscalerDieMut {
	t.Helper()
	const doc = `{
		"spec": {"maxReplicas": 5, "scaleTargetRef": {"kind": "Deployment", "name": "web"}, "metrics": [{"type": "Resource"}, {"type": "Pods"}]},
		"status": {"desiredReplicas": 3, "conditions": [{"type": "AbleToScale", "status": "True", "lastTransitionTime": "2026-01-02T03:04:05Z"}]}}`
	var v autoscalingv2.HorizontalPodAutoscaler
	dietesting.NoError(t, json.Unmarshal([]byte(doc), &v))
	fed, decoded := dieautoscalingv2.HorizontalPodAutoscalerDieBlank.DieMutable(), dieautoscalingv2.HorizontalPodAutoscalerDieBlank.DieMutable()
	die.Feed(fed, &v)
	dietesting.NoError(t, die.FeedJSON(decoded, []byte(doc)))
	return map[string]*dieautoscalingv2.HorizontalPodAutoscalerDieMut{"fed": fed, "decoded": decoded}
}

func releases(t *testing.T, d die.Die, want string) {
	t.Helper()
	got, err := die.ReleaseJSON(d)
	dietesting.NoError(t, err)
	if !reflect.DeepEqual(generic(t, got), generic(t, []byte(want))) {
		t.Errorf("got\n%s, want\n%s", got, want)
	}
}

// A field that was cleared is still absent once the die is tared, though its Go
// type encodes it when it's empty.
func TestTareKeepsClearedFields(t *testing.T) {
	const want = `{"spec": {"metrics": [{}, {"type": "Pods"}], "scaleTargetRef": {"kind": "Deployment"}}, "status": {"conditions": [{"type": "AbleToScale"}]}}`
	for name, d := range scalers(t) {
		t.Run(name, func(t *testing.T) {
			d.Spec().MaxReplicas().Clear()
			d.Spec().ScaleTargetRef().Name().Clear()
			d.Spec().Metrics().At(0).Type().Clear()
			d.Status().DesiredReplicas().Clear()
			d.Status().Conditions().At("AbleToScale").Status().Clear()
			d.Status().Conditions().At("AbleToScale").LastTransitionTime().Clear()
			releases(t, d, want)
			for range 2 {
				die.Tare(d)
				releases(t, d, want)
				if d.Spec().MaxReplicas().Has() || d.Status().Conditions().At("AbleToScale").Status().Has() {
					t.Error("a cleared field is present")
				}
				if patch := string(die.MustReleaseMergePatch(d)); patch != "{}" {
					t.Errorf("patch %s once tared", patch)
				}
			}
			// copies have it cleared, too, and it stays so of a new value that is
			// the same
			releases(t, die.DeepCopy(d), want)
			dietesting.NoError(t, die.Rebase(d, die.Release(d)))
			releases(t, d, want)

			// a jig presents its source's
			hpa := dieautoscalingv2.HorizontalPodAutoscalerDieBlank
			view, ok := jigs.NewJig(hpa).MustClamp(hpa,
				jigs.Bind(hpa.Spec().MaxReplicas(), hpa.Spec().MaxReplicas()),
				jigs.Bind(hpa.Spec().ScaleTargetRef(), hpa.Spec().ScaleTargetRef()),
			).MustHoldMut(d)
			if !ok {
				t.Fatal("the jig doesn't hold the die")
			}
			releases(t, view.Spec(), `{"scaleTargetRef": {"kind": "Deployment"}}`)

			// a replacement clears it
			to := scalers(t)[name]
			die.Replace(to.Spec().ScaleTargetRef(), d.Spec().ScaleTargetRef())
			releases(t, to.Spec().ScaleTargetRef(), `{"kind": "Deployment"}`)

			// and it's there again once it's set
			d.Spec().MaxReplicas().Set(0)
			releases(t, die.Tare(d).Spec(), `{"maxReplicas": 0, "metrics": [{}, {"type": "Pods"}], "scaleTargetRef": {"kind": "Deployment"}}`)
		})
	}
}

// Clearing a field of what is absent leaves it absent, however deep it is, and
// once the die is tared.
func TestClearWithinWhatIsAbsent(t *testing.T) {
	for name, d := range scalers(t) {
		t.Run(name, func(t *testing.T) {
			want := string(die.MustReleaseJSON(d))
			d.Spec().Behavior().ScaleUp().StabilizationWindowSeconds().Clear()
			d.Spec().Metrics().At(0).Resource().Target().Value().Clear()
			releases(t, d, want)
			if patch := string(die.MustReleaseMergePatch(d)); patch != "{}" {
				t.Errorf("patch %s", patch)
			}
			releases(t, die.Tare(d), want)

			// of what was cleared, and tared
			die.Clear(d.Spec().ScaleTargetRef())
			die.Tare(d)
			want = string(die.MustReleaseJSON(d))
			d.Spec().ScaleTargetRef().Name().Clear()
			releases(t, d, want)
			releases(t, die.Tare(d), want)
		})
	}
}
