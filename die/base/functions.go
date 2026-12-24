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
	"reconciler.io/dies/v2/die/internal/dies"
	"reconciler.io/dies/v2/die/internal/refs"
)

// What a die does that isn't a method of it: Go compiles every method of a
// base into a wrapper for each die type, called or not, while a function is
// compiled once, or, of a generic function, for each shape it is called
// with. These are what dies do less often, or what only some code needs.

// stampable is an immutable die whose mutable die is an M, and readable a
// mutable die whose immutable die is a D: what infers one from the other.
type (
	stampable[M any] interface {
		ImmutableDie
		DieMutable() M
	}
	readable[D any] interface {
		MutableDie
		DieReadOnly() D
	}
)

// mustRef returns the state of a die, panicking for a value that isn't one.
func mustRef(d any) refs.Ref { return core.Must(refOf(d)) }

// Has reports whether a die's value is present. A root is always present.
func Has(d Die) bool { return core.Must(mustRef(d).Has()) }

// Intent describes the intent a die records, one operation per line. A jig
// records none of its own, as its writes go to its sources: its intent is
// theirs, through its bindings, operation for operation where a location is
// bound as is, and as a set of the whole value where it is bound through a
// transform or an aggregate.
func Intent(d Die) string { return intent(mustRef(d)) }

// Root returns the root die a die is within, sharing its state. A root
// returns itself. Its type is the root's die type, such as *DeploymentDie
// for a die within an immutable Deployment, or *DeploymentDieMut within a
// mutable one, whose writes are writes to the die's tree. Assert it as a
// type, or as metav1.Object for an object's identity whatever its type:
// Root(d).(metav1.Object).GetNamespace(). A handle's root is its DieRoot.
func Root(d Die) Die {
	r := mustRef(d)
	if len(r.At) == 0 {
		return d
	}
	return RootOf(r.H)
}

// RootType returns the type of the root value a die is within, such as
// Deployment for a die within a Deployment. A handle's is its DieRootType.
func RootType(d Die) reflect.Type { return mustRef(d).H.Base.Type() }

// Fields returns the fields a die manages, in order, as locations within it.
func Fields(d Die) []FieldInfo {
	r := mustRef(d)
	return fieldInfos(r.T, r.H.Base.Type(), r.At)
}

// Tare folds a die's intent into its base: its current value becomes the
// value later writes are measured from, as taring a scale makes what is on
// it the new zero. Of an immutable die it returns a new die; a mutable die is
// tared in place, and returned. Tare after a successful write, or before
// changes that should be intent of their own.
func Tare[D Die](d D) D {
	r := mustRef(d)
	if IsMutable(d) {
		core.Check(r.Replace(r.Tare()))
		return d
	}
	return dies.Wrap[D](core.Must(r.Tare()), nil)
}

// Base returns a new root die of the value a root die's intent is over, the
// value it was fed, decoded, rebased onto or tared to, without its intent:
// what a merge patch of the die is measured against. The new die is mutable
// if d is, and is unlinked from d: neither sees the other's writes.
func Base[D Die](d D) D {
	h := mustRef(d).Root("Base")
	// a die of d's own type, as D may be an interface, such as Die
	out := reflect.New(reflect.TypeOf(d).Elem()).Interface()
	held := &core.Holder{Base: h.Base, Wire: h.Wire, Mutable: h.Mutable, Schema: h.Schema}
	held.DerivedFrom(h, nil)
	core.SetState(out, held, nil)
	return out.(D)
}

// Clear records that a mutable die's value is absent: null in patches, or a
// removed element. On a root it resets to the zero value.
func Clear(m MutableDie) { core.Check(mustRef(m).Clear()) }

