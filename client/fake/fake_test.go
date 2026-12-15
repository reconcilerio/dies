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

package fake_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	corev1ac "k8s.io/client-go/applyconfigurations/core/v1"
	clienttesting "k8s.io/client-go/testing"

	dieapiextensionsv1 "reconciler.io/dies/apis/v2/apiextensions/v1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dieauthenticationv1 "reconciler.io/dies/apis/v2/authentication/v1"
	dieautoscalingv1 "reconciler.io/dies/apis/v2/autoscaling/v1"
	diecertificatesv1 "reconciler.io/dies/apis/v2/certificates/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diepolicyv1 "reconciler.io/dies/apis/v2/policy/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// epoch is a time the tests set the client's clock to.
var epoch = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func scheme(t *testing.T) *schemes.Composite {
	t.Helper()
	cs := schemes.NewComposite()
	dietesting.NoError(t, schemes.NewBuilder(diecorev1.SchemeBuilder.Add, dieapiextensionsv1.SchemeBuilder.Add, dieappsv1.SchemeBuilder.Add, dieauthenticationv1.SchemeBuilder.Add, dieautoscalingv1.SchemeBuilder.Add, diecertificatesv1.SchemeBuilder.Add, diepolicyv1.SchemeBuilder.Add).AddToComposite(cs))
	return cs
}

// pod is a pod die of a name, in the default namespace.
func pod(t *testing.T, name string, fns ...func(*diecorev1.PodDieMut) error) *diecorev1.PodDie {
	t.Helper()
	d, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		if err := errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set(name),
		); err != nil {
			return err
		}
		for _, fn := range fns {
			if err := fn(m); err != nil {
				return err
			}
		}
		return nil
	})
	dietesting.NoError(t, err)
	return d
}

// ac is a die's intent as an apply configuration.
func ac(d die.Die, scopes ...die.Scope) runtime.ApplyConfiguration {
	return die.MustReleaseApplyConfiguration(d, scopes...)
}

func managers(obj metav1.Object) []string {
	var out []string
	for _, f := range obj.GetManagedFields() {
		out = append(out, f.Manager)
	}
	slices.Sort(out)
	return out
}

// Seeded objects of any type are read as any type.
func TestSeeded(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(
		pod(t, "die", func(m *diecorev1.PodDieMut) error { return m.Spec().NodeName().Set("node-1") }),
		&corev1.Pod{Namespace: "default", Name: "go"},
	))
	pods := client.For[*diecorev1.PodDie](c)
	got, err := pods.Get(ctx, client.KeyOf(pod(t, "die")))
	dietesting.NoError(t, err)
	if n := got.Spec().NodeName().Get(); n != "node-1" {
		t.Errorf("nodeName %q", n)
	}
	gp, err := client.For[*corev1.Pod](c).Get(ctx, client.KeyOf(&corev1.Pod{Namespace: "default", Name: "die"}))
	dietesting.NoError(t, err)
	if gp.Spec.NodeName != "node-1" {
		t.Errorf("nodeName %q", gp.Spec.NodeName)
	}
	list, err := pods.List(ctx)
	dietesting.NoError(t, err)
	if len(list.Items) != 2 {
		t.Errorf("%d items", len(list.Items))
	}
}

