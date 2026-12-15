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

package typed_test

import (
	"context"
	"errors"
	"testing"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/schemes"
	dietesting "reconciler.io/dies/v2/die/testing"

	"reconciler.io/dies/tutorials/internal/check"
	typed "reconciler.io/dies/tutorials/lessons/13-client"
)

func TestClient(t *testing.T) {
	ctx := context.Background()
	palette, err := diecorev1.ConfigMapBlank.DieStamp(func(m *diecorev1.ConfigMapDieMut) error {
		return errors.Join(
			m.Metadata().Namespace().Set("default"),
			m.Metadata().Name().Set("palette"),
			m.Data().Set("color", "blue"),
			m.Data().Set("shade", "dark"),
		)
	})
	dietesting.
		// a fake API server, in memory, holding the palette
		NoError(t, err)

	server := func() *fake.Client { return fake.New(schemes.Default(), fake.WithObjects(palette)) }
	cms := func() client.TypedClient[*diecorev1.ConfigMapDie] {
		return client.For[*diecorev1.ConfigMapDie](server())
	}
	// a client of the fake server whose requests of the verbs fail
	failing := func(verbs ...string) client.TypedClient[*diecorev1.ConfigMapDie] {
		return client.For[*diecorev1.ConfigMapDie](check.FailingClient(server(), check.Verb(verbs...)))
	}

	t.Run("task 1: a typed client", func(t *testing.T) {
		got := check.Call(t, func() client.TypedClient[*diecorev1.ConfigMapDie] { return typed.ConfigMaps(server()) })
		check.Todo(t, 1, got != nil)
		check.Equal(t, "The client ConfigMaps returns should be of ConfigMaps.", got.Kind().Kind, "ConfigMap",
			"client.For[*diecorev1.ConfigMapDie](c) makes a client of the kind the type is registered for.")
	})

	t.Run("task 2: getting an object", func(t *testing.T) {
		color, err := check.Call2(t, func() (string, error) { return typed.Color(ctx, cms(), "default", "palette") })
		check.NoError(t, "Color of the palette should succeed.", err)
		check.Todo(t, 2, color != "")
		check.Equal(t, "Color of the palette should return its color.", color, "blue")
		_, err = check.Call2(t, func() (string, error) { return typed.Color(ctx, cms(), "default", "missing") })
		check.True(t, "Color of a ConfigMap that doesn't exist should return the client's error.", err != nil,
			"return Get's error, rather than reading the zero die it returns with it.")

		_, err = check.Call2(t, func() (string, error) { return typed.Color(ctx, failing("get"), "default", "palette") })
		check.Propagated(t, "When Get fails, Color should return its error.", err,
			"return Get's error as it is.")
	})

	t.Run("task 3: an object that isn't there", func(t *testing.T) {
		color, err := check.Call2(t, func() (string, error) { return typed.ColorOr(ctx, cms(), "default", "missing", "gray") })
		check.NoError(t, "ColorOr of a ConfigMap that doesn't exist should succeed.", err,
			"apierrors.IsNotFound(err), of k8s.io/apimachinery/pkg/api/errors, reports whether the object isn't there.")
		check.Todo(t, 3, color != "")
		check.Equal(t, "ColorOr of a ConfigMap that doesn't exist should return the default.", color, "gray")
		color, err = check.Call2(t, func() (string, error) { return typed.ColorOr(ctx, cms(), "default", "palette", "gray") })
		check.NoError(t, "ColorOr of the palette should succeed.", err)
		check.Equal(t, "ColorOr of the palette should return its color.", color, "blue")

		_, err = check.Call2(t, func() (string, error) { return typed.ColorOr(ctx, failing("get"), "default", "palette", "gray") })
		check.Propagated(t, "When Get fails with an error other than not found, ColorOr should return it.", err,
			"return the default only when apierrors.IsNotFound(err): any other error, such as a lost connection, is the caller's to handle.")
	})

	t.Run("task 4: creating an object", func(t *testing.T) {
		c := server()
		cm, err := check.Call2(t, func() (*diecorev1.ConfigMapDie, error) {
			return typed.CreatePalette(ctx, client.For[*diecorev1.ConfigMapDie](c), "default", "sunset", "orange")
		})
		check.NoError(t, "CreatePalette should succeed.", err)
		check.Todo(t, 4, cm != nil)
		check.True(t, "The ConfigMap CreatePalette returns should be as the server has it, with a uid.", cm.Metadata().UID().Get() != "",
			"return what Create returns: the object as the server created it, with its uid and resource version.")
		stored, err := client.For[*diecorev1.ConfigMapDie](c).Get(ctx, client.ObjectKey{Namespace: "default", Name: "sunset"})
		check.NoError(t, "The server should have the ConfigMap \"sunset\".", err,
			"set the ConfigMap's namespace and name, and create it with the client's Create.")
		check.Equal(t, "The server's ConfigMap should be orange.", stored.Data().At("color"), "orange")

		_, err = check.Call2(t, func() (*diecorev1.ConfigMapDie, error) {
			return typed.CreatePalette(ctx, failing("create"), "default", "sunset", "orange")
		})
		check.Propagated(t, "When Create fails, CreatePalette should return its error.", err,
			"return what Create returns: the object, or its error.")
	})

	t.Run("task 5: patching with intent", func(t *testing.T) {
		c := server()
		cm, err := check.Call2(t, func() (*diecorev1.ConfigMapDie, error) {
			return typed.Recolor(ctx, client.For[*diecorev1.ConfigMapDie](c), "default", "palette", "green")
		})
		check.NoError(t, "Recolor should succeed.", err)
		check.Todo(t, 5, cm != nil)
		check.Equal(t, "The ConfigMap Recolor returns should be green.", cm.Data().At("color"), "green")
		check.Equal(t, "It should keep its shade.", cm.Data().At("shade"), "dark")
		check.Equal(t, "It should have no intent, as it's what the server returned.", die.Intent(cm), "",
			"return what Patch returns, not the stamp you sent.")
		patches := c.ActionsOf(diecorev1.SchemeGroupVersion.WithKind("ConfigMap"), "patch")
		check.Equal(t, "Recolor should send one patch.", len(patches), 1,
			"cms.Patch(ctx, client.KeyOf(update), client.Intent(update)) sends a merge patch of the update's intent: only the color.")

		_, err = check.Call2(t, func() (*diecorev1.ConfigMapDie, error) {
			return typed.Recolor(ctx, failing("get"), "default", "palette", "green")
		})
		check.Propagated(t, "When Get fails, Recolor should return its error.", err,
			"return Get's error, before stamping what it returned.")
		_, err = check.Call2(t, func() (*diecorev1.ConfigMapDie, error) {
			return typed.Recolor(ctx, failing("patch"), "default", "palette", "green")
		})
		check.Propagated(t, "When Patch fails, Recolor should return its error.", err,
			"return what Patch returns: the object, or its error.")
	})

	t.Run("task 6: ensuring a color", func(t *testing.T) {
		configMaps := diecorev1.SchemeGroupVersion.WithKind("ConfigMap")
		c := server()
		did, err := check.Call2(t, func() (string, error) { return typed.EnsureColor(ctx, c, "default", "palette", "green") })
		check.NoError(t, "EnsureColor of a blue palette should succeed.", err)
		check.Todo(t, 6, did != "")
		check.Equal(t, "EnsureColor of a blue palette should report it recolored it.", did, "recolored",
			"read the color with Color, of task 2, through ConfigMaps(c), of task 1, and when it differs, Recolor it, of task 5.")
		check.Equal(t, "EnsureColor should recolor it with one patch.", len(c.ActionsOf(configMaps, "patch")), 1)
		cm, _ := client.For[*diecorev1.ConfigMapDie](c).Get(ctx, client.ObjectKey{Namespace: "default", Name: "palette"})
		check.Equal(t, "The palette should be green.", cm.Data().At("color"), "green")

		c = server()
		did, err = check.Call2(t, func() (string, error) { return typed.EnsureColor(ctx, c, "default", "palette", "blue") })
		check.NoError(t, "EnsureColor of a palette that's blue already should succeed.", err)
		check.Equal(t, "EnsureColor of a palette that's blue already should report it unchanged.", did, "unchanged",
			"when the color is already the one it should be, there's nothing to send.")
		check.Equal(t, "EnsureColor of a palette that's blue already should send no patch.", len(c.ActionsOf(configMaps, "patch")), 0)

		c = server()
		did, err = check.Call2(t, func() (string, error) { return typed.EnsureColor(ctx, c, "default", "sky", "red") })
		check.NoError(t, "EnsureColor of a palette that isn't there should succeed.", err)
		check.Equal(t, "EnsureColor of a palette that isn't there should report it created it.", did, "created",
			"Color's error of a palette that isn't there is a not found error, as ColorOr, of task 3, tells: then CreatePalette, of task 4.")
		cm, err = client.For[*diecorev1.ConfigMapDie](c).Get(ctx, client.ObjectKey{Namespace: "default", Name: "sky"})
		if check.NoError(t, "The palette EnsureColor created should be on the server.", err) {
			check.Equal(t, "The palette EnsureColor created should be red.", cm.Data().At("color"), "red")
		}

		for _, verb := range []string{"get", "create", "patch"} {
			c := check.FailingClient(server(), check.Verb(verb))
			_, err = check.Call2(t, func() (string, error) { return typed.EnsureColor(ctx, c, "default", "palette", "green") })
			if verb == "create" {
				_, err = check.Call2(t, func() (string, error) { return typed.EnsureColor(ctx, c, "default", "sky", "red") })
			}
			check.Propagated(t, "When the client's "+verb+" fails, EnsureColor should return its error.", err,
				"return the error of each of your functions it calls; only a not found error from Color means to create the palette.")
		}
	})
}