// DeepCopy returns an independent copy of a die, immutable or mutable as the
// die is. The base and overlay are shared, as neither is ever mutated, so this
// is cheap. A child die, or a die presented by another, such as a jig or a
// list item, is copied as a new root holding its current value, without
// intent: the copy is unlinked from its source.
func DeepCopy[D Die](d D) D {
	h := core.Must(mustRef(d).CopyOf(IsMutable(d)))
	// a die of d's own type, as D may be an interface, such as Die
	out := reflect.New(reflect.TypeOf(d).Elem()).Interface()
	core.SetState(out, h, nil)
	return out.(D)
}

// Immutable returns an immutable copy of a mutable die: of a root, its value
// and intent; of a die within another, or presented by a jig, a new root
// holding its current value, as [DeepCopy] makes it. Later writes
// to the die never reach the copy. [ImmutableOf] is for code that doesn't name
// the die's types.
func Immutable[M readable[D], D ImmutableDie](m M) D {
	return dies.Wrap[D](core.Must(mustRef(m).CopyOf(false)), nil)
}

// StampE is [DieOf.DieStamp] for a fn that can fail, such as a client
// reading into the die: it returns an immutable die of the copy, as fn left
// it, with fn's error.
func StampE[D stampable[M], M MutableDie](d D, fn func(m M) error) (D, error) {
	h, err := mustRef(d).CopyOf(true)
	if err != nil {
		var zero D
		return zero, err
	}
	m := dies.Wrap[M](h, nil)
	err = fn(m)
	out, kerr := with(h, m)
	if err == nil {
		err = kerr
	}
	return dies.Wrap[D](out, nil), err
}

// StampMutE is [DieMutOf.DieStamp] for a fn that can fail, such as a client
// reading into the die: it returns the die, as fn left it, with fn's error.
func StampMutE[M MutableDie](m M, fn func(m M) error) (M, error) {
	r := mustRef(m)
	err := fn(m)
	if kerr := withIn(r, m); err == nil {
		err = kerr
	}
	return m, err
}

// StampAtomic is [DieOf.DieStamp] of several fns, with each fn as one
// mutation, and the stamp as one transaction, as [StampMutAtomic] stamps a
// mutable die: the observers of the copy are notified after each fn returns.
// If a fn returns an error, it returns d, unchanged, with the error; if a fn,
// or an observer, panics, the panic is passed on.
func StampAtomic[D stampable[M], M MutableDie](d D, fns ...func(m M) error) (D, error) {
	m := dies.Wrap[M](core.Must(mustRef(d).CopyOf(true)), nil)
	out, err := StampMutAtomic(m, fns...)
	if err != nil {
		return d, err
	}
	return dies.Wrap[D](core.Must(mustRef(out).CopyOf(false)), nil), nil
}

// StampFuncs returns the fns of a die's DieStampAtomic, die.StampFuncs, as [StampAtomic] and
// [StampMutAtomic] take them.
func StampFuncs[F ~func(M) error, M any](fns []F) []func(M) error {
	out := make([]func(M) error, len(fns))
	for i, fn := range fns {
		out[i] = fn
	}
	return out
}

