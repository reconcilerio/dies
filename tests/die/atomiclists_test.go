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

package die_test

import (
	"testing"

	dierbacv1 "reconciler.io/dies/apis/v2/rbac/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// TestAtomicListsKeepUnknownFields appends and reorders dies of an atomic
// list's items, whose fields the type doesn't have are kept.
func TestAtomicListsKeepUnknownFields(t *testing.T) {
	role := func() *dierbacv1.RoleDieMut {
		d := dierbacv1.RoleDieBlank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(d, []byte(`{"rules":[{"verbs":["get"],"future":1},{"verbs":["list"],"future":2}]}`)))
		return d
	}
	a, b := role(), role()
	a.Rules().Append(b.Rules().At(1))
	b.Rules().Set(b.Rules().At(1), b.Rules().At(0))
	for _, c := range []struct {
		name string
		d    *dierbacv1.RoleDieMut
		want string
	}{
		{"append", a, `{"rules":[{"future":1,"verbs":["get"]},{"future":2,"verbs":["list"]},{"future":2,"verbs":["list"]}]}`},
		{"reorder", b, `{"rules":[{"future":2,"verbs":["list"]},{"future":1,"verbs":["get"]}]}`},
	} {
		if got := string(die.MustReleaseJSON(c.d)); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
