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

package core

import (
	"maps"
	"reflect"
	"slices"
)

// op is the intent recorded at a node of the overlay.
type Op uint8

const (
	// opNone nodes only lead to deeper intent.
	opNone Op = iota
	// opSet replaces the value; deeper nodes apply on top of it.
	OpSet
	// opClear removes the value (nil, absent, list element removed); deeper
	// nodes apply to a new one. Val is what a list element starts from then,
	// which has its keys.
	OpClear
	// opEmpty sets a present, empty value ([] or {}).
	OpEmpty
)

// onode is a node of the intent overlay: a persistent tree keyed by wire
// path. Nodes are never modified after they are shared, so dies can share
// overlays freely and a write only copies the nodes along its path.
type Onode struct {
	Op  Op
	Val reflect.Value
	// Wire is the presence of a value set whole, as of a list an element of
	// which was written by index, or nil, of a value from Go, whose fields
	// follow the Go rule
	Wire *pnode
	// Present is that the value is there, as an empty one where it wasn't,
	// which is all that {} in a patch says: what it already has is kept
	Present bool
	// Extra is the fields its Go type doesn't have that are written to it, as
	// of a value it was replaced with, over those it has
	Extra map[string]any
	// Left is that a scope leaves the value out of the patch: see scopes.go
	Left bool
	// combined is that the intent is of a list that a jig combines from others,
	// which doesn't say what elements those had removed
	combined bool
	Kids     map[string]*Onode
	Steps    map[string]Step
	Order    []string
}

func (n *Onode) clone() *Onode {
	if n == nil {
		return &Onode{}
	}
	c := &Onode{Op: n.Op, Val: n.Val, Wire: n.Wire, Present: n.Present, Extra: n.Extra, Left: n.Left, combined: n.combined}
	if len(n.Order) > 0 {
		c.Kids = maps.Clone(n.Kids)
		c.Steps = maps.Clone(n.Steps)
		c.Order = slices.Clone(n.Order)
	}
	return c
}

func (n *Onode) kid(s Step) *Onode {
	if n == nil {
		return nil
	}
	return n.Kids[s.id()]
}

// setKid must only be called on a node that is not yet shared.
func (n *Onode) setKid(s Step, k *Onode) {
	id := s.id()
	if k == nil {
		if _, ok := n.Kids[id]; ok {
			delete(n.Kids, id)
			delete(n.Steps, id)
			n.Order = slices.DeleteFunc(n.Order, func(o string) bool { return o == id })
		}
		return
	}
	if n.Kids == nil {
		n.Kids, n.Steps = map[string]*Onode{}, map[string]Step{}
	}
	if _, ok := n.Kids[id]; !ok {
		n.Order = append(n.Order, id)
	}
	n.Kids[id], n.Steps[id] = k, s
}

// removes reports whether the node only removes its value.
func (n *Onode) removes() bool { return n.Op == OpClear && n.bare() }

// gone reports whether the node, which the step s is to, leaves nothing there:
// it removes its value, and what is within it, of a field, doesn't make it
// again. An element or a map's entry is made by any write within it.
func (n *Onode) gone(s Step) bool {
	return n.removes() || s.kind == stepField && n.Op == OpClear && !n.Val.IsValid() && !creates(n)
}

// bare reports whether the node says nothing of what is within its value.
func (n *Onode) bare() bool { return len(n.Order) == 0 && !n.Present && len(n.Extra) == 0 }

// idle reports whether the node has no intent, as when all that was within it
// was dropped.
func (n *Onode) idle() bool {
	if n.Op != opNone || n.Present || len(n.Extra) > 0 {
		return false
	}
	for _, k := range n.Kids {
		if !k.idle() {
			return false
		}
	}
	return true
}

// replaces reports whether the node replaces its whole value, as opposed to
// only carrying deeper intent.
func (n *Onode) replaces() bool { return n.Op != opNone && !n.removes() }

// with returns a copy of n with fn applied to a private copy of the node at p.
func with(n *Onode, p Path, fn func(*Onode) *Onode) *Onode {
	return withOf(nil, n, p, fn)
}

