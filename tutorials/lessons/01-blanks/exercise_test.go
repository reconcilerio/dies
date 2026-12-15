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

package blanks_test

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	blanks "reconciler.io/dies/tutorials/lessons/01-blanks"
)

// web is a Deployment as a server might return it, made the way lesson 9
// teaches: fed from a Go value.
func web(t *testing.T, replicas *int32) *dieappsv1.DeploymentDie {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return m.DieFeed(&appsv1.Deployment{
			Spec: appsv1.DeploymentSpec{
				Replicas: replicas,
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{
					{Name: "sidecar", Image: "proxy:2"},
					{Name: "app", Image: "web:1.4"},
				}}},
			},
		})
	})
	dietesting.NoError(t, err)
	return stamped

}

func TestBlanks(t *testing.T) {
	t.Run("task 1: the blank's kind", func(t *testing.T) {
		kind := check.Call(t, blanks.BlankKind)
		check.Todo(t, 1, kind != "")
		check.Equal(t, "BlankKind should return the kind the Deployment blank has.", kind, "Deployment",
			"a blank has its apiVersion and kind already set: read the kind as you would any field.")
	})

	t.Run("task 2: the app container's image", func(t *testing.T) {
		image := check.Call(t, func() string { return blanks.AppImage(web(t, nil)) })
		check.Todo(t, 2, image != "")
		check.Equal(t, "AppImage should return the image of the container named \"app\".", image, "web:1.4",
			"follow the accessors down: d.Spec().Template().Spec().Containers(), then .At(\"app\") finds the container by its name.",
			"proxy:2 is the sidecar's image: look the container up by name rather than by position.")
		missing := check.Call(t, func() string { return blanks.AppImage(dieappsv1.DeploymentBlank) })
		check.Equal(t, "AppImage of a Deployment with no containers should return \"\".", missing, "",
			"reads never fail: reading a container that isn't there reads its zero value.")
	})

	t.Run("task 3: replicas, and whether they're set", func(t *testing.T) {
		three, zero := int32(3), int32(0)
		replicas, set := check.Call2(t, func() (int32, bool) { return blanks.Replicas(web(t, &three)) })
		check.Todo(t, 3, replicas != 0 || set)
		check.Equal(t, "Replicas of a Deployment with 3 replicas should return 3.", replicas, int32(3),
			"d.Spec().Replicas() is the field's handle: Get() reads its value.")
		check.Equal(t, "Replicas of a Deployment with 3 replicas should say they're set.", set, true,
			"Has() reports whether the field is present.")

		replicas, set = check.Call2(t, func() (int32, bool) { return blanks.Replicas(web(t, &zero)) })
		check.Equal(t, "Replicas of a Deployment with replicas: 0 should say they're set, to 0.", set, true,
			"0 is a value like any other: Has() tells a field set to 0 from one that isn't there.")
		check.Equal(t, "Replicas of a Deployment with replicas: 0 should return 0.", replicas, int32(0))

		replicas, set = check.Call2(t, func() (int32, bool) { return blanks.Replicas(web(t, nil)) })
		check.Equal(t, "Replicas of a Deployment without replicas should say they aren't set.", set, false,
			"Get() of a field that isn't there reads 0, so it can't tell you; Has() can.")
		check.Equal(t, "Replicas of a Deployment without replicas should return 0.", replicas, int32(0))
	})

	t.Run("task 4: where the replicas are", func(t *testing.T) {
		path := check.Call(t, blanks.ReplicasPath)
		check.Todo(t, 4, path != "")
		check.Equal(t, "ReplicasPath should return the replicas' location.", path, ".spec.replicas",
			"every die and handle knows where it is: DiePath() returns its location, and String() spells it.",
			"you don't need a Deployment of your own to find a location: the blank has the same fields.")
	})

	t.Run("task 5: a dashboard's line", func(t *testing.T) {
		three, zero := int32(3), int32(0)
		line := check.Call(t, func() string { return blanks.Summary(web(t, &three)) })
		check.Todo(t, 5, line != "")
		check.Equal(t, "Summary of a Deployment with 3 replicas should say its app runs 3.", line, "web:1.4 runs 3",
			"AppImage, of task 2, reads the image, and Replicas, of task 3, the replicas: fmt.Sprintf(\"%s runs %d\", …) formats them.")
		line = check.Call(t, func() string { return blanks.Summary(web(t, &zero)) })
		check.Equal(t, "Summary of a Deployment with replicas: 0 should say its app runs 0.", line, "web:1.4 runs 0",
			"replicas: 0 is set: check whether they're set, as Replicas reports, not whether they're 0.")
		line = check.Call(t, func() string { return blanks.Summary(web(t, nil)) })
		check.Equal(t, "Summary of a Deployment without replicas should say it runs the default, and where the replicas are missing.", line, "web:1.4 runs 1, as .spec.replicas isn't set",
			"when Replicas says they aren't set, the server runs 1: ReplicasPath, of task 4, says where they'd be.")
	})
}