// Apply is server-side apply: it creates, keeps each manager's fields, and
// conflicts on another manager's, unless forced.
func TestApply(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t)))

	// an apply creates the object, from a die's intent
	created, err := pods.Apply(ctx, ac(pod(t, "web", func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Labels().Set("app", "web"),
			m.Spec().NodeName().Set("node-1"),
		)
	})), client.FieldOwner("a"))
	dietesting.NoError(t, err)
	if got := managers(created); !slices.Equal(got, []string{"a"}) {
		t.Errorf("managers %v", got)
	}

	// another manager's apply keeps a's fields
	b, err := pods.Apply(ctx, ac(pod(t, "web", func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Labels().Set("tier", "frontend")
	})), client.FieldOwner("b"))
	dietesting.NoError(t, err)
	if b.Metadata().Labels().At("app") != "web" || b.Metadata().Labels().At("tier") != "frontend" {
		t.Errorf("labels %s", die.Intent(b.Metadata()))
	}
	if got := managers(b); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("managers %v", got)
	}

	// setting a's field conflicts, unless forced
	takeOver := pod(t, "web", func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Labels().Set("tier", "frontend"),
			m.Spec().NodeName().Set("node-2"),
		)
	})
	if _, err := pods.Apply(ctx, ac(takeOver), client.FieldOwner("b")); !apierrors.IsConflict(err) {
		t.Errorf("error %v, want a conflict", err)
	}
	forced, err := pods.Apply(ctx, ac(takeOver), client.FieldOwner("b"), client.ForceOwnership)
	dietesting.NoError(t, err)
	if got := forced.Spec().NodeName().Get(); got != "node-2" {
		t.Errorf("nodeName %q", got)
	}

	// a's next apply without the label removes it: an apply is all of a
	// manager's intent
	a, err := pods.Apply(ctx, ac(pod(t, "web")), client.FieldOwner("a"))
	dietesting.NoError(t, err)
	if a.Metadata().Labels().Has("app") || !a.Metadata().Labels().Has("tier") {
		t.Errorf("labels %v", a.GetLabels())
	}
}

// Writes from a die that was read send what was written since.
func TestPatchIntent(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(pod(t, "web"))))
	got, err := pods.Get(ctx, client.KeyOf(pod(t, "web")))
	dietesting.NoError(t, err)
	got, err = got.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Spec().NodeName().Set("node-1")
	})
	dietesting.NoError(t, err)
	got, err = pods.Patch(ctx, client.KeyOf(got), client.Intent(got), client.FieldOwner("p"))
	dietesting.NoError(t, err)
	if got.Spec().NodeName().Get() != "node-1" || !slices.Equal(managers(got), []string{"p"}) {
		t.Errorf("nodeName %q, managers %v", got.Spec().NodeName().Get(), managers(got))
	}
	// and of the status subresource, the status
	got, err = got.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Status().Phase().Set(corev1.PodRunning)
	})
	dietesting.NoError(t, err)
	got, err = pods.SubResource("status").Patch(ctx, client.KeyOf(got), client.Intent(got))
	dietesting.NoError(t, err)
	if got.Status().Phase().Get() != corev1.PodRunning {
		t.Errorf("phase %q", got.Status().Phase().Get())
	}
}

func TestWatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t)))
	w, err := pods.Watch(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	defer w.Stop()
	_, err = pods.Create(ctx, pod(t, "web"))
	dietesting.NoError(t, err)
	select {
	case e := <-w.ResultChan():
		dietesting.NoError(t, e.Err)
		if e.Type != watch.Added || e.Object.GetName() != "web" {
			t.Errorf("event %s %s", e.Type, e.Object.GetName())
		}
	case <-ctx.Done():
		t.Fatal("no event")
	}
}

// Cluster-scoped kinds are found without a namespace.
func TestClusterScoped(t *testing.T) {
	ctx := context.Background()
	namespaces := client.For[*diecorev1.NamespaceDie](fake.New(scheme(t)))
	ns, err := diecorev1.NamespaceBlank.DieStamp(func(m *diecorev1.NamespaceDieMut) error {
		return m.Metadata().Name().Set("team-a")
	})
	dietesting.NoError(t, err)
	_, err = namespaces.Create(ctx, ns)
	dietesting.NoError(t, err)
	list, err := namespaces.List(ctx)
	dietesting.NoError(t, err)
	if len(list.Items) != 1 || list.Items[0].GetName() != "team-a" {
		t.Errorf("items %v", list.Items)
	}
}

