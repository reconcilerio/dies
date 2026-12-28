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

package errs_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"

	"reconciler.io/dies/tutorials/internal/check"
	errs "reconciler.io/dies/tutorials/lessons/04-errors"
)

// mistyped is JSON that isn't a Deployment's, whose replicas are a number.
const mistyped = `{"spec":{"replicas":"three"}}`

func TestErrors(t *testing.T) {
	t.Run("task 1: an error from a feed", func(t *testing.T) {
		d, err := check.Call2(t, func() (*dieappsv1.DeploymentDie, error) {
			return errs.Load([]byte(`{"spec":{"replicas":3}}`))
		})
		check.NoError(t, "Load of a Deployment with 3 replicas should succeed.", err)
		check.Todo(t, 1, d != nil)
		check.Equal(t, "The die Load returns should have the Deployment's 3 replicas.", d.Spec().Replicas().Get(), int32(3),
			"die.FeedJSON(m, data) replaces the mutable die's value with the JSON's: feed it to the blank in a die.StampE, and return the die it returns.")

		_, err = check.Call2(t, func() (*dieappsv1.DeploymentDie, error) { return errs.Load([]byte(mistyped)) })
		check.True(t, "Load of a Deployment whose replicas are the string \"three\" should return an error.", err != nil,
			"a Deployment's replicas are a number, so die.FeedJSON refuses a string: return its error, rather than dropping it.")
	})

	immutable := json.Unmarshal([]byte(`{}`), dieappsv1.DeploymentDieBlank)

	t.Run("task 2: telling a die's error from another", func(t *testing.T) {
		got := check.Call(t, func() bool { return errs.IsDieError(fmt.Errorf("saving: %w", immutable)) })
		check.Todo(t, 2, got)
		check.Equal(t, "IsDieError of a wrapped die error should report true.", got, true)
		got = check.Call(t, func() bool { return errs.IsDieError(errors.New("connection refused")) })
		check.Equal(t, "IsDieError of another error should report false.", got, false,
			"errors.As(err, &target), with target a *die.Error, reports whether err is a die's error.")
	})

	t.Run("task 3: decoding into an immutable die", func(t *testing.T) {
		got := check.Call(t, func() bool { return errs.IsImmutable(fmt.Errorf("saving: %w", immutable)) })
		check.Todo(t, 3, got)
		check.Equal(t, "IsImmutable of decoding into an immutable die should report true.", got, true)
		_, other := errs.Load([]byte(mistyped))
		got = check.Call(t, func() bool { return errs.IsImmutable(other) })
		check.Equal(t, "IsImmutable of another die error, a string for a number, should report false.", got, false,
			"errors.Is(err, die.ErrImmutable) asks about that one error, where errors.As asks about any die error.")
	})

	t.Run("task 4: importing what can be loaded", func(t *testing.T) {
		export := func(name, replicas string) errs.Export {
			return errs.Export{Name: name, JSON: fmt.Appendf(nil, `{"metadata":{"name":%q},"spec":{"replicas":%s}}`, name, replicas)}
		}
		imported, err := check.Call2(t, func() ([]*dieappsv1.DeploymentDie, error) {
			return errs.Import("staging", []errs.Export{export("web", "3"), export("broken", `"three"`), export("worker", "1")})
		})
		check.Todo(t, 4, imported != nil || err != nil)
		names := []string{}
		for _, d := range imported {
			names = append(names, d.Metadata().Name().Get())
			check.Equal(t, fmt.Sprintf("%s should be imported into the namespace \"staging\".", d.Metadata().Name().Get()), d.Metadata().Namespace().Get(), "staging",
				"after Load, of task 1, stamp what it returns with the namespace.")
		}
		check.DeepEqual(t, "Import should return the Deployments it could load, in order.", names, []string{"web", "worker"},
			"skip an export Load can't load, and go on with the next.")
		if !check.True(t, "Import should return an error of the Deployment it couldn't load.", err != nil,
			"collect each error, and return errors.Join of them.") {
			return
		}
		check.True(t, "Import's error should name the Deployment it couldn't load.", strings.HasPrefix(err.Error(), "broken: "),
			"fmt.Errorf(\"%s: %w\", export.Name, err) wraps an error with the name.")
		check.True(t, "IsDieError of Import's error should report true.", errs.IsDieError(err),
			"wrap each error with %w, not %v, so errors.As still finds the die's error.")
		_, err = check.Call2(t, func() ([]*dieappsv1.DeploymentDie, error) {
			return errs.Import("staging", []errs.Export{export("web", "3")})
		})
		check.NoError(t, "Import of Deployments it can all load should succeed.", err,
			"errors.Join of no errors is nil.")
	})
}
