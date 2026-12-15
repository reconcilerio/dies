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

package crclient_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/watch"
	appsv1ac "k8s.io/client-go/applyconfigurations/apps/v1"
	"reconciler.io/runtime/duck"
	"sigs.k8s.io/controller-runtime/pkg/client"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	// registered for the default scheme, for the bodies of subresources
	_ "reconciler.io/dies/apis/v2/authentication/v1"
	_ "reconciler.io/dies/apis/v2/autoscaling/v1"
	_ "reconciler.io/dies/apis/v2/policy/v1"
	diefake "reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/examples/clients/crclient"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var key = client.ObjectKey{Namespace: "default", Name: "web"}

func deployment(t *testing.T, fns ...func(*dieappsv1.DeploymentDieMut) error) *dieappsv1.DeploymentDie {
	t.Helper()
	out, err := dieappsv1.DeploymentBlank.DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		if err := errors.Join(
			d.Metadata().Namespace().Set("default"),
			d.Metadata().Name().Set("web"),
			d.Spec().Replicas().Set(2),
			// a valid deployment, as the fake validates it
			d.Spec().Selector().MatchLabels().Set("app", "web"),
			d.Spec().Template().Metadata().Labels().Set("app", "web"),
			d.Spec().Template().Spec().Containers().At("app").Image().Set("app:1"),
		); err != nil {
			return err
		}
		for _, fn := range fns {
			if err := fn(d); err != nil {
				return err
			}
		}
		return nil
	})
	dietesting.NoError(t, err)
	return out
}

func newClient(t *testing.T, objs ...client.Object) client.WithWatch {
	t.Helper()
	var seeds []diefake.Option
	for _, o := range objs {
		seeds = append(seeds, diefake.WithObjects(o))
	}
	return crclient.New(diefake.New(schemes.Default(), seeds...))
}

// The adapted client reads into, and writes from, objects of any type the
// dies client has, but an immutable die, which can't be written to.
func TestObjects(t *testing.T) {
	ctx := context.Background()
	c := newClient(t, deployment(t))

	var typed appsv1.Deployment
	dietesting.NoError(t, c.Get(ctx, key, &typed))
	if *typed.Spec.Replicas != 2 || typed.ResourceVersion == "" {
		t.Errorf("typed %+v", typed.Spec)
	}

	mut := dieappsv1.DeploymentBlank.DieMutable()
	dietesting.NoError(t, c.Get(ctx, key, mut))
	dietesting.NoError(t, mut.Spec().Replicas().Set(3))
	dietesting.NoError(t, c.Update(ctx, mut))
	// the die written to has the server's state, without the intent sent
	if mut.Spec().Replicas().Get() != 3 || die.Intent(mut) != "" || mut.GetResourceVersion() == typed.ResourceVersion {
		t.Errorf("updated %s, intent %s", die.MustReleaseJSON(mut), die.Intent(mut))
	}

	u := &unstructured.Unstructured{}
	u.SetAPIVersion("apps/v1")
	u.SetKind("Deployment")
	dietesting.NoError(t, c.Get(ctx, key, u))
	if r, _, _ := unstructured.NestedInt64(u.Object, "spec", "replicas"); r != 3 {
		t.Errorf("unstructured replicas %d", r)
	}

	if err := c.Get(ctx, key, dieappsv1.DeploymentBlank); !errors.Is(err, die.ErrImmutable) {
		t.Errorf("into an immutable die: %v", err)
	}

	// a patch of a die's intent, of the status subresource
	stamped, err := mut.DieImmutable().DieStamp(func(d *dieappsv1.DeploymentDieMut) error {
		return errors.Join(
			d.Status().ObservedGeneration().Set(5),
			d.Spec().Replicas().Set(9),
		)
	})
	dietesting.NoError(t, err)
	status := stamped.DieMutable()
	dietesting.NoError(t, c.Status().Patch(ctx, status, crclient.Intent()))
	if status.Status().ObservedGeneration().Get() != 5 || status.Spec().Replicas().Get() != 3 {
		t.Errorf("status patch: observedGeneration %d, replicas %d", status.Status().ObservedGeneration().Get(), status.Spec().Replicas().Get())
	}

	// subresources of other types, as controller-runtime's are used: a
	// deployment's scale, into and from a Scale
	var scale autoscalingv1.Scale
	dietesting.NoError(t, c.SubResource("scale").Get(ctx, mut, &scale))
	if scale.Spec.Replicas != 3 || scale.Status.Selector != "app=web" {
		t.Errorf("scale %+v", scale)
	}
	scale.Spec.Replicas = 4
	dietesting.NoError(t, c.SubResource("scale").Update(ctx, mut, client.WithSubResourceBody(&scale)))
	dietesting.NoError(t, c.Get(ctx, key, mut))
	if scale.Spec.Replicas != 4 || mut.Spec().Replicas().Get() != 4 {
		t.Errorf("scaled %d, deployment %d", scale.Spec.Replicas, mut.Spec().Replicas().Get())
	}
	// a service account's token, and a pod's eviction, whose Status isn't
	// decoded into the Eviction
	sa := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "robot"}}
	dietesting.NoError(t, c.Create(ctx, sa))
	var tr authenticationv1.TokenRequest
	dietesting.NoError(t, c.SubResource("token").Create(ctx, sa, &tr))
	if tr.Status.Token == "" {
		t.Errorf("token request %+v", tr)
	}
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "evicted"}}
	dietesting.NoError(t, c.Create(ctx, p))
	dietesting.NoError(t, c.SubResource("eviction").Create(ctx, p, &policyv1.Eviction{}))
	if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); !apierrors.IsNotFound(err) {
		t.Errorf("the evicted pod: %v", err)
	}

	ns, err := c.IsObjectNamespaced(mut)
	if err != nil || !ns {
		t.Errorf("namespaced %v, %v", ns, err)
	}
	if gvk, err := c.GroupVersionKindFor(dieappsv1.DeploymentBlank); err != nil || gvk.Kind != "Deployment" {
		t.Errorf("kind %s, %v", gvk, err)
	}
}