// A kind with no Go type is declared, and held as unstructured objects.
func TestUnstructuredKind(t *testing.T) {
	ctx := context.Background()
	gvk := schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Thing"}
	thing, err := dieunstructured.BlankFor("acme.dev/v1", "Thing").DieStamp(func(m *dieunstructured.ObjectMut) error {
		return errors.Join(
			m.Node().Field("metadata").Field("namespace").Set("default"),
			m.Node().Field("metadata").Field("name").Set("web"),
			m.Node().Field("spec").Field("size").Set(int64(1)),
		)
	})
	dietesting.NoError(t, err)
	things := client.ForKind[*dieunstructured.Object](fake.New(scheme(t), fake.WithKind(gvk, schemes.Resource{Namespaced: true})), gvk)

	applied, err := things.Apply(ctx, ac(thing), client.FieldOwner("a"))
	dietesting.NoError(t, err)
	if got := applied.Node().Field("spec").Field("size").Get(); got != int64(1) {
		t.Errorf("size %v (%T)", got, got)
	}
	if got := managers(applied); !slices.Equal(got, []string{"a"}) {
		t.Errorf("managers %v", got)
	}
	list, err := things.List(ctx)
	dietesting.NoError(t, err)
	if len(list.Items) != 1 || list.Kind != "ThingList" {
		t.Errorf("list %s, %d items", list.Kind, len(list.Items))
	}
}

// Reactors on the fake dynamic client fail or intercept requests.
func TestReactors(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(pod(t, "web")))
	boom := errors.New("boom")
	c.Dynamic.PrependReactor("delete", "pods", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, boom
	})
	pods := client.For[*diecorev1.PodDie](c)
	if err := pods.Delete(ctx, client.KeyOf(pod(t, "web"))); !errors.Is(err, boom) {
		t.Errorf("error %v, want boom", err)
	}
	if _, err := pods.Get(ctx, client.KeyOf(pod(t, "web"))); err != nil {
		t.Errorf("get after a failed delete: %v", err)
	}
	var verbs []string
	for _, a := range c.Dynamic.Actions() {
		verbs = append(verbs, a.GetVerb())
	}
	if !slices.Equal(verbs, []string{"delete", "get"}) {
		t.Errorf("actions %v", verbs)
	}
}

// A seed must say its kind, if the scheme doesn't register its type.
func TestSeedingErrors(t *testing.T) {
	stamped, err := dieunstructured.Blank.DieStamp(func(m *dieunstructured.ObjectMut) error {
		return m.Node().Field("metadata").Field("name").Set("x")
	})
	dietesting.NoError(t, err)
	_, err = fake.NewE(scheme(t), fake.WithObjects(stamped))
	if err == nil {
		t.Error("seeded an object without a kind")
	}
}

// Objects have resource versions, and a write of a stale one conflicts.
func TestResourceVersions(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(pod(t, "web"))))
	read, err := pods.Get(ctx, client.KeyOf(pod(t, "web")))
	dietesting.NoError(t, err)
	if read.GetResourceVersion() == "" {
		t.Fatal("no resource version")
	}
	stamped, err := read.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Spec().NodeName().Set("node-1")
	})
	dietesting.NoError(t, err)
	updated, err := pods.Update(ctx, stamped)
	dietesting.NoError(t, err)
	if updated.GetResourceVersion() == read.GetResourceVersion() {
		t.Errorf("resource version %s unchanged", updated.GetResourceVersion())
	}
	// read is stale now
	stamped2, err := read.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Spec().NodeName().Set("node-2")
	})
	dietesting.NoError(t, err)
	if _, err := pods.Update(ctx, stamped2); !apierrors.IsConflict(err) {
		t.Errorf("error %v, want a conflict", err)
	}
	if _, err := pods.Create(ctx, updated); err == nil {
		t.Error("created an object with a resource version")
	}
}

