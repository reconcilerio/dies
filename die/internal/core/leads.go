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

import "slices"

// Intent that the overlay has knows which keys lead to an element that was
// renamed: see renames.go. A jig records none of its own, and what is written
// within an element found by its index is part of the whole list, so a holder
// records those renames here, for the dies made of an element before.

// lead is a key that an element had, which leads to the one it has now.
type lead struct {
	// list is the location of the list, and key the id of the step of the key
	list Path
	key  string
	to   Step
}

func samePath(p, q Path) bool { return len(p) == len(q) && p.hasPrefix(q) }

// led returns a flat path with the keys that elements have now for those they
// had, where no other element has them. An exact step is as it is.
func (h *Holder) led(p Path) Path {
	if len(h.leads) == 0 {
		return p
	}
	out := p
	for i, s := range p {
		if s.kind != stepKey || s.exact {
			continue
		}
		at := slices.IndexFunc(h.leads, func(l lead) bool { return l.key == s.id() && samePath(l.list, out[:i]) })
		if at < 0 {
			continue
		}
		l, err := h.list(out[:i])
		if err != nil || !l.IsValid() {
			continue
		}
		has := hasElem(l)
		if to := h.leads[at].to; !has(s) && has(to) {
			if &out[0] == &p[0] {
				out = slices.Clone(p)
			}
			out[i] = to
		}
	}
	return out
}

// ledTo is [Holder.led] of a location at at+rel.
func (h *Holder) ledTo(at, rel Path) (Path, Path) {
	at, rel = Flat(at), Flat(rel)
	if len(h.leads) == 0 {
		return at, rel
	}
	full := h.led(at.join(rel))
	return full[:len(at):len(at)], full[len(at):]
}

// Led returns a location as [Path]s of the holder's intent have it: without
// inline steps, and by the keys that renamed elements have now.
func (h *Holder) Led(p Path) Path {
	p, _ = h.ledTo(p, nil)
	return p
}

// leadsAfter returns the holder's leads once the intent n, at and within p, is
// written: those of what it replaces or removes are dropped, and one is added
// of each element on the way to p that it renames.
func (h *Holder) leadsAfter(n *Onode, p Path) []lead {
	var out []lead
	for _, l := range h.leads {
		if !n.replacesLead(l) {
			out = append(out, l)
		}
	}
	for i, s := range p {
		if s.kind != stepKey {
			continue
		}
		k := NodeAt(n, p[:i+1])
		if k == nil || k.removes() {
			continue
		}
		now, same := s.keyOf(k)
		if same {
			continue
		}
		list, was := p[:i:i], p[:i+1]
		out = slices.DeleteFunc(out, func(l lead) bool {
			return samePath(l.list, list) && (l.key == s.id() || l.key == now.id())
		})
		for j, l := range out {
			switch {
			case samePath(l.list, list) && l.to.id() == s.id():
				out[j].to = now
			case l.list.hasPrefix(was):
				out[j].list = list.child(now).join(l.list[i+1:])
			}
		}
		out = append(out, lead{list: list, key: s.id(), to: now})
	}
	return out
}

// replacesLead reports whether intent replaces or removes the element that a
// key leads to, or what it's within.
func (n *Onode) replacesLead(l lead) bool {
	for _, s := range l.list {
		if n == nil {
			return false
		}
		if n.Op != opNone {
			return true
		}
		n = n.kid(s)
	}
	if n == nil {
		return false
	}
	k := n.kid(l.to)
	return n.Op != opNone || k != nil && k.removes()
}

// leadsOver returns the holder's leads once its overlay is another: those
// within an element found by its index are only of the list as it was written.
func (h *Holder) leadsOver(ov *Onode) []lead {
	if h.renaming != nil {
		return *h.renaming
	}
	if len(h.leads) == 0 || h.View != nil {
		return h.leads
	}
	return slices.DeleteFunc(slices.Clone(h.leads), func(l lead) bool {
		at := l.list[:l.list.indexed()]
		return NodeAt(h.Ov, at) != NodeAt(ov, at)
	})
}

// intentAt returns intent with only the node n, at p.
func intentAt(p Path, n *Onode) *Onode {
	return with(nil, p, func(*Onode) *Onode { return n })
}
