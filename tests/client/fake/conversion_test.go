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
	"testing"

	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/conversion/webhook"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/examples/sprocket"
	sprocketv1 "reconciler.io/dies/examples/sprocket/v1"
	sprocketv2 "reconciler.io/dies/examples/sprocket/v2"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// sprockets returns clients of a sprocket's versions, held once, of v2, and
// converted by the dies' conversion, with v2 the hub.
func sprockets(t *testing.T) (client.TypedClient[*sprocketv1.SprocketDie], client.TypedClient[*sprocketv2.SprocketDie], *fake.Client) {
	t.Helper()
	cs := scheme(t)
	dietesting.NoError(t, sprocket.SchemeBuilder.AddToComposite(cs))
	c := fake.New(cs, fake.WithConversion(sprocketv2.SchemeGroupVersion.WithKind("Sprocket"), sprocket.Conversion))
	return client.For[*sprocketv1.SprocketDie](c), client.For[*sprocketv2.SprocketDie](c), c
}

func sprocketV1(t *testing.T, fns ...func(*sprocketv1.SprocketDieMut) error) *sprocketv1.SprocketDie {
	d, err := sprocketv1.SprocketBlank.DieStamp(func(m *sprocketv1.SprocketDieMut) error {
		if err := errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("cog"),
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

// An object of a kind given a conversion is held once, of its storage
// version, and served of each version, converted.
func TestConversion(t *testing.T) {
	ctx := context.Background()
	v1s, v2s, _ := sprockets(t)

	created, err := v1s.Create(ctx, sprocketV1(t, func(m *sprocketv1.SprocketDieMut) error {
		return errors.Join(
			m.Spec().Size().Set(12),
			m.Spec().Image().Set("cog:1"),
			m.Spec().Lubricant().Set("oil"),
		)
	}))
	dietesting.NoError(t, err)
	if created.Spec().Size().Get() != 12 || created.Spec().Lubricant().Get() != "oil" {
		t.Errorf("created %v", created)
	}

	// read as v2, converted; v1's lubricant is stashed, not lost
	v2, err := v2s.Get(ctx, client.KeyOf(created))
	dietesting.NoError(t, err)
	if v2.Spec().Teeth().Get() != 12 || v2.Spec().Image().Repository().Get() != "cog" || v2.Spec().Image().Tag().Get() != "1" {
		t.Errorf("as v2 %v", v2)
	}
	if v2.Metadata().ResourceVersion().Get() != created.Metadata().ResourceVersion().Get() {
		t.Error("the versions read differ")
	}

	// written as v2, read as v1, which keeps its lubricant
	stamped, err := v2.DieStamp(func(m *sprocketv2.SprocketDieMut) error {
		return errors.Join(
			m.Spec().Teeth().Set(16),
			m.Spec().Paused().Set(true),
		)
	})
	dietesting.NoError(t, err)
	updated, err := v2s.Update(ctx, stamped)
	dietesting.NoError(t, err)
	v1, err := v1s.Get(ctx, client.KeyOf(created))
	dietesting.NoError(t, err)
	if v1.Spec().Size().Get() != 16 || v1.Spec().Lubricant().Get() != "oil" {
		t.Errorf("as v1 %v", v1)
	}

	// a patch is of the version requested
	patched, err := v1s.Patch(ctx, client.KeyOf(v1), client.RawPatch(types.MergePatchType, []byte(`{"spec":{"size":20}}`)))
	dietesting.NoError(t, err)
	if patched.Spec().Size().Get() != 20 {
		t.Errorf("patched %v", patched)
	}
	if v2, err = v2s.Get(ctx, client.KeyOf(created)); err != nil || v2.Spec().Teeth().Get() != 20 || !v2.Spec().Paused().Get() {
		t.Errorf("patched as v2 %v: %v", v2, err)
	}

	// lists are of the version requested, one object of each
	l1, err := v1s.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	l2, err := v2s.List(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	if len(l1.Items) != 1 || len(l2.Items) != 1 || l1.Items[0].Spec().Size().Get() != 20 {
		t.Errorf("lists %v %v", l1, l2)
	}
	_ = updated

	// a delete of either version deletes the one object
	dietesting.NoError(t, v1s.Delete(ctx, client.KeyOf(created)))
	if _, err := v2s.Get(ctx, client.KeyOf(created)); err == nil {
		t.Error("deleted as v1, found as v2")
	}
}

// Managers apply of different versions, and their fields merge, as the
// field manager converts them between versions.
func TestConversionApply(t *testing.T) {
	ctx := context.Background()
	v1s, v2s, _ := sprockets(t)

	_, err := v1s.Apply(ctx, ac(sprocketV1(t, func(m *sprocketv1.SprocketDieMut) error {
		return m.Spec().Size().Set(12)
	})), client.FieldOwner("a"))
	dietesting.NoError(t, err)
	stamped, err := sprocketv2.SprocketBlank.DieStamp(func(m *sprocketv2.SprocketDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("cog"),
			m.Spec().Paused().Set(true),
		)
	})
	dietesting.NoError(t, err)
	_, err = v2s.Apply(ctx, ac(stamped), client.FieldOwner("b"))
	dietesting.NoError(t, err)
	got, err := v2s.Get(ctx, client.ObjectKey{Namespace: "default", Name: "cog"})
	dietesting.NoError(t, err)
	if got.Spec().Teeth().Get() != 12 || !got.Spec().Paused().Get() {
		t.Errorf("merged %v", got)
	}
	// a's field, of v1's size, is v2's teeth: b taking it conflicts
	stamped2, err := sprocketv2.SprocketBlank.DieStamp(func(m *sprocketv2.SprocketDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("cog"),
			m.Spec().Paused().Set(true),
			m.Spec().Teeth().Set(9),
		)
	})
	dietesting.NoError(t, err)
	_, err = v2s.Apply(ctx, ac(stamped2), client.FieldOwner("b"))
	if err == nil {
		t.Error("taking a v1 manager's field as v2 didn't conflict")
	}
}

// A watch of a version sees the objects written of any, converted.
func TestConversionWatch(t *testing.T) {
	ctx := context.Background()
	v1s, v2s, _ := sprockets(t)
	w, err := v2s.Watch(ctx, client.InNamespace("default"))
	dietesting.NoError(t, err)
	defer w.Stop()
	_, err = v1s.Create(ctx, sprocketV1(t, func(m *sprocketv1.SprocketDieMut) error {
		return m.Spec().Size().Set(12)
	}))
	dietesting.NoError(t, err)
	e := <-w.ResultChan()
	if e.Type != watch.Added || e.Object.Spec().Teeth().Get() != 12 {
		t.Errorf("event %v %v", e.Type, e.Object)
	}
}

// A conversion webhook's handler converts, as it would for the API server:
// here the dies' conversion's.
func TestWebhookConverter(t *testing.T) {
	ctx := context.Background()
	cs := scheme(t)
	dietesting.NoError(t, sprocket.SchemeBuilder.AddToComposite(cs))
	c := fake.New(cs, fake.WithConversion(sprocketv2.SchemeGroupVersion.WithKind("Sprocket"), fake.WebhookConverter(webhook.Handler(sprocket.Conversion))))
	_, err := client.For[*sprocketv1.SprocketDie](c).Create(ctx, sprocketV1(t, func(m *sprocketv1.SprocketDieMut) error {
		return m.Spec().Size().Set(12)
	}))
	dietesting.NoError(t, err)
	got, err := client.For[*sprocketv2.SprocketDie](c).Get(ctx, client.ObjectKey{Namespace: "default", Name: "cog"})
	dietesting.NoError(t, err)
	if got.Spec().Teeth().Get() != 12 {
		t.Errorf("as v2 %v", got)
	}
}