// withOf is [with] of the intent for a t. An element that is made is of its
// list's type, which isn't that of a step into an unstructured list by a jig,
// whose steps are of the jig's types. If t is nil, it is the step's.
func withOf(t reflect.Type, n *Onode, p Path, fn func(*Onode) *Onode) *Onode {
	c := n.clone()
	if len(p) == 0 {
		return fn(c)
	}
	if t != nil {
		t = TypeAt(t, p[:1])
	}
	k := withOf(t, n.kid(p[0]), p[1:], fn)
	if p[0].kind == stepKey && k != nil && k.Op == OpClear && len(k.Order) > 0 && !k.Val.IsValid() {
		// an element removed, then written within, is a new one with its key.
		// fn may have returned a node that is shared
		k = k.clone()
		if t == nil {
			k.Val = newElem(p[0].elemType(), p[0])
		} else {
			k.Val = newElem(t, p[0])
		}
	}
	c.setKid(p[0], k)
	return c
}

// wire returns the presence of the node's value, given that of the value
// below the overlay: that, unless the value was written whole or cleared, and
// then the presence it was written with, or nil, of the Go rule.
func (n *Onode) wire(below *pnode) *pnode {
	if n == nil || n.Op == opNone {
		return below
	}
	return n.Wire
}

func SetOp(o Op, v reflect.Value) func(*Onode) *Onode {
	return SetOpWire(o, v, nil)
}

// SetOpWire is [SetOp] of a value of known presence, which its encoding
// keeps, rather than following the Go rule.
func SetOpWire(o Op, v reflect.Value, w *pnode) func(*Onode) *Onode {
	return func(n *Onode) *Onode {
		n.Op, n.Val, n.Wire, n.Present, n.Extra, n.Left = o, v, w, false, nil, false
		n.Kids, n.Steps, n.Order = nil, nil, nil
		return n
	}
}

// addExtra writes fields that a value's Go type doesn't have.
func addExtra(extra map[string]any) func(*Onode) *Onode {
	return func(n *Onode) *Onode {
		all := maps.Clone(n.Extra)
		if all == nil {
			all = map[string]any{}
		}
		maps.Copy(all, extra)
		n.Extra = all
		return n
	}
}

// wired reports whether the node has what a Go value can't say, of a value set
// whole, of fields its Go type doesn't have, or that one is cleared, at any
// depth.
func (n *Onode) wired() bool {
	if n == nil {
		return false
	}
	if n.Wire != nil || len(n.Extra) > 0 || n.Op == OpClear {
		return true
	}
	for _, k := range n.Kids {
		if k.wired() {
			return true
		}
	}
	return false
}

func NodeAt(n *Onode, p Path) *Onode {
	for _, s := range p {
		n = n.kid(s)
	}
	return n
}

// Only keeps the intent at and below the given paths.
func Only(n *Onode, paths []Path) *Onode {
	var out *Onode
	for _, p := range paths {
		out = keep(out, n, p, false)
	}
	return out
}

// keep returns a copy of out with the intent of n at and below p. A path of
// every element is of those there's intent for, including ones removed. If whole,
// that within a value written whole is part of it, and isn't kept alone.
func keep(out, n *Onode, p Path, whole bool) *Onode {
	if n == nil {
		return out
	}
	if len(p) == 0 {
		return n
	}
	if whole && n.Op != opNone {
		return out
	}
	var c *Onode
	for _, id := range n.at(p[0]) {
		var was *Onode
		if out != nil {
			was = out.Kids[id]
		}
		k := keep(was, n.Kids[id], p[1:], whole)
		if k == nil {
			continue
		}
		if c == nil {
			c = out.clone()
		}
		c.setKid(n.Steps[id], k)
	}
	if c == nil {
		return out
	}
	return c
}

// Except drops the intent at and below the given paths.
func Except(n *Onode, paths []Path) *Onode {
	for _, p := range paths {
		if len(p) == 0 {
			return nil
		}
		n = drop(n, p, false)
	}
	return n
}

// drop returns a copy of n without the intent at and below p. If whole, that
// within a value written whole is part of it, and isn't dropped.
func drop(n *Onode, p Path, whole bool) *Onode {
	if n == nil || whole && n.Op != opNone {
		return n
	}
	var c *Onode
	for _, id := range n.at(p[0]) {
		was := n.Kids[id]
		var k *Onode
		if len(p) > 1 {
			k = drop(was, p[1:], whole)
		}
		if k == was {
			continue
		}
		if c == nil {
			c = n.clone()
		}
		c.setKid(c.Steps[id], k)
	}
	if c == nil {
		return n
	}
	return c
}

// at returns the ids of the kids a step is of, which are all of them, of a step
// of every element.
func (n *Onode) at(s Step) []string {
	if s.kind == stepEach {
		return n.Order
	}
	return []string{s.id()}
}
