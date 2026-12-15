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

package apiserver_test

import (
	"context"
	"errors"
	appsv1ac "k8s.io/client-go/applyconfigurations/apps/v1"
	"testing"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Server-side apply: what a die sends is what its manager owns.

// deployment is a minimal valid Deployment, with one container, app.
func deployment(t testing.TB, namespace string) *dieappsv1.DeploymentDie {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set(namespace),
			d.Metadata().Name().Set("web"),
			d.Spec().Selector().MatchLabels().Set("app", "web"),
			d.Spec().Template().Metadata().Labels().Set("app", "web"),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		)
	})
	dietesting.

		// identity is a Deployment with only its identity, to apply nothing else.
		NoError(t, err)
	return stamped

}

func identity(t testing.TB, namespace string) *dieappsv1.DeploymentDie {
	stamped, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Metadata().Namespace().Set(namespace),
			d.Metadata().Name().Set("web"),
		)
	})
	dietesting.

		// apply sends a die's apply patch as a field manager, and returns what the
		// server has after.
		NoError(t, err)
	return stamped

}

func apply(t *testing.T, d *dieappsv1.DeploymentDie, manager string) *dieappsv1.DeploymentDie {
	t.Helper()
	body, err := die.ReleaseApplyPatch(d)
	if err != nil {
		t.Fatal(err)
	}
	got := d.DieMutable()
	if err := dies.Patch(context.Background(), got, client.RawPatch(types.ApplyPatchType, body), client.FieldOwner(manager), client.ForceOwnership); err != nil {
		t.Fatalf("apply %s: %v", body, err)
	}
	return got.DieImmutable()
}

func TestApplyOwnsOnlyWhatWasSet(t *testing.T) {
	ns := namespace(t)
	got := apply(t, deployment(t, ns), "conformance")

	assertOwned(t, got, "conformance", "",
		".spec.selector",
		".spec.template.metadata.labels.app",
		`.spec.template.spec.containers[name="app"].image`,
		`.spec.template.spec.containers[name="app"].name`,
	)
	// the server defaulted what wasn't set, and doesn't say the manager owns it
	if got.Spec().Replicas().Get() != 1 {
		t.Errorf("replicas %d, want the default", got.Spec().Replicas().Get())
	}
}

// A zero value that was set is sent, so it's owned and kept, rather than
// defaulted.
func TestApplySendsExplicitZeroValues(t *testing.T) {
	ns := namespace(t)
	stamped, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Spec().Replicas().Set(0),
			d.Spec().Paused().Set(false),
		)
	})
	dietesting.NoError(t, err)
	got := apply(t, stamped, "conformance")

	if !got.Spec().Replicas().Has() || got.Spec().Replicas().Get() != 0 {
		t.Errorf("replicas %v, want 0", got.Spec().Replicas().Ptr())
	}
	assertOwns(t, got, "conformance", "", ".spec.replicas", ".spec.paused")
}

// A list map merges by key: each manager's elements are its own, and an
// element its manager no longer applies is removed.
func TestApplyMergesListMapsByKey(t *testing.T) {
	ns := namespace(t)
	apply(t, deployment(t, ns), "app")
	sidecar, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Spec().Template().Spec().Containers().Remove("app"),
			d.Spec().Template().Spec().Containers().At("sidecar").Image().Set("sidecar:1"),
		)
	})
	dietesting.NoError(t, err)
	got := apply(t, sidecar, "sidecar")
	if keys := got.Spec().Template().Spec().Containers().Keys(); len(keys) != 2 {
		t.Fatalf("containers %v, want app and sidecar", keys)
	}

	// app applies again, without sidecar, which it doesn't own: it stays
	got = apply(t, deployment(t, ns), "app")
	if !got.Spec().Template().Spec().Containers().Has("sidecar") {
		t.Errorf("app's apply removed sidecar, which it doesn't own")
	}

	// sidecar applies without its container: it's removed
	got = apply(t, identity(t, ns), "sidecar")
	if got.Spec().Template().Spec().Containers().Has("sidecar") {
		t.Errorf("sidecar's container stayed after sidecar stopped applying it")
	}
	if !got.Spec().Template().Spec().Containers().Has("app") {
		t.Errorf("app's container was removed")
	}
}