// StampMutAtomic is [DieMutOf.DieStamp] of several fns, with each fn as one
// mutation, and the stamp as one transaction. The die's observers are
// notified after each fn returns, of what it wrote, rather than as it
// writes, so they see a fn's changes together; within a fn, what observers
// would write isn't there yet. What the observers write notifies as it is
// written; an observer that would rather hold its own writes stamps
// atomically too.
//
// If a fn returns an error, or a fn or an observer panics, the die is
// rolled back to what it was before the stamp, whatever the fns and
// observers wrote and the observers themselves included, and the error
// returned, or the panic passed on; what they did outside the die isn't
// undone. A fn whose work can fail, such as a client reading into the die,
// returns its error to roll the stamp back. An atomic stamp within a fn of
// another is held until that fn returns, and if it fails rolls back only its
// own changes. A jig, whose writes go to its source, can't be rolled back:
// stamp its source atomically instead.
func StampMutAtomic[M MutableDie](m M, fns ...func(m M) error) (_ M, err error) {
	r := mustRef(m)
	if r.H.View != nil {
		panic(core.Errorf("die: StampMutAtomic is not supported on a jig; use it on the jig's source"))
	}
	snap := r.H.Hold()
	released := false
	defer func() {
		if released {
			return
		}
		// a fn, or an observer, panicked, or exited the goroutine, as a
		// test's t.FailNow does: roll back, and pass the panic on
		p := recover()
		_ = r.H.Release(snap, core.Errorf("die: StampMutAtomic didn't return"))
		core.SetState(m, r.H, r.At)
		if p != nil {
			panic(p)
		}
	}()
	for _, fn := range fns {
		if err = fn(m); err != nil {
			break
		}
		core.Check(withIn(r, m))
		core.Check(r.H.Flush())
	}
	core.SetState(m, r.H, r.At)
	// releasing flushes what's left; observers that fail it have rolled the
	// stamp back
	ferr := r.H.Release(snap, err)
	released = true
	if err == nil {
		core.Check(ferr)
	}
	return m, err
}

// elem returns the type P points to: a die's value type.
func elem[P any]() reflect.Type { return reflect.TypeFor[P]().Elem() }

// Release returns a pointer to a copy of a die's current value, as its type
// has it.
func Release[P any](d interface {
	Die
	DieValue(P)
}) P {
	v := core.Must(mustRef(d).Value())
	p := reflect.New(elem[P]())
	p.Elem().Set(v)
	return p.Interface().(P)
}

// Feed replaces a mutable die's value with a copy of what r points to, or the
// zero value for nil. On a root die the value becomes the new base and the
// intent is discarded. On a die within another the value is set as intent. It
// returns no error, as a Go value is of the die's type, and a root die holds
// any. As other writes do, it panics if the die can't hold the value, such as
// one of an element past the end of its list, or one a jig's source can't.
//
// Elements of a list map with the same key, which an API server may have
// stored, are kept, as they are: the key reads the last, and a write through
// it leaves one.
func Feed[P any](m interface {
	MutableDie
	DieValue(P)
}, r P) {
	FeedFrom(m, r)
}

// Rebase replaces a mutable root die's value with a copy of what r points
// to, keeping its intent, which is then over the new value: as after a
// conflict, rebasing what the die would write onto the object as the server
// now has it, to write again. Unlike decoding, or [Feed], it doesn't
// discard the intent. The fields the die has that its Go type doesn't, which r
// can't have, are kept as the die had them, of what r still has. It returns an
// error, and leaves the die as it was, if the intent doesn't fit the value: if
// an unstructured value has another shape where the intent is, such as a string
// for the object a field was set of. It panics on a die within another.
//
//	latest, err := deployments.Get(ctx, client.KeyOf(d)) // of another client, say
//	err = die.Rebase(d, die.Release(latest))
func Rebase[P any](m interface {
	MutableDie
	DieValue(P)
}, r P) error {
	v := reflect.ValueOf(r)
	if v.IsNil() {
		return mustRef(m).Rebase(reflect.Zero(elem[P]()))
	}
	return mustRef(m).Rebase(v.Elem())
}

// Replace replaces a mutable die's value with a copy of src's, of a die or
// handle of any root, as intent, on a root as on a child: what differs is
// recorded as writes of each change would record it, so the intent is the
// diff from the value to src's, and fields src doesn't have are cleared.
// When src is absent the value is cleared, as [Clear] does. The fields src has
// that its Go type doesn't are copied too, while those only the value has are
// kept, as src may not know of them. The value is a copy, so later writes to
// src aren't seen here.
//
//	die.Replace(current.AggregationRule(), desired.AggregationRule())
func Replace[P any](m interface {
	MutableDie
	DieValue(P)
}, src LocatedAsPtr[P]) {
	r := mustRef(m)
	core.Check(core.ReplaceAt(r.H, r.At, nil, src))
}
