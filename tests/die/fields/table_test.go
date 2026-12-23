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

package fields_test

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die/fields"
)

// tabled is a type for field tables, which has no dies of its own.
type tabled struct {
	Name   string            `json:"name"`
	Args   []string          `json:"args"`
	Labels map[string]string `json:"labels"`
	Probe  *corev1.Probe     `json:"probe"`
}

func TestTableMatches(t *testing.T) {
	table := fields.Table{Of: (*tabled)(nil), Fields: []fields.Decl{
		{Wire: "name", Type: (*string)(nil)},
		{Wire: "args", Kind: fields.Items, Type: (*string)(nil)},
		{Wire: "labels", Kind: fields.Entries, Type: (*map[string]string)(nil)},
		{Wire: "probe", Kind: fields.Struct, Die: (*diecorev1.ProbeDie)(nil), DieMut: (*diecorev1.ProbeDieMut)(nil)},
	}}
	table.Build()
}

func TestTableMismatchPanics(t *testing.T) {
	for _, tc := range []struct {
		name string
		decl fields.Decl
		want string
	}{
		{"leaf type", fields.Decl{Wire: "name", Type: (*int)(nil)}, `field "name" of fields_test.tabled is string, not int`},
		{"list element", fields.Decl{Wire: "args", Kind: fields.Items, Type: (*int)(nil)}, "not a list of int"},
		{"not a list", fields.Decl{Wire: "name", Kind: fields.Items, Type: (*string)(nil)}, "not a list of string"},
		{"not a list map", fields.Decl{Wire: "args", Kind: fields.KeyedBy, Type: (*string)(nil)}, "not a list map"},
		{"map value", fields.Decl{Wire: "labels", Kind: fields.Entries, Type: (*map[string]int)(nil)}, "not a map of int"},
		{"struct", fields.Decl{Wire: "probe", Kind: fields.Struct, Die: (*diecorev1.PodDie)(nil), DieMut: (*diecorev1.PodDieMut)(nil)}, "is *v1.Probe, not v1.Pod"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				err, _ := recover().(error)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("got %v, want a panic with %q", err, tc.want)
				}
			}()
			table := fields.Table{Of: (*tabled)(nil), Fields: []fields.Decl{tc.decl}}
			table.Build()
		})
	}
}