// Kinds with no Go type each keep their kind, however many share a group
// version.
func TestUnstructuredKinds(t *testing.T) {
	ctx := context.Background()
	gv := schema.GroupVersion{Group: "acme.dev", Version: "v1"}
	c := fake.New(scheme(t),
		fake.WithKind(gv.WithKind("Thing"), schemes.Resource{Namespaced: true}),
		fake.WithKind(gv.WithKind("Gadget"), schemes.Resource{}),
	)
	for _, k := range []struct{ kind, ns string }{{"Thing", "default"}, {"Gadget", ""}} {
		obj, err := dieunstructured.BlankFor(gv.String(), k.kind).DieStamp(func(m *dieunstructured.ObjectMut) error {
			if k.ns != "" {
				if err := m.Node().Field("metadata").Field("namespace").Set(k.ns); err != nil {
					return err
				}
			}
			return errors.Join(
				m.Node().Field("metadata").Field("name").Set("web"),
				m.Node().Field("spec").Field("kindName").Set(k.kind),
			)
		})
		dietesting.NoError(t, err)
		objs := client.ForKind[*dieunstructured.Object](c, gv.WithKind(k.kind))
		got, err := objs.Apply(ctx, ac(obj), client.FieldOwner("a"))
		dietesting.NoError(t, err)
		if got.GetObjectKind().GroupVersionKind().Kind != k.kind || got.GetNamespace() != k.ns {
			t.Errorf("%s: got %s %s/%s", k.kind, got.GetObjectKind().GroupVersionKind(), got.GetNamespace(), got.GetName())
		}
		if got, err := objs.Get(ctx, client.KeyOf(obj)); err != nil || got.Node().Field("spec").Field("kindName").Get() != k.kind {
			t.Errorf("%s: get %v, %v", k.kind, got, err)
		}
	}
}

// thingApplyConfiguration is an apply configuration of a kind with no Go
// type, that isn't a die's.
type thingApplyConfiguration struct {
	APIVersion string            `json:"apiVersion"`
	Kind       string            `json:"kind"`
	Metadata   metav1.ObjectMeta `json:"metadata"`
}

func (thingApplyConfiguration) IsApplyConfiguration() {}

// An apply returns the object applied, as a typed client's type, or, of
// the untyped client, an unstructured object; its kind must be the
// client's.
func TestApplyResults(t *testing.T) {
	ctx := context.Background()
	thingGVK := schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Thing"}
	c := fake.New(scheme(t), fake.WithKind(thingGVK, schemes.Resource{Namespaced: true}))
	owner := client.FieldOwner("a")
	clientGo := die.MustReleaseApplyConfigurationAs[corev1ac.PodApplyConfiguration](pod(t, "web"))
	thing := thingApplyConfiguration{"acme.dev/v1", "Thing", metav1.ObjectMeta{Namespace: "default", Name: "web"}}

	for name, tc := range map[string]struct {
		apply func() (client.Object, error)
		want  string
	}{
		"typed, client-go's": {
			func() (client.Object, error) { return client.For[*diecorev1.PodDie](c).Apply(ctx, clientGo, owner) },
			"*v1.PodDie",
		},
		"typed, another category's die": {
			func() (client.Object, error) {
				return client.For[*diecorev1.PodDieMut](c).Apply(ctx, ac(pod(t, "web")), owner)
			},
			"*v1.PodDieMut",
		},
		"typed, the Go type": {
			func() (client.Object, error) { return client.For[*corev1.Pod](c).Apply(ctx, ac(pod(t, "web")), owner) },
			"*v1.Pod",
		},
		"typed, of a kind with no Go type": {
			func() (client.Object, error) {
				return client.ForKind[*unstructured.Unstructured](c, thingGVK).Apply(ctx, thing, owner)
			},
			"*unstructured.Unstructured",
		},
		"untyped, a die's": {
			func() (client.Object, error) { return c.Apply(ctx, ac(pod(t, "web").DieMutable()), owner) },
			"*unstructured.Unstructured",
		},
		"untyped, of a kind with no Go type": {
			func() (client.Object, error) { return c.Apply(ctx, thing, owner) },
			"*unstructured.Unstructured",
		},
	} {
		got, err := tc.apply()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if gt := fmt.Sprintf("%T", got); gt != tc.want || got.GetName() != "web" {
			t.Errorf("%s: got %s %q, want %s", name, gt, got.GetName(), tc.want)
		}
	}

	if _, err := c.Apply(ctx, thingApplyConfiguration{APIVersion: "acme.dev/v1", Kind: "Thing"}, owner); err == nil {
		t.Error("applied without a name")
	}
	if _, err := client.For[*diecorev1.PodDie](c).Apply(ctx, thing, owner); err == nil {
		t.Error("applied a thing by a client of pods")
	}
}

