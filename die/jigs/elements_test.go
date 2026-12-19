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

package jigs_test

import (
	"reflect"
	"testing"

	"reconciler.io/dies/v2/die/jigs"
)

type legacy struct{ Name, Value, Kept string }
type modern struct{ Name, Value string }

var element = jigs.Transform[legacy, modern]{
	To:   func(s legacy) modern { return modern{s.Name, s.Value} },
	From: func(v modern, s legacy) legacy { return legacy{v.Name, v.Value, s.Kept} },
}

var elements = jigs.Elements(element,
	func(s legacy) string { return s.Name },
	func(v modern) string { return v.Name },
)

func TestElements(t *testing.T) {
	if elements.To(nil) != nil || elements.From(nil, []legacy{{Name: "a"}}) != nil {
		t.Error("a nil list isn't nil")
	}
	src := []legacy{{"a", "1", "ka"}, {"b", "2", "kb"}}
	if got := elements.To(src); !reflect.DeepEqual(got, []modern{{"a", "1"}, {"b", "2"}}) {
		t.Errorf("To %v", got)
	}
	// reordered, changed, and a new key: each written over its own
	got := elements.From([]modern{{"b", "3"}, {"c", "4"}, {"a", "1"}}, src)
	want := []legacy{{"b", "3", "kb"}, {"c", "4", ""}, {"a", "1", "ka"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("From %v, want %v", got, want)
	}
	if err := jigs.CheckTransform(elements, [][]legacy{src, nil}, [][]modern{{{"z", "9"}}}); err != nil {
		t.Error(err)
	}
}
