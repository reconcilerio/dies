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

package dynamic_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	metadatafake "k8s.io/client-go/metadata/fake"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"
)

var podGVK = schema.GroupVersionKind{Version: "v1", Kind: "Pod"}

func newClient(t *testing.T, objs ...runtime.Object) client.Client {
	t.Helper()
	cs := schemes.NewComposite()
	dietesting.NoError(t, schemes.NewBuilder(diecorev1.SchemeBuilder.Add).AddToComposite(cs))
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(podGVK, meta.RESTScopeNamespace)
	dyn := dynamicfake.NewSimpleDynamicClient(cs.Scheme(schemes.Types), objs...)
	return dynamic.New(dyn, mapper, cs)
}

func existing() *corev1.Pod {
	return &corev1.Pod{
		APIVersion: "v1",
		Kind:       "Pod",
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web", Labels: map[string]string{"app": "web"}},
		Spec:       corev1.PodSpec{NodeName: "node-1"},
	}
}

// ref is the identity of the existing pod, as an immutable die.
var ref = func() *diecorev1.PodDie {
	d, err := diecorev1.PodBlank.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("web"),
		)
	})
	if err != nil {
		panic(err)
	}
	return d
}()

// The untyped client is of unstructured objects, of the kind a call gives.
func TestUntyped(t *testing.T) {
	ctx := context.Background()
	c := newClient(t, existing())
	key := client.ObjectKey{Namespace: "default", Name: "web"}

	if _, err := c.Get(ctx, key); err == nil {
		t.Error("got an object of no kind")
	}
	got, err := c.Get(ctx, key, client.OfKind(podGVK))
	dietesting.NoError(t, err)
	if got.GetLabels()["app"] != "web" || got.GroupVersionKind() != podGVK {
		t.Errorf("got %s %v", got.GroupVersionKind(), got.GetLabels())
	}
}

// Typed clients of each representation return their own type.
func TestTypedPreservesType(t *testing.T) {
	ctx := context.Background()
	c := newClient(t, existing())
	key := client.ObjectKey{Namespace: "default", Name: "web"}

	for name, get := range map[string]func() (client.Object, error){
		"Go type":     func() (client.Object, error) { return client.For[*corev1.Pod](c).Get(ctx, key) },
		"die":         func() (client.Object, error) { return client.For[*diecorev1.PodDie](c).Get(ctx, key) },
		"mutable die": func() (client.Object, error) { return client.For[*diecorev1.PodDieMut](c).Get(ctx, key) },
		"unstructured": func() (client.Object, error) {
			return client.ForKind[*unstructured.Unstructured](c, podGVK).Get(ctx, key)
		},
	} {
		got, err := get()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.GetLabels()["app"] != "web" {
			t.Errorf("%s: %s labels %v", name, typeName(got), got.GetLabels())
		}
	}
}

// A typed client takes and returns one type, and retypes to another.
func TestTypedDies(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](newClient(t, existing()))

	pod, err := pods.Get(ctx, client.KeyOf(ref))
	dietesting.NoError(t, err)
	if got := pod.Spec().NodeName().Get(); got != "node-1" {
		t.Errorf("nodeName %q", got)
	}
	// the returned die is fed, so it has no intent
	if intent := die.Intent(pod); intent != "" {
		t.Errorf("intent of a returned die: %s", intent)
	}

	// write to the immutable die, and send only what was written
	pod, err = pod.DieStamp(func(m *diecorev1.PodDieMut) error {
		return m.Metadata().Labels().Set("tier", "frontend")
	})
	dietesting.NoError(t, err)
	pod, err = pods.Patch(ctx, client.KeyOf(pod), client.Intent(pod))
	dietesting.NoError(t, err)
	if got := pod.Metadata().Labels().At("tier"); got != "frontend" {
		t.Errorf("tier label %q", got)
	}

	// a typed client lists its own type: a list of immutable dies is the
	// kind's list of them
	var list *diecorev1.PodListDie
	list, err = pods.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	if n := len(list.Items); n != 1 {
		t.Fatalf("%d items", n)
	}
	if got := list.Items[0].Metadata().Labels().At("tier"); got != "frontend" {
		t.Errorf("item's tier label %q", got)
	}
	if list.Kind != "PodList" || list.APIVersion != "v1" {
		t.Errorf("list kind %s %s", list.APIVersion, list.Kind)
	}

	// retype for the Go type, from the typed client
	goPods := client.For[*corev1.Pod](pods)
	gp, err := goPods.Get(ctx, client.KeyOf(ref))
	dietesting.NoError(t, err)
	if gp.Labels["tier"] != "frontend" {
		t.Errorf("labels %v", gp.Labels)
	}
	gl, err := goPods.List(ctx)
	dietesting.NoError(t, err)
	if len(gl.Items) != 1 || gl.Items[0].Labels["tier"] != "frontend" {
		t.Errorf("items %v", gl.Items)
	}

	// and for the mutable die
	muts := client.For[*diecorev1.PodDieMut](goPods)
	m, err := muts.Get(ctx, client.KeyOf(ref))
	dietesting.NoError(t, err)
	dietesting.NoError(t, m.Spec().NodeName().Set("node-2"))
	m, err = muts.Update(ctx, m)
	dietesting.NoError(t, err)
	if got := m.Spec().NodeName().Get(); got != "node-2" {
		t.Errorf("nodeName %q", got)
	}
}

