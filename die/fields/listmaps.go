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

package fields

import (
	"iter"
	"reflect"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
)

// ListMap is the handle of a list of C elements, each identified by a key
// K, whose dies are CD, for generic code.
//
// A declared handle also has Map, Reduce, Filter, Find, Any and Every, which
// generic code calls as [MapSeq] and the like, with what All returns.
type ListMap[C, CD, K any] interface {
	base.LocatedAs[[]C]
	// Get returns a copy of the list, or nil when it is absent, as a whole
	// value, of the elements in list order.
	Get() []C
	// Len returns the number of elements.
	Len() int
	// At returns the element with key k. Reading a missing element returns
	// zero values; the first write creates it with its key fields set.
	At(k K) CD
	// Has reports whether an element with key k exists.
	Has(k K) bool
	// Lookup returns what At and Has do together: the die of the element with
	// key k, and whether it exists, as a map lookup's comma-ok does. An
	// element that doesn't exist reads as absent, and its die's first write
	// creates it.
	Lookup(k K) (CD, bool)
	// Keys returns the element keys in list order, with defaulted key fields
	// filled in.
	Keys() []K
	// All yields each element's key and attached die, in list order. Elements
	// can be removed while ranging.
	All() iter.Seq2[K, CD]
}

// ListMapMut is the handle of the list map of a mutable die, whose element
// dies, CDM, are mutable, for generic code. CD is the immutable die of an
// element, which an observer's change has.
type ListMapMut[C, CD, CDM, K any] interface {
	ListMap[C, CDM, K]
	// Remove removes the element with key k.
	Remove(k K)
	// Set sets the element with c's key to c: it is appended if the list
	// doesn't have one, and replaced if it does, as intent, as Replace
	// replaces a list: what differs is written, field by field, so fields c
	// doesn't have are cleared, and nothing is written if they're the same.
	// The element is a copy of c, so later changes to c aren't seen here.
	//
	//	d.Spec().Containers().Set(corev1.Container{Name: "app", Image: "app:2"})
	Set(c C)
	// Clear removes the list: null in patches.
	Clear()
	// Empty sets the list to present and empty: [] in patches.
	Empty()
	// Replace replaces the list with a copy of src's, of a die or handle of
	// any root, or removes it, as Clear does, when src is absent. It records
	// the diff as intent, as writes of each change would: elements src doesn't
	// have are removed, its new elements are set, and those of both are diffed
	// by field. The list is a copy, so later writes to src aren't seen here.
	//
	//	current.Status().Conditions().Replace(desired.Status().Conditions())
	Replace(src base.LocatedAs[[]C])
	// DieObserveEach observes each element of the list: after each mutation
	// of the list, fn is called once for each element it changed, added or
	// removed, with the element's die, mutable, and the element's change, as
	// immutable dies of the element as the observer last saw it and now, so
	// the elements come matched by key. Changed and added elements are called
	// in list order, then removed ones, in the order they were. The die of an
	// element that was absent, or is, reads as absent, so base.Has tells an
	// added or removed element; writing through a removed element's die adds
	// it again.
	//
	// It is an observer of the list, as die.ObserveAt registers one: it is
	// kept by the dies derived from the die, cascades, settles and is held
	// within an atomic stamp, as other observers are. An element's die reads
	// it as it is, which another element's observer may have changed since the
	// change, as the observer is then called again.
	//
	// The list of an immutable die is observed within a stamp of its root, as
	// a die within one is.
	DieObserveEach(fn func(e CDM, c base.Change[CD]))
}

// ListMapBase is the base of a [ListMap].
type ListMapBase struct{ listState }

// ListMapMutBase is the base of a [ListMapMut].
type ListMapMutBase struct{ ListMapBase }

// ListMapOf returns the base of the handle of a list-map field of a die.
func ListMapOf(d any, t *Table, i int) ListMapBase { return ListMapBase{listOf(d, t, i)} }

// ListMapMutOf returns the base of the handle of a list-map field of a
// mutable die.
func ListMapMutOf(d any, t *Table, i int) ListMapMutBase {
	return ListMapMutBase{ListMapOf(d, t, i)}
}

// Clear removes the list: null in patches.
func (l *ListMapMutBase) Clear() { l.write(nil, core.OpClear, false) }

// Empty sets the list to present and empty: [] in patches.
func (l *ListMapMutBase) Empty() { l.write(nil, core.OpEmpty, true) }

