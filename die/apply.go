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

package die

import (
	"encoding/json"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"
)

// ApplyConfiguration is a die's intent as an apply configuration, for clients
// that take one, such as controller-runtime's client.Apply: what
// [ReleaseApplyPatch] sends, the object's identity included. Every root
// object die releases one, as an [ApplyConfigurationOf] its type, from
// [ReleaseApplyConfiguration].
//
// It is the intent when it was made, not after. A client decodes what the
// server returns into it; its Result has that, and an ApplyConfigurationOf's
// Applied has it as a die.
type ApplyConfiguration = base.ApplyConfiguration

// ApplyConfigurationOf is the apply configuration of a die of type D, whose
// result, once a client has decoded it, is a D, from its Applied:
//
//	ac := die.MustReleaseApplyConfiguration(d)
//	if err := c.Apply(ctx, ac, client.FieldOwner("me")); err != nil { ... }
//	d = ac.MustApplied()
//
// A client that zeroes the apply configuration before decoding into it, as
// controller-runtime's fake does, leaves it whole, but for the die it was
// released from, which only an unstructured die's result needs, for its
// mold.
type ApplyConfigurationOf[D Die] = base.ApplyConfigurationOf[D]

// ReleaseApplyConfiguration returns a root die's intent as an apply
// configuration, what an apply sends, the object's identity included, or the
// part of it scopes keep, such as die.Subresource("status"), as
// [ReleaseApplyPatch] does. Once a client has applied it, its Applied is the
// object the server returned, as a D, mutable if d is. It returns an error
// for a die within another.
func ReleaseApplyConfiguration[D Die](d D, scopes ...Scope) (*ApplyConfigurationOf[D], error) {
	return base.ReleaseApplyConfiguration(d, scopes...)
}

// MustReleaseApplyConfiguration is [ReleaseApplyConfiguration], panicking
// rather than returning an error.
func MustReleaseApplyConfiguration[D Die](d D, scopes ...Scope) *ApplyConfigurationOf[D] {
	return base.MustReleaseApplyConfiguration(d, scopes...)
}

// FeedApplyConfiguration replaces a die's intent with an apply
// configuration's, of any type, such as the fields a manager owns that
// client-go's Extract functions return: each value it sets becomes intent,
// over the die's value. A nil apply configuration clears the intent. The die
// is mutable, and changed in place.
func FeedApplyConfiguration(d MutableDie, ac any) error { return base.FeedApplyConfiguration(d, ac) }

// ReleaseApplyConfigurationAs returns a root die's intent as an apply
// configuration of type AC, such as one of client-go's, for code that needs
// its type, as client-go's typed clientsets do: what an apply sends, the
// object's identity included, or the part of it scopes keep.
//
//	ac, err := die.ReleaseApplyConfigurationAs[appsv1ac.DeploymentApplyConfiguration](d)
func ReleaseApplyConfigurationAs[AC any](d Die, scopes ...Scope) (*AC, error) {
	h, at := dies.MustStateOf(d)
	if len(at) > 0 || h.View != nil {
		return nil, core.Errorf("die: ReleaseApplyConfigurationAs is only supported on a root die, not at %s", at)
	}
	data, err := ReleaseApplyPatch(d, scopes...)
	if err != nil {
		return nil, err
	}
	ac := new(AC)
	if err := json.Unmarshal(data, ac); err != nil {
		return nil, core.Errorf("die: decoding the intent of %T as a %T: %w", d, ac, err)
	}
	return ac, nil
}

// MustReleaseApplyConfigurationAs is [ReleaseApplyConfigurationAs],
// panicking rather than returning an error.
func MustReleaseApplyConfigurationAs[AC any](d Die, scopes ...Scope) *AC {
	return core.Must(ReleaseApplyConfigurationAs[AC](d, scopes...))
}
