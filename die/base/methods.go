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
	"reflect"

	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/refs"
)

// The functions behind the methods that generated dies declare. A die's
// methods name its types, such as DieStamp(fn func(m *DeploymentDieMut)), and
// make its dies, so that these, which take any die, aren't generic and are
// compiled once. The dies they are passed to fill in are new, zero dies.

// BlankOf makes d, a new die, an immutable die of a value, such as an object
// with only its type metadata, or, of nil, an empty one, and returns it.
func BlankOf[D ImmutableDie](d D, value any) D {
	blankOf(d, value)
	return d
}

func blankOf(d ImmutableDie, value any) {
	v := reflect.ValueOf(value)
	if value == nil {
		v = reflect.Zero(typesOf(d).value)
	}
	core.SetState(d, &core.Holder{Base: v}, nil)
}

// CopyTo makes to, a new die, a copy of a die, as [DieOf]'s DieMutable
// and [DieMutOf]'s DieImmutable do.
func CopyTo(d, to any) {
	core.SetState(to, core.Must(mustRef(d).CopyOf(IsMutable(to))), nil)
}

// ShareTo makes to, a new immutable die, a die of a mutable die's own state,
// as [DieMutOf]'s DieReadOnly does.
func ShareTo(m, to any) {
	r := mustRef(m)
	core.SetState(to, r.H, r.At)
}

// Stamping is a stamp in progress: see [Stamp] and [StampMut].
type Stamping struct {
	r refs.Ref
	m any
}

// Stamp begins a stamp of an immutable die, as [DieOf]'s DieStamp does, making
// m, a new mutable die, the copy to pass to the stamp's function.
func Stamp(d, m any) Stamping {
	h := core.Must(mustRef(d).CopyOf(true))
	core.SetState(m, h, nil)
	return Stamping{r: refs.Ref{H: h}, m: m}
}

// To ends a stamp of an immutable die, making out, a new immutable die, what
// the function left in the copy.
func (s Stamping) To(out any) {
	core.SetState(out, core.Must(with(s.r.H, s.m)), nil)
}

// StampMut begins a stamp of a mutable die, as [DieMutOf]'s DieStamp does.
func StampMut(m any) Stamping { return Stamping{r: mustRef(m), m: m} }

// Done ends a stamp of a mutable die.
func (s Stamping) Done() { core.Check(withIn(s.r, s.m)) }

// Equal reports whether two dies have the same [Content], as [DieOf]'s Equal
// does.
func Equal(a, b Die) bool { return core.Must(equal(mustRef(a), b)) }

// Marshal encodes a die's current value as its presence says: values that
// were decoded as they were on the wire, fields its type doesn't have
// included, and written values as Go has them, nil and omitempty zero values
// omitted.
func Marshal(d any) ([]byte, error) { return mustRef(d).MarshalJSON() }

// Unmarshal decodes into a mutable die, as [DieMutOf]'s UnmarshalJSON does.
// Of an immutable die it fails with ErrImmutable: decode into its mutable
// die, such as within DieStamp.
func Unmarshal(d any, data []byte) error {
	r := mustRef(d)
	if !IsMutable(d) {
		return core.Errorf("die: decoding into an immutable %s die: %w", r.T, core.ErrImmutable)
	}
	return r.Unmarshal(data)
}

// ReleaseTo sets what to, a pointer to a value of the die's type, points to, to
// a copy of the die's current value, as an object die's DieRelease does.
func ReleaseTo(d Die, to any) {
	reflect.ValueOf(to).Elem().Set(core.Must(mustRef(d).Value()))
}

// FeedFrom replaces a mutable die's value with a copy of what r, a pointer to a
// value of the die's type, points to, or the zero value if it is nil, as
// [Feed] and an object die's DieFeed do.
func FeedFrom(m MutableDie, r any) error {
	v := reflect.ValueOf(r)
	if v.IsNil() {
		return mustRef(m).Feed(reflect.Zero(v.Type().Elem()))
	}
	return mustRef(m).Feed(v.Elem())
}