// Ports are keyed by containerPort and protocol, which defaults to TCP. A
// port set without a protocol is the TCP one, on the die and on the server.
func TestApplyDefaultedListMapKeys(t *testing.T) {
	ns := namespace(t)
	withPort, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Spec().Template().Spec().Containers().At("app").Ports().At(diecorev1.ContainerPortKey{ContainerPort: 8080}).Name().Set("http")
	})
	dietesting.NoError(t, err)
	first := apply(t, withPort, "app")
	again := apply(t, withPort, "app")
	if again.GetResourceVersion() != first.GetResourceVersion() {
		t.Errorf("applying the same port again changed the object")
	}

	udp, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Spec().Template().Spec().Containers().At("app").Ports().At(diecorev1.ContainerPortKey{ContainerPort: 8080, Protocol: diecorev1.ProtocolUDP}).Name().Set("dns")
	})
	dietesting.NoError(t, err)
	got := apply(t, udp, "dns")
	ports := got.Spec().Template().Spec().Containers().At("app").Ports()
	if ports.Len() != 2 {
		t.Fatalf("ports %v, want TCP and UDP", ports.Keys())
	}
	if ports.At(diecorev1.ContainerPortKey{ContainerPort: 8080}).Name().Get() != "http" {
		t.Errorf("the TCP port is %+v", *ports.At(diecorev1.ContainerPortKey{ContainerPort: 8080}).DieRelease())
	}
}

// The server replaces an atomic struct, such as a ConfigMapKeySelector,
// whole, so a die applies it whole: another manager changing its key, from
// what the server has, keeps its name.
func TestApplySendsAtomicStructsWhole(t *testing.T) {
	ns := namespace(t)
	withEnv, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		ref := d.Spec().Template().Spec().Containers().At("app").Env().At("COLOR").ValueFrom().ConfigMapKeyRef()
		return errors.Join(
			ref.Name().Set("settings"),
			ref.Key().Set("color"),
			ref.Optional().Set(true),
		)
	})
	dietesting.NoError(t, err)
	actual := apply(t, withEnv, "app")

	// from the server's state, change only the key, as another manager: an
	// apply is all of a manager's intent, so app applying only this would
	// drop the rest of what it owns
	changed, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.DieFeed(actual.DieRelease()),
			d.Spec().Template().Spec().Containers().At("app").Env().At("COLOR").ValueFrom().ConfigMapKeyRef().Key().Set("colour"),
		)
	})
	dietesting.NoError(t, err)
	got := apply(t, changed, "localizer")
	assertOwns(t, got, "localizer", "", `.spec.template.spec.containers[name="app"].env[name="COLOR"].valueFrom.configMapKeyRef`)
	ref := got.Spec().Template().Spec().Containers().At("app").Env().At("COLOR").ValueFrom().ConfigMapKeyRef()
	if ref.Name().Get() != "settings" || ref.Key().Get() != "colour" || !ref.Optional().Get() {
		t.Errorf("configMapKeyRef %+v, want settings/colour, optional", *ref.DieRelease())
	}
}

// Clear on a field sends null: the manager owns it, and it's absent.
func TestApplyClearRemovesAField(t *testing.T) {
	ns := namespace(t)
	stamped, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Spec().MinReadySeconds().Set(5)
	})
	dietesting.NoError(t, err)
	apply(t, stamped, "rollout")

	stamped2, err := identity(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Spec().MinReadySeconds().Clear()
	})
	dietesting.NoError(t, err)
	got := apply(t, stamped2, "app")
	if got.Spec().MinReadySeconds().Has() {
		t.Errorf("minReadySeconds %d, want it removed", got.Spec().MinReadySeconds().Get())
	}
	assertOwns(t, got, "app", "", ".spec.minReadySeconds")
}

