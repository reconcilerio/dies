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

// Observers: a die can be observed, with Observe and ObserveMut, at a
// location within it, its target, with die.ObserveAt, or a list map's
// elements, or a location within each, with its AtEach. The observer is called
// after each mutation that changes the target, with a mutable handle to the
// target, within the die as the mutation left it, and the change, a [Change]:
// immutable forms of the target as the observer last saw it, and now. The
// handle's DieRoot is the mutated die, so the observer may write anywhere in
// it, as well as at its target.
//
// What an observer writes notifies the die's other observers, so observers
// cascade: an observer of A writing B calls the observers of B, and so on.
// While an observer runs it isn't called again for its own writes, but once
// it returns it is called again if its target changed since it was called,
// so an observer that writes its own target is called until the target
// settles. An observer must settle: one that changes its target every time
// it is called makes the write that called it panic.
//
// Observers are notified as each write is made, so they see a change written
// in parts, such as a condition's status and then its reason, part by part.
// Within [StampMutAtomic] they are notified as each of its functions returns,
// of what it wrote.
//
// An observer can't fail, as a write can't: a write it makes that the die
// can't hold panics, as any write does, through the write that called it.
// What was written before is kept: nothing is rolled back implicitly. To
// make writes and what they cause commit or roll back together, write them
// within an atomic stamp, whose fns draw the boundary: a fn that returns nil
// commits, and one that returns an error, or panics, rolls back the stamp.
//
// Observers are kept by the die and every die derived from it: its stamps,
// mutable and immutable copies, deep copies and tares. A copy of a die
// within another keeps the observers registered at or below it, and one of an
// element those registered on every element, or below. A jig's
// observers are notified of writes through the jig, not of those made to its
// source directly.

// Change is a change an observer observes: immutable forms of its target, a
// die or a handle, as the observer last saw it, and now, each within its
// root as it was then, so what it is within reads as it was too. Neither is
// copied, as a die's state is never changed in place. Presence is theirs: a
// die's [Has], or a handle's Has, says whether it was, and is, present; a
// root always is.
type Change[D any] struct {
	Before, After D
}

// ObserverInfo describes an observer of a die: the location of the die, or the
// handle, it was registered on, and the location it observes, its target, each
// within the die's root; how many times it has been called, and whether it is being
// called now, as code it calls, a write it makes included, sees. A copy of a
// die keeps its observers' calls; an observer of a copy of a die within
// another has locations within the copy.
type ObserverInfo struct {
	At, Target Path
	Calls      int
	Running    bool
}

// Observers returns the observers of the root a die is within, in the order
// they were registered: what a write to the die may call. A jig's are those
// registered on the jig, not on its sources.
func Observers(d Die) []ObserverInfo {
	os := mustRef(d).H.Observed()
	out := make([]ObserverInfo, len(os))
	for i, o := range os {
		out[i] = ObserverInfo{At: o.At, Target: o.Target, Calls: o.Calls, Running: o.Running}
	}
	return out
}

// Observe returns a copy of an immutable root die, observed as [ObserveMut]
// observes a mutable die. An immutable die doesn't change, so its observers
// are called within the dies derived from it that do, such as within
// [DieOf.DieStamp].
//
// It panics on a die within another, or a jig, whose copy would be detached
// from what it is within: observe a part of an immutable root within a stamp
// of the root, root.DieStamp(func(m M) { ObserveMut(m.Status(), fn) }).
func Observe[D stampable[M], M MutableDie](d D, fn func(m M, c Change[D])) D {
	r := mustRef(d)
	switch {
	case len(r.At) > 0:
		panic(core.Errorf("die: Observe on an immutable die at %s would observe a detached copy; observe it within a stamp of its root, as a mutable die", r.At))
	case r.H.View != nil:
		panic(core.Errorf("die: Observe on an immutable jig would observe a detached copy; observe the jig's source, or a mutable jig"))
	}
	h := core.Must(r.CopyOf(false))
	observed := dies.Wrap[D](h, nil)
	observe[D, M](r.T, h, nil, fn)
	return observed
}