func TestCreateDelete(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](newClient(t))

	in, err := ref.DieStamp(func(m *diecorev1.PodDieMut) error { return m.Spec().NodeName().Set("node-3") })
	dietesting.NoError(t, err)
	out, err := pods.Create(ctx, in)
	dietesting.NoError(t, err)
	if out == in {
		t.Error("returned the die given")
	}
	if got := out.Spec().NodeName().Get(); got != "node-3" {
		t.Errorf("nodeName %q", got)
	}
	dietesting.NoError(t, pods.Delete(ctx, client.KeyOf(out)))
	if _, err := pods.Get(ctx, client.KeyOf(ref)); err == nil {
		t.Error("got a deleted pod")
	}
}

func TestStatusSubResource(t *testing.T) {
	ctx := context.Background()
	pods := client.For[*diecorev1.PodDie](newClient(t, existing()))

	pod, err := pods.Get(ctx, client.KeyOf(ref))
	dietesting.NoError(t, err)
	pod, err = pod.DieStamp(func(m *diecorev1.PodDieMut) error {
		return errors.Join(
			m.Status().Phase().Set(corev1.PodRunning),
			m.Spec().NodeName().Set("ignored"), // not of the status subresource
		)
	})
	dietesting.NoError(t, err)
	data, err := client.Intent(pod).Data()
	dietesting.NoError(t, err)
	if string(data) != `{"spec":{"nodeName":"ignored"}}` {
		t.Errorf("main resource intent %s", data)
	}
	pod, err = pods.SubResource("status").Patch(ctx, client.KeyOf(pod), client.Intent(pod))
	dietesting.NoError(t, err)
	if got := pod.Status().Phase().Get(); got != corev1.PodRunning {
		t.Errorf("phase %q", got)
	}
	if got := pod.Spec().NodeName().Get(); got != "node-1" {
		t.Errorf("status patch sent nodeName: %q", got)
	}
}

func TestWatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pods := client.For[*diecorev1.PodDie](newClient(t))

	w, err := pods.Watch(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	defer w.Stop()

	_, err = pods.Create(ctx, ref)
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

func TestApplyRequiresFieldOwner(t *testing.T) {
	pods := client.For[*diecorev1.PodDie](newClient(t, existing()))
	if _, err := pods.Apply(context.Background(), die.MustReleaseApplyConfiguration(ref)); err == nil {
		t.Error("applied without a field owner")
	}
}

func typeName(o any) string { return fmt.Sprintf("%T", o) }

// A read of metadata only is of the metadata client, if the client has
// one, or else of the whole object, of which it returns the metadata.
func TestMetadataOnly(t *testing.T) {
	ctx := context.Background()
	key := client.ObjectKey{Namespace: "default", Name: "web"}
	cs := schemes.NewComposite()
	dietesting.NoError(t, schemes.NewBuilder(diecorev1.SchemeBuilder.Add).AddToComposite(cs))
	mapper := meta.NewDefaultRESTMapper(nil)
	mapper.Add(podGVK, meta.RESTScopeNamespace)
	dyn := dynamicfake.NewSimpleDynamicClient(cs.Scheme(schemes.Types), existing())

	mdScheme := metadatafake.NewTestScheme()
	mdScheme.AddKnownTypeWithName(podGVK, &metav1.PartialObjectMetadata{})
	mdScheme.AddKnownTypeWithName(podGVK.GroupVersion().WithKind("PodList"), &metav1.PartialObjectMetadataList{})
	md := metadatafake.NewSimpleMetadataClient(mdScheme, &metav1.PartialObjectMetadata{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web", Labels: map[string]string{"from": "metadata"}},
	})

	for name, c := range map[string]client.Client{
		"metadata client": dynamic.New(dyn, mapper, cs, dynamic.WithMetadata(md)),
		"stripped":        dynamic.New(dyn, mapper, cs),
	} {
		metas := client.ForKind[*metav1.PartialObjectMetadata](c, podGVK)
		m, err := metas.Get(ctx, key)
		dietesting.NoError(t, err)
		if m.Name != "web" || m.Kind != "Pod" || m.APIVersion != "v1" {
			t.Errorf("%s: got %+v", name, m)
		}
		l, err := metas.List(ctx, client.InNamespace("default"))
		dietesting.NoError(t, err)
		if len(l.Items) != 1 || l.Items[0].Name != "web" {
			t.Errorf("%s: listed %+v", name, l.Items)
		}
		u, err := c.Get(ctx, key, client.OfKind(podGVK), client.MetadataOnly)
		dietesting.NoError(t, err)
		if _, ok := u.Object["spec"]; ok || u.GetKind() != "Pod" {
			t.Errorf("%s: metadata %v", name, u.Object)
		}
		// from the metadata client, or the whole object
		want := map[string]string{"metadata client": "metadata", "stripped": ""}[name]
		if got := u.GetLabels()["from"]; got != want {
			t.Errorf("%s: labels %v", name, u.GetLabels())
		}
	}
}