// A die's apply configuration for a subresource is released with its scope,
// as its own kind's, or a die.ApplyConfiguration.
func TestApplyStatus(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t), fake.WithObjects(pod(t, "web"))))
	running := pod(t, "web", func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Status().Phase().Set(corev1.PodRunning),
			m.Spec().NodeName().Set("not-sent"),
		)
	})
	for name, cfg := range map[string]runtime.ApplyConfiguration{
		"client-go's":                die.MustReleaseApplyConfigurationAs[corev1ac.PodApplyConfiguration](running, die.Subresource("status")),
		"a die.ApplyConfigurationOf": running.DieMustReleaseApplyConfiguration(die.Subresource("status")),
	} {
		got, err := pods.SubResource("status").Apply(ctx, cfg, client.FieldOwner("kubelet"))
		dietesting.NoError(t, err)
		if got.Status().Phase().Get() != corev1.PodRunning || got.Spec().NodeName().Get() != "" {
			t.Errorf("%s: phase %q, nodeName %q", name, got.Status().Phase().Get(), got.Spec().NodeName().Get())
		}
	}
}

// A kind with a status subresource is written as the API server writes it:
// the main resource keeps the status held, the status subresource keeps all
// but the status, and a new object has none.
func TestStatusSubresource(t *testing.T) {
	ctx := context.Background()
	running := func(m *diecorev1.PodDieMut) error { return m.Status().Phase().Set(corev1.PodRunning) }
	onNode := func(node string) func(m *diecorev1.PodDieMut) error {
		return func(m *diecorev1.PodDieMut) error { return m.Spec().NodeName().Set(node) }
	}
	pods := client.For[*diecorev1.PodDie](fake.New(scheme(t)))
	status := pods.SubResource("status")

	// a create drops the status
	created, err := pods.Create(ctx, pod(t, "web", running, onNode("node-1")))
	dietesting.NoError(t, err)
	if created.Status().Phase().Has() || created.Spec().NodeName().Get() != "node-1" {
		t.Errorf("created %s", die.Intent(created))
	}

	// the status subresource writes only the status
	moved, err := created.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(running(m), onNode("node-2")(m))
	})
	dietesting.NoError(t, err)
	st, err := status.Update(ctx, moved)
	dietesting.NoError(t, err)
	if st.Status().Phase().Get() != corev1.PodRunning || st.Spec().NodeName().Get() != "node-1" {
		t.Errorf("status update: phase %q, nodeName %q", st.Status().Phase().Get(), st.Spec().NodeName().Get())
	}

	// the main resource keeps the status
	moved, err = st.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(onNode("node-3")(m), m.Status().Phase().Set(corev1.PodFailed))
	})
	dietesting.NoError(t, err)
	main, err := pods.Update(ctx, moved)
	dietesting.NoError(t, err)
	if main.Status().Phase().Get() != corev1.PodRunning || main.Spec().NodeName().Get() != "node-3" {
		t.Errorf("main update: phase %q, nodeName %q", main.Status().Phase().Get(), main.Spec().NodeName().Get())
	}

	// as do patches and applies; an apply's managed fields are of the
	// subresource it was sent to
	failed, err := main.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Status().Phase().Set(corev1.PodFailed)
	})
	dietesting.NoError(t, err)
	patched, err := pods.Patch(ctx, client.KeyOf(main), client.Intent(failed, die.Only(failed.Status())))
	dietesting.NoError(t, err)
	if patched.Status().Phase().Get() != corev1.PodRunning {
		t.Errorf("main patch of the status: phase %q", patched.Status().Phase().Get())
	}
	// the status updates above, of no field owner, own the phase, so the
	// kubelet forces it, as on an API server
	applied, err := status.Apply(ctx, pod(t, "web", func(m *diecorev1.PodDieMut) error {
		return m.Status().Phase().Set(corev1.PodSucceeded)
	}).DieMustReleaseApplyConfiguration(die.Subresource("status")), client.FieldOwner("kubelet"), client.ForceOwnership)
	dietesting.NoError(t, err)
	if applied.Status().Phase().Get() != corev1.PodSucceeded || applied.Spec().NodeName().Get() != "node-3" {
		t.Errorf("status apply: phase %q, nodeName %q", applied.Status().Phase().Get(), applied.Spec().NodeName().Get())
	}
	var subresourceOf []string
	for _, f := range applied.GetManagedFields() {
		if f.Manager == "kubelet" {
			subresourceOf = append(subresourceOf, f.Subresource)
		}
	}
	if !slices.Equal(subresourceOf, []string{"status"}) {
		t.Errorf("kubelet's managed fields are of %q", subresourceOf)
	}

	// the status of a pod that doesn't exist isn't found
	if _, err := status.Update(ctx, pod(t, "missing", running)); !apierrors.IsNotFound(err) {
		t.Errorf("error %v, want not found", err)
	}
}