// ObserveMut observes a mutable die: fn is called after each mutation that
// changes its value, with the die, mutable, as the mutation left it, and the
// change, as immutable dies. It is called on this die and the dies derived
// from it. A die within another, such as m.Status(), shares its root's state,
// so it observes that part of the root.
func ObserveMut[M readable[D], D ImmutableDie](m M, fn func(m M, c Change[D])) {
	r := mustRef(m)
	observe[D, M](r.T, r.H, r.At, fn)
}

// ObserveLocation observes a location, a mutable die or a handle of one, as
// [ObserveAt] does of the die the location is within. It is registered at the
// location itself, so a copy of any die with the location in it keeps it.
func ObserveLocation[L interface {
	Located
	DieReadOnly() LI
}, LI any](l L, fn func(l L, c Change[LI])) {
	h, at, move := mover(l)
	observeAt(h, at, at, move, fn)
}

// ObserveAt observes a mutable die at target, a location within it: a mutable
// die within it, or a handle of its state. fn is called with the target, within
// the die as a mutation left it, and the change, as the target's DieReadOnly
// has it. It panics if the target isn't within the die.
//
// A target of every element of a list map, of its AtEach, is observed in each
// of them: fn is called once for each element's that a mutation changes, adds
// or removes, matched by the elements' keys, those changed or added in list
// order and then those removed. The die may be of every element too: it is
// observed on each, so a copy of one element keeps the observer, as of that
// element.
func ObserveAt[L interface {
	Located
	DieReadOnly() LI
}, LI any](m MutableDie, target L, fn func(l L, c Change[LI])) {
	h, at := dies.MustStateOf(m)
	full, move := locate(h, target)
	if !core.HasPrefix(full, at) {
		panic(core.Errorf("die: the target of an observer, %s, isn't within the die it is observed on, at %s", full, at))
	}
	observeAt(h, at, full, move, fn)
}

// observeAt registers at a location of a holder an observer of another at or
// below it, which move returns at a location of any holder: the die, a copy of
// it, or its frozen states, which are only read.
func observeAt[L interface{ DieReadOnly() LI }, LI any](h *core.Holder, at, target Path, move func(h *core.Holder, at Path) any, fn func(l L, c Change[LI])) {
	core.Check(h.Observe(&core.Observer{
		At:     at,
		Target: target,
		Read:   func(h *core.Holder, target Path) (reflect.Value, error) { return h.ValueAt(target) },
		Fn: func(h *core.Holder, target Path, d core.Delta) error {
			on := func(h *core.Holder) L { return move(h, target).(L) }
			fn(on(h), Change[LI]{Before: on(d.Was).DieReadOnly(), After: on(d.Now).DieReadOnly()})
			return nil
		},
	}))
}

// locate returns the location of the target of an observer of a die of h, and
// a function that returns the target at a location of another holder.
func locate(h *core.Holder, target Located) (Path, func(h *core.Holder, at Path) any) {
	th, at, move := mover(target)
	if th != h {
		if t := th.Base.Type(); t != h.Base.Type() {
			panic(core.Errorf("die: the target of an observer is within %s, not %s", t, h.Base.Type()))
		}
		panic(core.Errorf("die: the target of an observer, %s, is within another %s", at, h.Base.Type()))
	}
	return at, move
}

// observe registers an observer of the die at a location on its holder.
func observe[D ImmutableDie, M MutableDie](t reflect.Type, h *core.Holder, at Path, fn func(m M, c Change[D])) {
	core.Check(h.Observe(&core.Observer{
		At:     at,
		Target: at,
		Read: func(h *core.Holder, at Path) (reflect.Value, error) {
			return refs.Ref{H: h, At: at, T: t}.Value()
		},
		Fn: func(h *core.Holder, at Path, d core.Delta) error {
			fn(dies.Wrap[M](h, at), Change[D]{Before: dies.Wrap[D](d.Was, at), After: dies.Wrap[D](d.Now, at)})
			return nil
		},
	}))
}

func init() {
	// the engine makes an immutable die of a mutable root with it, for the
	// frozen state an observer's change holds
	core.ReadOnly = func(d any) any {
		if m, ok := d.(MutableDie); ok {
			r := mustRef(m)
			t := typesOf(m).other
			return dies.New(t, r.H, r.At)
		}
		return d
	}
}
