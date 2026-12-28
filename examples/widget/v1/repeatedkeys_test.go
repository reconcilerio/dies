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
	"testing"

	widgetv1 "reconciler.io/dies/examples/widget/v1"
	"reconciler.io/dies/v2/die"
)

// TestRepeatedPorts defaults and validates every element of a list map that
// repeats a key, as the API server does, each at its own index.
func TestRepeatedPorts(t *testing.T) {
	load := func(ports string) *widgetv1.WidgetDieMut {
		d := widgetv1.WidgetDieBlank.DieMutable()
		if err := die.FeedJSON(d, []byte(`{"apiVersion":"example.dev/v1","kind":"Widget","metadata":{"name":"w"},"spec":{"ports":`+ports+`}}`)); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := load(`[{"name":"a","future":1},{"name":"b"},{"name":"a","port":8080,"future":2}]`)
	if err := die.Default(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	got := die.AtomicListOf(d.DieImmutable().Spec().Ports()).Get()
	if len(got) != 3 || got[0].Port != 80 || got[1].Port != 80 || got[2].Port != 8080 {
		t.Errorf("defaulted %v", got)
	}
	errs, err := die.ValidateCreate(context.Background(), load(`[{"name":"a","port":22},{"name":"b","port":1},{"name":"a","port":70000}]`).DieImmutable())
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 4 || errs[1].Field != "spec.ports[0].port" || errs[2].Field != "spec.ports[2].port" {
		t.Errorf("errors %v", errs)
	}
}
