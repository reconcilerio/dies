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

package base

import (
	"encoding/json"
	"reflect"

	"k8s.io/apimachinery/pkg/runtime"
	utiljson "k8s.io/apimachinery/pkg/util/json"

	"reconciler.io/dies/v2/die/internal/core"
)

// ApplyConfiguration is a die's intent as an apply configuration, for clients
// that take one, such as controller-runtime's client.Apply: what
// [ReleaseApplyPatch] sends, the object's identity included. Every root
// object die releases one, as an [ApplyConfigurationOf] its type. The die
// package re-exports it, as die.ApplyConfiguration.
//
// It is the intent when it was made, not after. A client decodes what the
// server returns into it; [ApplyConfiguration.Result] has that, and
// [ApplyConfigurationOf.Applied] has it as a die.
type ApplyConfiguration struct {
	patch    []byte
	identity struct {
		APIVersion *string `json:"apiVersion"`
		Kind       *string `json:"kind"`
		Metadata   struct {
			Name      *string `json:"name"`
			Namespace *string `json:"namespace"`
		} `json:"metadata"`
	}
	result []byte
	source Die
}

var _ runtime.ApplyConfiguration = (*ApplyConfiguration)(nil)

// ApplyConfigurationOf is the apply configuration of a die of type D: an
// [ApplyConfiguration], whose result, once a client has decoded it, is a D,
// from [ApplyConfigurationOf.Applied]:
//
//	ac := d.DieMustReleaseApplyConfiguration()
//	if err := c.Apply(ctx, ac, client.FieldOwner("me")); err != nil { ... }
//	d = ac.MustApplied()
//
// It embeds its ApplyConfiguration by value, so a client that zeroes the
// apply configuration before decoding into it, as controller-runtime's fake
// does, leaves it whole. The die package re-exports it.
type ApplyConfigurationOf[D Die] struct {
	ApplyConfiguration
}

var _ runtime.ApplyConfiguration = (*ApplyConfigurationOf[Die])(nil)

// ReleaseApplyConfiguration returns a root die's intent as an apply
// configuration, or the part of it scopes keep, as [ReleaseApplyPatch] does.
// It returns an error for a die within another. The die package re-exports
// it.
func ReleaseApplyConfiguration[D Die](d D, scopes ...Scope) (*ApplyConfigurationOf[D], error) {
	if r, err := refOf(d); err != nil {
		return nil, err
	} else if len(r.At) > 0 || r.H.View != nil {
		return nil, core.Errorf("die: ReleaseApplyConfiguration is only supported on a root die, not at %s, nor on a jig", r.At)
	}
	r, err := scoped(d, "ReleaseApplyConfiguration", scopes)
	if err != nil {
		return nil, err
	}
	patch, err := r.H.ApplyPatch()
	if err != nil {
		return nil, core.Errorf("die: encoding the intent of %T: %w", d, err)
	}
	ac := &ApplyConfigurationOf[D]{ApplyConfiguration{patch: patch}}
	if o, ok := any(d).(runtime.Object); ok {
		ac.source, _ = o.DeepCopyObject().(Die)
	}
	if err := json.Unmarshal(patch, &ac.identity); err != nil {
		return nil, core.Errorf("die: decoding the identity of %T: %w", d, err)
	}
	return ac, nil
}

// MustReleaseApplyConfiguration is [ReleaseApplyConfiguration], panicking
// rather than returning an error.
func MustReleaseApplyConfiguration[D Die](d D, scopes ...Scope) *ApplyConfigurationOf[D] {
	return core.Must(ReleaseApplyConfiguration(d, scopes...))
}

func (*ApplyConfiguration) IsApplyConfiguration() {}

func (ac *ApplyConfiguration) GetAPIVersion() *string { return ac.identity.APIVersion }
func (ac *ApplyConfiguration) GetKind() *string       { return ac.identity.Kind }
func (ac *ApplyConfiguration) GetName() *string       { return ac.identity.Metadata.Name }
func (ac *ApplyConfiguration) GetNamespace() *string  { return ac.identity.Metadata.Namespace }

// MarshalJSON encodes the intent, as an apply request's body.
func (ac *ApplyConfiguration) MarshalJSON() ([]byte, error) { return ac.patch, nil }

// UnmarshalJSON keeps what a client decodes into the apply configuration,
// the object as the server returned it, for [ApplyConfiguration.Result].
func (ac *ApplyConfiguration) UnmarshalJSON(data []byte) error {
	ac.result = append([]byte(nil), data...)
	return nil
}

// Result is the object as the server returned it from the apply, as JSON, or
// nil before it is applied.
func (ac *ApplyConfiguration) Result() []byte { return ac.result }

// Source returns a copy of the die the apply configuration was released
// from, as of its release, or nil for a die that isn't an object, or once a
// client has zeroed the apply configuration: a client that returns an
// apply's result as a new object returns it as a die of its type, and of its
// mold, for an unstructured die.
func (ac *ApplyConfiguration) Source() Die { return ac.source }