func (l *ListMapBase) step(key []any) core.Step {
	return core.KeyStep(l.elem(), l.f.fd.Keys, key)
}

// ListMapValue returns a copy of a list map, as a slice of its elements'
// type, which is nil when it is absent.
func ListMapValue(l *ListMapBase) any { return l.value() }

// ListMapKeyed returns a copy of a list map, as [ListMapValue] does, with the
// elements' unset key fields defaulted.
func ListMapKeyed(l *ListMapBase) any {
	v := core.Must(l.h.ValueAt(l.at))
	out := reflect.MakeSlice(reflect.SliceOf(l.elem()), v.Len(), v.Len())
	for i := range v.Len() {
		out.Index(i).Set(core.WithKeyDefaults(v.Index(i), l.f.fd.Keys))
	}
	return out.Interface()
}

// ElemByKey makes to, a new die, the die of the element with a key, given as
// the values of its key fields.
func ElemByKey(l *ListMapBase, to any, key ...any) {
	core.SetState(to, l.h, core.ChildPath(l.at, l.step(key)))
}

// HasKey reports whether a list map has an element with a key.
func HasKey(l *ListMapBase, key ...any) bool {
	list := core.Must(l.h.ValueAt(l.at))
	return core.Must(core.FindElem(list, l.step(key))) >= 0
}

// RemoveKey removes the element of a list map with a key.
func RemoveKey(l *ListMapMutBase, key ...any) {
	l.write(base.Path{l.step(key)}, core.OpClear, false)
}

// SetByKey sets the element of a list map with the key of what c points to.
func SetByKey(l *ListMapMutBase, c any) {
	v := core.DeepCopy(reflect.ValueOf(c).Elem())
	core.Check(core.CheckKeys(v))
	core.Check(core.ReplaceValueAt(l.h, l.at, base.Path{core.KeyStepOf(l.elem(), l.f.fd.Keys, v)}, true, v))
}

// ReplaceListMap replaces a list map with a copy of src's.
func ReplaceListMap(l *ListMapMutBase, src base.Located) {
	core.Check(core.ReplaceAt(l.h, l.at, nil, src))
}

// ElemChange is a change to an element of a list map.
type ElemChange struct {
	h, was, now *core.Holder
	at          base.Path
}

// To makes elem, a new mutable die, the element's, and before and after, new
// immutable dies, the element's as it was and is.
func (c ElemChange) To(elem, before, after any) {
	core.SetState(before, c.was, c.at)
	core.SetState(after, c.now, c.at)
	core.SetState(elem, c.h, c.at)
}

// ObserveElems observes each element of a list map.
func ObserveElems(l *ListMapMutBase, fn func(ElemChange)) {
	elem, keys := l.elem(), l.f.fd.Keys
	core.Check(l.h.Observe(&core.Observer{
		At:     l.at,
		Target: l.at,
		Read:   func(h *core.Holder, at core.Path) (reflect.Value, error) { return h.ValueAt(at) },
		Fn: func(h *core.Holder, at core.Path, d core.Delta) error {
			was, wasOrder := byKey(elem, keys, d.Before)
			now, order := byKey(elem, keys, d.After)
			call := func(s core.Step) {
				fn(ElemChange{h: h, was: d.Was, now: d.Now, at: core.ChildPath(at, s)})
			}
			for _, s := range order {
				if b, had := was[core.StepID(s)]; had && reflect.DeepEqual(now[core.StepID(s)], b) {
					continue
				}
				call(s)
			}
			for _, s := range wasOrder {
				if _, has := now[core.StepID(s)]; !has {
					call(s)
				}
			}
			return nil
		},
	}))
}

// byKey returns the elements of a value of a list map by the ids of their
// steps, with the steps in list order.
func byKey(elem reflect.Type, keys []string, v reflect.Value) (map[string]any, []core.Step) {
	for v.IsValid() && (v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer) && !v.IsNil() {
		v = v.Elem()
	}
	out := map[string]any{}
	var order []core.Step
	if !v.IsValid() || v.Kind() != reflect.Slice {
		return out, order
	}
	for i := range v.Len() {
		s := core.KeyStepOf(elem, keys, v.Index(i))
		out[core.StepID(s)] = v.Index(i).Interface()
		order = append(order, s)
	}
	return out, order
}
