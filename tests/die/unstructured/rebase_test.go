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

package unstructured_test

import (
	"errors"
	"testing"

	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Rebasing an unstructured die onto a value its intent doesn't fit returns an
// error, and leaves the die as it was: its reads would have no answer.
func TestRebaseOntoAnotherShape(t *testing.T) {
	setField := func(n *dieunstructured.NodeMut) { n.Field("spec").Field("replicas").Set(3) }
	setItem := func(n *dieunstructured.NodeMut) { n.Field("spec").Item("name", "app").Field("image").Set("app:2") }
	removeItem := func(n *dieunstructured.NodeMut) { n.Field("spec").Item("name", "app").Clear() }
	for _, c := range []struct {
		name  string
		write func(n *dieunstructured.NodeMut)
		from  string
		onto  string
		// the die's JSON after, or the error
		want, err string
	}{
		{"a field, of an object", setField, `{"spec":{}}`, `{"spec":{"paused":true}}`, `{"spec":{"paused":true,"replicas":3}}`, ""},
		{"a field, of null", setField, `{"spec":{}}`, `{"spec":null}`, `{"spec":{"replicas":3}}`, ""},
		{"a field, of nothing", setField, `{"spec":{}}`, `{}`, `{"spec":{"replicas":3}}`, ""},
		{"a field, of a string", setField, `{"spec":{}}`, `{"spec":"on"}`, "", "die: the intent at .spec.replicas doesn't fit the value: .spec is of kind string"},
		{"a field, of a list", setField, `{"spec":{}}`, `{"spec":[]}`, "", "die: the intent at .spec.replicas doesn't fit the value: .spec is of kind list"},
		{"an element, of a list", setItem, `{"spec":[]}`, `{"spec":[{"name":"web"}]}`, `{"spec":[{"name":"web"},{"image":"app:2","name":"app"}]}`, ""},
		{"an element, of an object", setItem, `{"spec":[]}`, `{"spec":{}}`, "", "die: the intent at .spec[name=app] doesn't fit the value: .spec is of kind object"},
		{"an element, of a key repeated", setItem, `{"spec":[]}`, `{"spec":[{"name":"app"},{"name":"app"}]}`, "", "die: [name=app] is ambiguous: the list has it more than once"},
		{"a removed element, of an object", removeItem, `{"spec":[{"name":"app"}]}`, `{"spec":{}}`, `{"spec":{}}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, latest := dieunstructured.Blank.DieMutable(), dieunstructured.Blank.DieMutable()
			dietesting.NoError(t, die.FeedJSON(d, []byte(c.from)), die.FeedJSON(latest, []byte(c.onto)))
			c.write(d.Node())
			before, intent := string(die.MustReleaseJSON(d)), die.Intent(d)

			err := die.Rebase(d, die.Release(latest))
			got := string(die.MustReleaseJSON(d))
			if c.err == "" {
				dietesting.NoError(t, err)
				if got != c.want {
					t.Errorf("rebased %s, want %s", got, c.want)
				}
				return
			}
			var de *die.Error
			if !errors.As(err, &de) || err.Error() != c.err {
				t.Errorf("error %v, want %s", err, c.err)
			}
			if got != before || die.Intent(d) != intent {
				t.Errorf("the refused rebase changed the die to %s, of intent %s", got, die.Intent(d))
			}
		})
	}
}
