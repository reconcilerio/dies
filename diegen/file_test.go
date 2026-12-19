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

package main

import "testing"

// An import's alias is an identifier, whatever the directory its package is
// in is named.
func TestIdentifier(t *testing.T) {
	for alias, want := range map[string]string{
		"widgets":     "widgets",
		"16-owntypes": "pkg16owntypes",
		"go-yaml":     "goyaml",
		"v1.2":        "v12",
		"type":        "type_",
		"-":           "pkg",
	} {
		if got := identifier(alias); got != want {
			t.Errorf("identifier(%q) = %q, want %q", alias, got, want)
		}
	}
}