// An apply can't remove another manager's map entry, so removing one is left
// out of the apply, rather than sent as null, which the server would take
// as setting it to "". The manager that owns an entry removes it by no
// longer applying it.
func TestApplyRemovingAMapEntry(t *testing.T) {
	ns := namespace(t)
	stamped, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Metadata().Labels().Set("tier", "web")
	})
	dietesting.NoError(t, err)
	apply(t, stamped, "labeler")

	stamped2, err := identity(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Metadata().Labels().Remove("tier")
	})
	dietesting.NoError(t, err)
	got := apply(t, stamped2, "app")
	if tier := got.GetLabels()["tier"]; tier != "web" {
		t.Errorf("tier %q, want labeler's label untouched", tier)
	}

	got = apply(t, deployment(t, ns), "labeler")
	if got.Metadata().Labels().Has("tier") {
		t.Errorf("labels %v, want tier removed once labeler stopped applying it", got.GetLabels())
	}
}

// Empty sends []: the manager owns a list that's present and empty.
func TestApplyEmptyOwnsAnEmptyList(t *testing.T) {
	ns := namespace(t)
	stamped, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Spec().Template().Spec().Tolerations().Empty()
	})
	dietesting.NoError(t, err)
	got := apply(t, stamped, "app")
	assertOwns(t, got, "app", "", ".spec.template.spec.tolerations")
}

// Status is applied to its subresource, from a blank, as reconcilers do:
// the spec is untouched, and the manager owns only the status it set.
func TestApplyStatusSubresource(t *testing.T) {
	ns := namespace(t)
	apply(t, deployment(t, ns), "app")

	status, err := identity(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		if err := d.Status().ObservedGeneration().Set(1); err != nil {
			return err
		}
		_, err := d.Status().Conditions().At(dieappsv1.DeploymentAvailable).DieStamp(func(c *dieappsv1.DeploymentConditionDieMut) error {
			return errors.Join(
				c.Status().Set(diecorev1.ConditionTrue),
				c.Reason().Set("Reconciled"),
			)
		})
		dietesting.NoError(t, err)
		return nil
	})
	dietesting.NoError(t, err)
	body, err := die.ReleaseApplyPatch(status, die.Subresource("status"))
	if err != nil {
		t.Fatal(err)
	}
	got := status.DieMutable()
	if err := dies.Status().Patch(context.Background(), got, client.RawPatch(types.ApplyPatchType, body), client.FieldOwner("controller"), client.ForceOwnership); err != nil {
		t.Fatal(err)
	}
	if got.Status().Conditions().At(dieappsv1.DeploymentAvailable).Reason().Get() != "Reconciled" {
		t.Errorf("status %+v", *got.Status().DieRelease())
	}
	if got.Spec().Template().Spec().Containers().At("app").Image().Get() != "app:1" {
		t.Errorf("spec %+v", *got.Spec().DieRelease())
	}
	assertOwned(t, got, "controller", "status",
		".status.observedGeneration",
		`.status.conditions[type="Available"].reason`,
		`.status.conditions[type="Available"].status`,
		`.status.conditions[type="Available"].type`,
	)
}

// An object die's intent is an apply configuration of its own type, for
// controller-runtime's typed Apply, whose result is a die of its type; or of
// client-go's type, from die.ReleaseApplyConfigurationAs.
func TestApplyConfigurations(t *testing.T) {
	ns := namespace(t)
	ctx := context.Background()

	if err := dies.Apply(ctx, die.MustReleaseApplyConfigurationAs[appsv1ac.DeploymentApplyConfiguration](deployment(t, ns)), client.FieldOwner("typed")); err != nil {
		t.Fatal(err)
	}

	stamped, err := deployment(t, ns).DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return d.Spec().Replicas().Set(3)
	})
	dietesting.NoError(t, err)
	ac := stamped.DieMustReleaseApplyConfiguration()
	if err := dies.Apply(ctx, ac, client.FieldOwner("adapted"), client.ForceOwnership); err != nil {
		t.Fatal(err)
	}
	got := ac.MustApplied()
	if got.Spec().Replicas().Get() != 3 {
		t.Errorf("replicas %v", got.Spec().Replicas().Ptr())
	}
	assertOwned(t, got, "adapted", "",
		".spec.replicas",
		".spec.selector",
		".spec.template.metadata.labels.app",
		`.spec.template.spec.containers[name="app"].image`,
		`.spec.template.spec.containers[name="app"].name`,
	)
}
