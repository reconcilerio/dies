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

package v1_test

import (
	"context"
	"strings"
	"testing"

	"reconciler.io/dies/client/v2/validation/cel"
	widgetv1 "reconciler.io/dies/examples/widget/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// port is a widget's port, of a name and number.
type port struct {
	name   string
	number int32
}

// widget returns a widget of a name and its ports, in order, so that each
// port's index is known, running an app container.
func widget(t *testing.T, name string, ports ...port) *widgetv1.WidgetDie {
	stamped := widgetv1.WidgetDieBlank.DieStamp(func(d *widgetv1.WidgetDieMut) {
		d.Metadata().Name().Set(name)
		d.Spec().Template().Spec().Containers().At("app").Image().Set("busybox")
		for _, p := range ports {
			d.Spec().Ports().At(p.name).Port().Set(p.number)
		}
	})
	return stamped

}

func messages(t *testing.T, errs []error) []string {
	t.Helper()
	var out []string
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

// The CEL rules of a type, of its fields and of the types within it are
// evaluated as the API server evaluates a CRD's, located from the root.
func TestCELRules(t *testing.T) {
	ctx := context.Background()
	errs, err := cel.ValidateCreate(ctx, widget(t, "web", port{"http", 80}))
	dietesting.NoError(t, err)
	if len(errs) != 0 {
		t.Errorf("a valid widget: %v", errs)
	}

	errs, err = cel.ValidateCreate(ctx, widget(t, "a-widget-with-a-long-name", port{"telnet", 23}, port{"admin", 8443}))
	dietesting.NoError(t, err)
	got := strings.Join(messages(t, errs.ToAggregate().Errors()), "\n")
	for _, want := range []string{
		// a root rule is the server's, at no path
		"<nil>: Invalid value: the name is at most 20 characters",
		"spec.ports: Invalid value: telnet is not exposed",
		"spec.ports[1]: Invalid value: the admin port is privileged",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}

	// a die within a widget is validated by its own rules, located from
	// the widget
	w := widget(t, "web", port{"admin", 8443})
	errs, err = cel.Rules(ctx, w.Spec().Ports().At("admin"), nil)
	dietesting.NoError(t, err)
	if len(errs) != 1 || errs[0].Field != "spec.ports[0]" {
		t.Errorf("a port: %v", errs)
	}

	// the CEL rules aren't die.ValidateCreate's
	errs, err = die.ValidateCreate(ctx, widget(t, "web", port{"telnet", 23}))
	dietesting.NoError(t, err)
	if len(errs) != 0 {
		t.Errorf("die.ValidateCreate: %v", errs)
	}
}

// A transition rule compares the value with the old one, in an update.
func TestCELTransitionRules(t *testing.T) {
	ctx := context.Background()
	old := widget(t, "web").DieStamp(func(d *widgetv1.WidgetDieMut) {
		d.Spec().Match().Note().Set("first")
	})
	changed := old.DieStamp(func(d *widgetv1.WidgetDieMut) {
		d.Spec().Match().Note().Set("second")
	})
	errs, err := cel.ValidateUpdate(ctx, changed, old)
	dietesting.NoError(t, err)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "the note may not change") {
		t.Errorf("a changed note: %v", errs)
	}
	errs, err = cel.ValidateUpdate(ctx, old, old)
	dietesting.NoError(t, err)
	if len(errs) != 0 {
		t.Errorf("an unchanged note: %v", errs)
	}
	// on a create, there's no old value, and a transition rule isn't
	// evaluated
	errs, err = cel.ValidateCreate(ctx, changed)
	dietesting.NoError(t, err)
	if len(errs) != 0 {
		t.Errorf("a create: %v", errs)
	}
}
