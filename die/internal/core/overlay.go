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
	Wire  *pnode
	Kids  map[string]*Onode
	Steps map[string]Step
	Order []string
}

func (n *Onode) clone() *Onode {
	if n == nil {
		return &Onode{}
	}
	c := &Onode{Op: n.Op, Val: n.Val, Wire: n.Wire}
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
func (n *Onode) removes() bool { return n.Op == OpClear && len(n.Order) == 0 }

// replaces reports whether the node replaces its whole value, as opposed to
// only carrying deeper intent.
func (n *Onode) replaces() bool { return n.Op != opNone && !n.removes() }

// with returns a copy of n with fn applied to a private copy of the node at p.
func with(n *Onode, p Path, fn func(*Onode) *Onode) *Onode {
	c := n.clone()
	if len(p) == 0 {
		return fn(c)
	}
	k := with(n.kid(p[0]), p[1:], fn)
	if p[0].kind == stepKey && k != nil && k.Op == OpClear && len(k.Order) > 0 && !k.Val.IsValid() {
		// an element removed, then written within, is a new one with its key.
		// fn may have returned a node that is shared
		k = k.clone()
		k.Val = newElem(p[0].elemType(), p[0])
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
		n.Op, n.Val, n.Wire = o, v, w
		n.Kids, n.Steps, n.Order = nil, nil, nil
		return n
	}
}

func NodeAt(n *Onode, p Path) *Onode {
	for _, s := range p {
		n = n.kid(s)
	}
	return n
}

// matching returns the paths of a node's intent that p matches: p itself, if
// it isn't of every element, and otherwise those of the elements there's
// intent for, including ones removed.
func (n *Onode) matching(p Path) []Path {
	k := p.each()
	if k < 0 {
		return []Path{p}
	}
	at := NodeAt(n, p[:k])
	if at == nil {
		return nil
	}
	var out []Path
	for _, id := range at.Order {
		for _, rest := range at.Kids[id].matching(p[k+1:]) {
			out = append(out, p[:k].child(at.Steps[id]).join(rest))
		}
	}
	return out
}

func (n *Onode) matchingAll(paths []Path) []Path {
	var out []Path
	for _, p := range paths {
		out = append(out, n.matching(p)...)
	}
	return out
}

// only keeps the intent at and below the given paths.
func Only(n *Onode, paths []Path) *Onode {
	var out *Onode
	for _, p := range n.matchingAll(paths) {
		if k := NodeAt(n, p); k != nil {
			out = with(out, p, func(*Onode) *Onode { return k })
		}
	}
	return out
}

// except drops the intent at and below the given paths.
func Except(n *Onode, paths []Path) *Onode {
	for _, p := range n.matchingAll(paths) {
		if len(p) == 0 {
			return nil
		}
		if NodeAt(n, p) == nil {
			continue
		}
		last := p[len(p)-1]
		n = with(n, p[:len(p)-1], func(c *Onode) *Onode {
			c.setKid(last, nil)
			return c
		})
	}
	return n
}
