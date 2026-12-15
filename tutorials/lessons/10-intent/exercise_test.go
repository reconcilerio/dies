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

package intent_test

import (
	"errors"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	intent "reconciler.io/dies/tutorials/lessons/10-intent"
)

func TestIntent(t *testing.T) {
	one := int32(1)
	server := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", ResourceVersion: "10", Labels: map[string]string{"app": "web"}},
		Spec:       appsv1.DeploymentSpec{Replicas: &one},
	}
	replicas := "set .spec.replicas = 3"

	t.Run("task 1: describing intent", func(t *testing.T) {
		d, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return m.Spec().Replicas().Set(3)
		})
		dietesting.NoError(t, err)
		got := check.Call(t, func() string { return intent.Describe(d) })
		check.Todo(t, 1, got != "")
		check.Equal(t, "Describe of a Deployment scaled to 3 should describe setting its replicas.", got, replicas,
			"die.Intent(d) describes a die's intent, one change per line.")
	})

	t.Run("task 2: an update of the server's object", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return intent.Update(server, 3) })
		check.NoError(t, "Update should succeed.", err)
		check.Todo(t, 2, d != nil)
		check.Equal(t, "The Deployment Update returns should have 3 replicas.", d.Spec().Replicas().Get(), int32(3))
		check.Equal(t, "The Deployment Update returns should be the server's, at resource version 10.", d.Metadata().ResourceVersion().Get(), "10",
			"feed the server's Deployment to the mutable die, then set the replicas.")
		check.Equal(t, "Its only intent should be the replicas.", die.Intent(d), replicas,
			"feeding replaces a die's value and discards its intent, so feed first, and then set the replicas: the feed is the value, and the replicas the change.")

		twice := server.DeepCopy()
		twice.Spec.Template.Spec.Containers = []corev1.Container{{Name: "app"}, {Name: "app"}}
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return intent.Update(twice, 3) })
		check.True(t, "Update of a Deployment with two containers named \"app\" should return an error.", err != nil,
			"a die can't hold two containers with the same name, so the feed fails: return its error from your stamp's function, errors.Join'd with the write's.")
	})

	t.Run("task 3: taring", func(t *testing.T) {
		update, _ := intent.Update(server, 3)
		if update == nil {
			update = dieappsv1.DeploymentBlank
		}
		d := check.Call(t, func() *dieappsv1.DeploymentDie { return intent.Settled(update) })
		check.Todo(t, 3, d != nil)
		check.Equal(t, "The Deployment Settled returns should have no intent.", die.Intent(d), "",
			"die.Tare(d) folds a die's intent into its value, as taring a scale makes what's on it the new zero.")
		check.Equal(t, "The Deployment Settled returns should keep its value: 3 replicas.", d.Spec().Replicas().Get(), int32(3),
			"taring keeps the value, and forgets only that it was a change.")
	})

	t.Run("task 4: rebasing", func(t *testing.T) {
		update, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return errors.Join(m.DieFeed(server), m.Spec().Replicas().Set(3))
		})
		dietesting.NoError(t, err)
		latest := server.DeepCopy()
		latest.ResourceVersion = "11"
		latest.Labels["team"] = "a"
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return intent.Retry(update, latest) })
		check.NoError(t, "Retry should succeed.", err)
		check.Todo(t, 4, d != nil)
		check.Equal(t, "The Deployment Retry returns should be at the latest resource version, 11.", d.Metadata().ResourceVersion().Get(), "11",
			"die.Rebase(m, latest) replaces the die's value with latest.")
		check.Equal(t, "It should have the label the server added meanwhile.", d.Metadata().Labels().At("team"), "a")
		check.Equal(t, "It should keep the update's intent: 3 replicas.", die.Intent(d), replicas,
			"feeding latest would discard the intent; die.Rebase keeps it, on top of the new value.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return intent.Retry(check.Failing(update), latest) })
		check.Propagated(t, "When the rebase fails, Retry should return the error.", err,
			"die.Rebase is a write, so it returns an error: return it, from the function you give DieStamp.")
	})

	t.Run("task 5: scaling, with retries", func(t *testing.T) {
		var sent []*dieappsv1.DeploymentDie
		latest := server.DeepCopy()
		latest.ResourceVersion = "11"
		latest.Labels["team"] = "a"
		conflictOnce := func(update *dieappsv1.DeploymentDie) (*appsv1.Deployment, error) {
			sent = append(sent, update)
			if len(sent) == 1 {
				return latest, intent.ErrConflict
			}
			return nil, nil
		}
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return intent.Scale(server, 3, conflictOnce) })
		check.NoError(t, "Scale should succeed after one conflict.", err)
		check.Todo(t, 5, d != nil || len(sent) > 0)
		if !check.Equal(t, "Scale should send the update twice: once, and again after the conflict.", len(sent), 2,
			"send the update Update, of task 2, makes; when send returns ErrConflict, send it again, on the latest Deployment.") {
			return
		}
		check.Equal(t, "The first update should be of the Deployment as the server sent it.", sent[0].Metadata().ResourceVersion().Get(), "10")
		check.Equal(t, "The second update should be on the latest Deployment, at resource version 11.", sent[1].Metadata().ResourceVersion().Get(), "11",
			"Retry, of task 4, moves the update onto the latest Deployment send returned.")
		check.Equal(t, "The second update should keep the change: 3 replicas.", die.Intent(sent[1]), replicas,
			"Retry keeps the update's intent, on top of the latest Deployment.")
		check.Equal(t, "The Deployment Scale returns should have 3 replicas.", d.Spec().Replicas().Get(), int32(3))
		check.Equal(t, "The Deployment Scale returns should have the label the server added.", d.Metadata().Labels().At("team"), "a")
		check.Equal(t, "The Deployment Scale returns should be settled, without intent.", die.Intent(d), "",
			"after a send succeeds, Settled, of task 3, folds the intent into the value.")

		sent = nil
		alwaysConflict := func(update *dieappsv1.DeploymentDie) (*appsv1.Deployment, error) {
			sent = append(sent, update)
			return latest, intent.ErrConflict
		}
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return intent.Scale(server, 3, alwaysConflict) })
		check.Equal(t, "Scale should send at most 3 times.", len(sent), 3)
		if check.True(t, "Scale should return an error after 3 conflicts.", err != nil) {
			check.True(t, "Scale's error should wrap ErrConflict.", errors.Is(err, intent.ErrConflict),
				"wrap it with fmt.Errorf's %w.")
			check.True(t, "Scale's error should describe the change it couldn't make.", strings.Contains(err.Error(), replicas),
				"Describe, of task 1, describes the update's intent.")
		}

		sent = nil
		failing := func(update *dieappsv1.DeploymentDie) (*appsv1.Deployment, error) {
			sent = append(sent, update)
			return nil, check.Injected
		}
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return intent.Scale(server, 3, failing) })
		check.Propagated(t, "When send fails with an error that isn't a conflict, Scale should return it.", err,
			"retry only on ErrConflict, which errors.Is(err, ErrConflict) tells: return any other error as it is.")
		check.Equal(t, "Scale shouldn't retry an error that isn't a conflict.", len(sent), 1,
			"a conflict is worth retrying, on the latest Deployment: another error, such as a lost connection, is the caller's to handle.")
	})
}
