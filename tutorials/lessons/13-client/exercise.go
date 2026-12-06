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

package typed

import (
	"context"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/client/v2"
)

// ConfigMaps returns a client of ConfigMaps, as dies, of a client of any
// kind.
func ConfigMaps(c client.Client) client.TypedClient[*diecorev1.ConfigMapDie] {
	// TODO(1): make a typed client of *diecorev1.ConfigMapDie.
	return nil
}

// Color returns the color in a ConfigMap's data.
func Color(ctx context.Context, cms client.TypedClient[*diecorev1.ConfigMapDie], namespace, name string) (string, error) {
	// TODO(2): get the ConfigMap, and return its data's "color".
	return "", nil
}

// ColorOr returns the color in a ConfigMap's data, or def if there's no
// such ConfigMap.
func ColorOr(ctx context.Context, cms client.TypedClient[*diecorev1.ConfigMapDie], namespace, name, def string) (string, error) {
	// TODO(3): as Color, but return def when the ConfigMap isn't found.
	return "", nil
}

// CreatePalette creates a ConfigMap with a color, and returns it as the
// server has it.
func CreatePalette(ctx context.Context, cms client.TypedClient[*diecorev1.ConfigMapDie], namespace, name, color string) (*diecorev1.ConfigMapDie, error) {
	// TODO(4): create a ConfigMap from the blank.
	return nil, nil
}

// Recolor changes a ConfigMap's color, sending only that change, and
// returns it as the server has it.
func Recolor(ctx context.Context, cms client.TypedClient[*diecorev1.ConfigMapDie], namespace, name, color string) (*diecorev1.ConfigMapDie, error) {
	// TODO(5): get it, stamp the change, and patch it with the stamp's intent.
	return nil, nil
}

// EnsureColor makes sure a ConfigMap has a color, creating it or recoloring
// it as it must, and reports what it did: created, recolored or unchanged.
func EnsureColor(ctx context.Context, c client.Client, namespace, name, color string) (string, error) {
	// TODO(6): read the color, then create the ConfigMap, recolor it, or
	// leave it, with your functions above.
	return "", nil
}