// Applied returns the object as the server returned it from the apply, as a
// new D without intent, the state to write from next. It is of the mold of
// the die the apply configuration was released from, for an unstructured
// die, unless a client zeroed the apply configuration before decoding into
// it, as controller-runtime's fake does. It returns an error before the
// apply configuration is applied.
func (ac *ApplyConfigurationOf[D]) Applied() (D, error) {
	var zero D
	if ac.result == nil {
		return zero, core.Errorf("die: the apply configuration of a %s hasn't been applied: a client hasn't decoded a result into it", reflect.TypeFor[D]())
	}
	var out Die
	var err error
	if src, ok := ac.source.(D); ok && ac.source != nil {
		out, err = appliedOver(src, ac.result)
	} else {
		out, err = appliedAs(reflect.TypeFor[D](), ac.result)
	}
	if err != nil {
		return zero, err
	}
	return out.(D), nil
}

// MustApplied is [ApplyConfigurationOf.Applied], panicking rather than
// returning an error.
func (ac *ApplyConfigurationOf[D]) MustApplied() D { return core.Must(ac.Applied()) }

// appliedOver returns a copy of a die fed a result, without intent.
func appliedOver(src Die, data []byte) (Die, error) {
	var m MutableDie
	switch s := src.(type) {
	case ImmutableDie:
		m = MutableOf(s)
	case MutableDie:
		c, ok := any(s).(runtime.Object)
		if !ok {
			return nil, core.Errorf("die: copying a %T", src)
		}
		m = c.DeepCopyObject().(MutableDie)
	default:
		return nil, core.Errorf("die: %T is not a die", src)
	}
	r, err := refOf(m)
	if err != nil {
		return nil, err
	}
	if err := r.FeedJSON(data); err != nil {
		return nil, err
	}
	if _, ok := src.(ImmutableDie); ok {
		return ImmutableOf(m), nil
	}
	return m, nil
}

// appliedAs returns a new die of type t decoded from a result.
func appliedAs(t reflect.Type, data []byte) (Die, error) {
	if t.Kind() != reflect.Pointer {
		return nil, core.Errorf("die: an apply's result can't be decoded as a %s", t)
	}
	v := reflect.New(t.Elem()).Interface()
	if d, ok := v.(ImmutableDie); ok {
		return UnmarshalImmutable(d, data)
	}
	m, ok := v.(interface {
		MutableDie
		json.Unmarshaler
	})
	if !ok {
		return nil, core.Errorf("die: an apply's result can't be decoded as a %s", t)
	}
	if err := m.UnmarshalJSON(data); err != nil {
		return nil, err
	}
	return m, nil
}

// FeedApplyConfiguration replaces a die's intent with an apply
// configuration's, of any type, such as the fields a manager owns that
// client-go's Extract functions return: each value it sets becomes intent,
// over the die's value. A nil apply configuration clears the intent. The die
// is mutable, and changed in place. The die package re-exports it.
func FeedApplyConfiguration(d MutableDie, ac any) error {
	r, err := refOf(d)
	if err != nil {
		return err
	}
	data, err := json.Marshal(ac)
	if err != nil {
		return core.Errorf("die: encoding a %T: %w", ac, err)
	}
	var raw any
	// numbers decode as int64 where they can, as unstructured values hold them
	if err := utiljson.Unmarshal(data, &raw); err != nil {
		return core.Errorf("die: decoding a %T: %w", ac, err)
	}
	_, err = core.FeedIntent(r.H, r.At, raw)
	return err
}

// The apply configuration methods of object dies, which every object die
// has.

// DieReleaseApplyConfiguration returns the die's intent as an apply
// configuration, what an apply sends, the object's identity included, or the
// part of it scopes keep, such as die.Subresource("status"). Once a client
// has applied it, its Applied is the object the server returned, as a die of
// this die's type. The die must be a root.
func (b *DieObjectBase[T, D, M]) DieReleaseApplyConfiguration(scopes ...Scope) (*ApplyConfigurationOf[D], error) {
	return ReleaseApplyConfiguration(wrap[T, D, M](hold[T](&b.state), b.at), scopes...)
}

// DieMustReleaseApplyConfiguration is
// [DieObjectBase.DieReleaseApplyConfiguration], panicking rather than
// returning an error.
func (b *DieObjectBase[T, D, M]) DieMustReleaseApplyConfiguration(scopes ...Scope) *ApplyConfigurationOf[D] {
	return core.Must(b.DieReleaseApplyConfiguration(scopes...))
}

// DieReleaseApplyConfiguration returns the die's intent as an apply
// configuration, as [DieObjectBase.DieReleaseApplyConfiguration] does, whose
// Applied is a mutable die of this die's type.
func (b *DieObjectMutBase[T, D, M]) DieReleaseApplyConfiguration(scopes ...Scope) (*ApplyConfigurationOf[M], error) {
	return ReleaseApplyConfiguration(self(&b.DieMutBase), scopes...)
}

// DieMustReleaseApplyConfiguration is
// [DieObjectMutBase.DieReleaseApplyConfiguration], panicking rather than
// returning an error.
func (b *DieObjectMutBase[T, D, M]) DieMustReleaseApplyConfiguration(scopes ...Scope) *ApplyConfigurationOf[M] {
	return core.Must(b.DieReleaseApplyConfiguration(scopes...))
}

// DieFeedApplyConfiguration replaces the die's intent with an apply
// configuration's, of any type, such as the fields a manager owns that
// client-go's Extract functions return: each value it sets becomes intent,
// over the die's value.
func (b *DieObjectMutBase[T, D, M]) DieFeedApplyConfiguration(ac any) error {
	return FeedApplyConfiguration(self(&b.DieMutBase), ac)
}