// The adapted client lists into a list of any type the dies client has:
// lists of dies, immutable ones too, Go types' lists and unstructured lists.
func TestLists(t *testing.T) {
	ctx := context.Background()
	c := newClient(t, deployment(t))
	for name, list := range map[string]client.ObjectList{
		"mutable dies":   &dieappsv1.DeploymentListDieMut{},
		"immutable dies": &dieappsv1.DeploymentListDie{},
		"the Go type":    &appsv1.DeploymentList{},
		"unstructured": func() client.ObjectList {
			ul := &unstructured.UnstructuredList{}
			ul.SetAPIVersion("apps/v1")
			ul.SetKind("DeploymentList")
			return ul
		}(),
	} {
		if err := c.List(ctx, list, client.InNamespace("default")); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if list.GetResourceVersion() == "" {
			t.Errorf("%s: no resource version", name)
		}
	}
	var immutable dieappsv1.DeploymentListDie
	dietesting.NoError(t, c.List(ctx, &immutable))
	if len(immutable.Items) != 1 || immutable.Items[0].Spec().Replicas().Get() != 2 {
		t.Errorf("items %v", immutable.Items)
	}

	// reconciler.io/runtime's duck client lists through it
	var ducks dieappsv1.DeploymentListDieMut
	dietesting.NoError(t, duck.NewDuckAwareAPIReaderWrapper(c, c).List(ctx, &ducks, client.InNamespace("default")))
	if len(ducks.Items) != 1 {
		t.Errorf("duck items %v", ducks.Items)
	}
}

func TestWatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := newClient(t)
	w, err := c.Watch(ctx, &dieappsv1.DeploymentListDie{}, client.InNamespace("default"))
	dietesting.NoError(t, err)
	defer w.Stop()
	dietesting.NoError(t, c.Create(ctx, deployment(t).DieMutable()))
	select {
	case e := <-w.ResultChan():
		d, ok := e.Object.(*dieappsv1.DeploymentDie)
		if e.Type != watch.Added || !ok || d.GetName() != "web" {
			t.Errorf("event %s %T", e.Type, e.Object)
		}
	case <-ctx.Done():
		t.Fatal("no event")
	}
}

// An apply decodes the object applied into the apply configuration, as
// controller-runtime's does: a die's then has it as a die.
func TestApply(t *testing.T) {
	ctx := context.Background()
	c := newClient(t)

	ac := deployment(t).DieMustReleaseApplyConfiguration()
	dietesting.NoError(t, c.Apply(ctx, ac, client.FieldOwner("a")))
	applied := ac.MustApplied()
	_ = (*dieappsv1.DeploymentDie)(applied) // of the type it is
	if applied.GetResourceVersion() == "" || applied.Spec().Replicas().Get() != 2 {
		t.Errorf("applied %s", ac.Result())
	}

	// client-go's is filled in
	cg := appsv1ac.Deployment("web", "default").WithLabels(map[string]string{"team": "a"})
	dietesting.NoError(t, c.Apply(ctx, cg, client.FieldOwner("b")))
	if cg.ResourceVersion == nil || cg.Spec == nil || *cg.Spec.Replicas != 2 {
		t.Errorf("client-go's %+v", cg)
	}

	// and of the status subresource, with a scoped die
	st := deployment(t, func(d *dieappsv1.DeploymentDieMut) error {
		return d.Status().ObservedGeneration().Set(4)
	}).DieMustReleaseApplyConfiguration(die.Subresource("status"))
	dietesting.NoError(t, c.Status().Apply(ctx, st, client.FieldOwner("c")))
	if got := st.MustApplied().Status().ObservedGeneration().Get(); got != 4 {
		t.Errorf("observedGeneration %d", got)
	}
}