// A subresource the kind doesn't serve isn't found, and one the fake
// doesn't serve, but status, isn't supported.
func TestSubresources(t *testing.T) {
	ctx := context.Background()
	c := fake.New(scheme(t), fake.WithObjects(pod(t, "web")))
	pods := client.For[*diecorev1.PodDie](c)
	if _, err := pods.SubResource("bogus").Get(ctx, client.KeyOf(pod(t, "web"))); !apierrors.IsNotFound(err) {
		t.Errorf("bogus: error %v, want not found", err)
	}
	if _, err := pods.SubResource("resize").Get(ctx, client.KeyOf(pod(t, "web"))); !apierrors.IsMethodNotSupported(err) {
		t.Errorf("resize: error %v, want not supported", err)
	}
	// a config map has no status subresource; its status, if it had one,
	// would be the main resource's
	cms := client.For[*diecorev1.ConfigMapDie](c)
	cm, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("web"),
		)
	})
	dietesting.NoError(t, err)
	_, err = cms.Create(ctx, cm)
	dietesting.NoError(t, err)
	if _, err := cms.SubResource("status").Get(ctx, client.KeyOf(cm)); !apierrors.IsNotFound(err) {
		t.Errorf("config map status: error %v, want not found", err)
	}
}

// A declared kind's resource has the names it's declared with, as requests
// of it say.
func TestDeclaredNames(t *testing.T) {
	ctx := context.Background()
	gvk := schema.GroupVersionKind{Group: "acme.dev", Version: "v1", Kind: "Sprocket"}
	c := fake.New(scheme(t), fake.WithKind(gvk, schemes.Resource{Plural: "sprocketry", Namespaced: true}))
	obj, err := dieunstructured.BlankFor("acme.dev/v1", "Sprocket").DieStamp(func(m *dieunstructured.ObjectMut) error {
		return errors.Join(
			m.Node().Field("metadata").Field("namespace").Set("default"),
			m.Node().Field("metadata").Field("name").Set("web"),
		)
	})
	dietesting.NoError(t, err)
	sprockets := client.ForKind[*dieunstructured.Object](c, gvk)
	_, err = sprockets.Apply(ctx, ac(obj), client.FieldOwner("a"))
	dietesting.NoError(t, err)
	if got := c.Dynamic.Actions()[0].GetResource().Resource; got != "sprocketry" {
		t.Errorf("resource %q", got)
	}
	// and lists, by its plural, which the fake dynamic client would guess
	list, err := sprockets.List(ctx)
	dietesting.NoError(t, err)
	if len(list.Items) != 1 {
		t.Errorf("%d items", len(list.Items))
	}
}

// The default composite scheme has the kinds of the die packages imported,
// so a fake of it needs nothing registered.
func TestDefaultScheme(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](fake.New(schemes.Default()))
	_, err := pods.Apply(ctx, ac(pod(t, "web")), client.FieldOwner("a"))
	dietesting.NoError(t, err)
	list, err := pods.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	if len(list.Items) != 1 || list.Items[0].GetName() != "web" {
		t.Errorf("items %v", list.Items)
	}
}
