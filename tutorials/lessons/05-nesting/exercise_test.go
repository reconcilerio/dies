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

package nesting_test

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	nesting "reconciler.io/dies/tutorials/lessons/05-nesting"
)

func TestNesting(t *testing.T) {
	web, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Metadata().Name().Set("web")
	})
	dietesting.NoError(t, err)

	t.Run("task 1: writing deep within", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return nesting.WithServiceAccount(web, "web-sa") })
		check.NoError(t, "WithServiceAccount should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.Equal(t, "The pods of the Deployment WithServiceAccount returns should run as \"web-sa\".",
			d.Spec().Template().Spec().ServiceAccountName().Get(), "web-sa",
			"each struct field's accessor returns its die: m.Spec().Template().Spec() is the pod's spec.")
		check.Equal(t, "The Deployment WithServiceAccount returns should keep its name.", d.Metadata().Name().Get(), "web",
			"stamp the Deployment you're given, not the blank.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return nesting.WithServiceAccount(check.Failing(web), "web-sa")
		})
		check.Propagated(t, "When its write fails, WithServiceAccount should return the error.", err,
			"return what DieStamp returns: the stamped die, or the error your function returned.")
	})

	t.Run("task 2: a die's root", func(t *testing.T) {
		got := check.Call(t, func() *dieappsv1.DeploymentDie { return nesting.Owner(web.Spec().Template().Spec()) })
		check.Todo(t, 2, got != nil)
		check.Equal(t, "Owner of a Deployment's pod spec should return the Deployment, named \"web\".", got.Metadata().Name().Get(), "web",
			"DieRoot() returns the die at the top, the Deployment, as a die.Die: assert its type with .(*dieappsv1.DeploymentDie).")
	})

	t.Run("task 3: stamping a child", func(t *testing.T) {
		m := web.DieMutable()
		err := check.Do(t, func() error { return nesting.Harden(m, 1000) })
		check.NoError(t, "Harden should succeed.", err)
		sc := m.Spec().Template().Spec().SecurityContext()
		check.Todo(t, 3, die.Has(sc))
		check.Equal(t, "Harden should set the pod's runAsNonRoot to true.", sc.RunAsNonRoot().Get(), true,
			"inside the security context's stamp, the function's die is the security context: sc.RunAsNonRoot().Set(true).")
		check.Equal(t, "Harden should set the pod's runAsUser to 1000.", sc.RunAsUser().Get(), int64(1000))

		err = check.Do(t, func() error { return nesting.Harden(check.FailingMut(t, web.DieMutable()), 1000) })
		check.Propagated(t, "When its writes fail, Harden should return the error.", err,
			"return the error the security context's DieStamp returns: it's the error of your function's writes.")
	})

	t.Run("task 4: a child as a root of its own", func(t *testing.T) {
		spec, err := check.Call2(t, func() (*diecorev1.PodSpecDie, error) { return nesting.PodSpecOf(web, "web-sa") })
		check.NoError(t, "PodSpecOf should succeed.", err)
		check.Todo(t, 4, spec != nil)
		check.Equal(t, "The pod spec PodSpecOf returns should run as \"web-sa\".", spec.ServiceAccountName().Get(), "web-sa")
		check.Equal(t, "The pod spec PodSpecOf returns should be a root of its own, at \".\".", spec.DiePath().String(), ".",
			"stamp the pod spec itself: d.Spec().Template().Spec().DieStamp(…) copies it into a new die of its own.")
		check.Equal(t, "The Deployment given to PodSpecOf should be as it was.",
			web.Spec().Template().Spec().ServiceAccountName().Get(), "",
			"an immutable die never changes: the stamp writes to a copy.")

		failing, err := web.DieStamp(func(m *dieappsv1.DeploymentDieMut) error { check.FailingMut(t, m.Spec().Template().Spec()); return nil })
		dietesting.NoError(t, err)
		_, err = check.Call2(t, func() (*diecorev1.PodSpecDie, error) { return nesting.PodSpecOf(failing, "web-sa") })
		check.Propagated(t, "When its write fails, PodSpecOf should return the error.", err,
			"return what the pod spec's DieStamp returns: the stamped pod spec, or the error your function returned.")
	})

	t.Run("task 5: setting one member of a union", func(t *testing.T) {
		exec, err := diecorev1.ProbeBlank.DieStamp(func(m *diecorev1.ProbeDieMut) error {
			return m.Exec().Command().SetValue("cat", "/tmp/ready")
		})
		dietesting.NoError(t, err)
		p, err := check.Call2(t, func() (*diecorev1.ProbeDie, error) { return nesting.HTTPProbe(exec, "/healthz") })
		check.NoError(t, "HTTPProbe should succeed.", err)
		check.Todo(t, 5, p != nil)
		check.Equal(t, "The probe HTTPProbe returns should check /healthz.", p.HTTPGet().Path().Get(), "/healthz",
			"m.HTTPGet().Path().Set(path)")
		check.Equal(t, "The probe HTTPProbe returns should no longer exec a command.", die.Has(p.Exec()), false,
			"a probe's handler is a union: setting httpGet clears exec. Stamp the probe you're given, so there's an exec to clear.")

		_, err = check.Call2(t, func() (*diecorev1.ProbeDie, error) { return nesting.HTTPProbe(check.Failing(exec), "/healthz") })
		check.Propagated(t, "When its write fails, HTTPProbe should return the error.", err,
			"return what DieStamp returns: the stamped probe, or the error your function returned.")
	})

	t.Run("task 6: securing a Deployment", func(t *testing.T) {
		d, err := dieappsv1.DeploymentBlank.DieStamp(func(m *dieappsv1.DeploymentDieMut) error {
			return m.DieFeed(&appsv1.Deployment{Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Name: "app", LivenessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{
					Exec: &corev1.ExecAction{Command: []string{"check"}},
				}}}},
			}}}})
		})
		dietesting.NoError(t, err)
		secured, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return nesting.Secure(d, "web-sa", 1000) })
		check.NoError(t, "Secure should succeed.", err)
		check.Todo(t, 6, secured != nil)
		pod := secured.Spec().Template().Spec()
		check.Equal(t, "The pods of the Deployment Secure returns should run as \"web-sa\".", pod.ServiceAccountName().Get(), "web-sa",
			"WithServiceAccount, of task 1, sets it: stamp what it returns for the rest.")
		check.Equal(t, "The pods of the Deployment Secure returns should run as non-root.", pod.SecurityContext().RunAsNonRoot().Get(), true,
			"Harden, of task 3, takes a mutable Deployment: call it within a stamp.")
		check.Equal(t, "The pods of the Deployment Secure returns should run as user 1000.", pod.SecurityContext().RunAsUser().Get(), int64(1000))
		probe := pod.Containers().At("app").LivenessProbe()
		check.Equal(t, "The app container's liveness probe should check /healthz over HTTP.", probe.HTTPGet().Path().Get(), "/healthz",
			"….Containers().At(\"app\").LivenessProbe() is the probe's die: set its HTTPGet().Path(), as HTTPProbe, of task 5, does.")
		check.Equal(t, "The app container's liveness probe should no longer run a command.", die.Has(probe.Exec()), false,
			"a probe is a union: writing httpGet clears exec, as it does in task 5.")
		check.Equal(t, "The Deployment given to Secure should keep its exec probe.", die.Has(d.Spec().Template().Spec().Containers().At("app").LivenessProbe().Exec()), true,
			"stamps return copies: the Deployment Secure is given stays as it was.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return nesting.Secure(check.Failing(d), "web-sa", 1000) })
		check.Propagated(t, "When setting the service account fails, Secure should return the error.", err,
			"return the error WithServiceAccount returns, before going on.")
		hardening := check.FailingAt(t, d, func(m *dieappsv1.DeploymentDieMut) *diecorev1.PodSecurityContextDieMut {
			return m.Spec().Template().Spec().SecurityContext()
		})
		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return nesting.Secure(hardening, "web-sa", 1000) })
		check.Propagated(t, "When hardening fails, Secure should return the error.", err,
			"return Harden's error from the function you give DieStamp: errors.Join it with the probe's.")
	})
}
