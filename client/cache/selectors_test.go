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

package cache

import (
	"testing"

	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
)

func TestUnionLabels(t *testing.T) {
	for _, tc := range []struct {
		sels []string
		want string
	}{
		{[]string{"app=a", "app=b"}, "app in (a,b)"},
		{[]string{"app=a,tier=web", "app in (b,c)"}, "app in (a,b,c)"},
		{[]string{"app=a", "tier=web"}, ""},
		{[]string{"app=a", "app"}, "app"},
		{[]string{"!app", "!app,tier"}, "!app"},
		{[]string{"app notin (a,b)", "app!=b"}, "app notin (b)"},
		{[]string{"app=a", ""}, ""},
	} {
		var sels []labels.Selector
		for _, s := range tc.sels {
			sel, err := labels.Parse(s)
			if err != nil {
				t.Fatal(err)
			}
			sels = append(sels, sel)
		}
		got := unionLabels(sels)
		if got.String() != tc.want {
			t.Errorf("%q: %q, want %q", tc.sels, got, tc.want)
		}
		// each selector implies the union
		for _, sel := range sels {
			if !impliesLabels(sel, got) {
				t.Errorf("%q doesn't imply %q", sel, got)
			}
		}
	}
}

func TestImpliesLabels(t *testing.T) {
	for _, tc := range []struct {
		read, source string
		want         bool
	}{
		{"app=a", "app in (a,b)", true},
		{"app in (a,c)", "app in (a,b)", false},
		{"app=a", "app", true},
		{"", "app", false},
		{"app=a,tier=web", "tier", true},
		{"app=a", "app!=b", true},
		{"app notin (a,b)", "app!=a", true},
		{"!app", "app notin (a)", true},
		{"app", "app!=a", false},
		{"anything", "", true},
	} {
		r, _ := labels.Parse(tc.read)
		s, _ := labels.Parse(tc.source)
		if got := impliesLabels(r, s); got != tc.want {
			t.Errorf("%q implies %q: %v, want %v", tc.read, tc.source, got, tc.want)
		}
	}
}

func TestFields(t *testing.T) {
	sel := func(s string) fields.Selector {
		f, err := fields.ParseSelector(s)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if got := unionFields([]fields.Selector{sel("spec.nodeName=a,status.phase=Running"), sel("status.phase=Running")}); got.String() != "status.phase=Running" {
		t.Errorf("union %q", got)
	}
	if got := unionFields([]fields.Selector{sel("spec.nodeName=a"), sel("spec.nodeName=b")}); !got.Empty() {
		t.Errorf("union %q", got)
	}
	for _, tc := range []struct {
		read, source string
		want         bool
	}{
		{"spec.nodeName=a,status.phase=Running", "status.phase=Running", true},
		{"spec.nodeName=a", "spec.nodeName!=b", true},
		{"spec.nodeName=a", "spec.nodeName!=a", false},
		{"", "spec.nodeName=a", false},
	} {
		if got := impliesFields(sel(tc.read), sel(tc.source)); got != tc.want {
			t.Errorf("%q implies %q: %v", tc.read, tc.source, got)
		}
	}
}
