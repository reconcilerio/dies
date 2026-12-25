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

import "reflect"

// Take removes the element of a list map at p, whose last step is its key, and
// returns a holder of its own of it as it was: its value below the intent, its
// presence, and the intent within it, so that [Holder.Put] of it as it is
// leaves the list as if it was never removed. It returns nil of an element the
// list doesn't have.
func (h *Holder) Take(at, rel Path) (*Holder, error) {
	at, rel = Flat(at), Flat(rel)
	full := at.join(rel)
	has, err := h.Has(full)
	if err != nil {
		return nil, err
	}
	var out *Holder
	if has {
		if out, err = h.apart(full); err != nil {
			return nil, err
		}
	}
	_, err = h.Write(at, rel, SetOp(OpClear, reflect.Value{}), false)
	return out, err
}

// apart returns a mutable holder of its own of the element at p.
func (h *Holder) apart(p Path) (*Holder, error) {
	if out, _, err := h.ownElement(p); err != nil || out != nil {
		return out, err
	}
	if h.View != nil {
		if src, at, home := h.View.origin(p); src != nil {
			out, err := src.apart(at)
			if out != nil {
				out.home = home
			}
			return out, err
		} else if home != nil {
			v, err := h.ValueAt(p)
			if err != nil {
				return nil, err
			}
			return &Holder{Base: v, Wire: h.presence(p), Mutable: true, home: home}, nil
		}
	}
	// a jig's element, or one within a list without keys, whose intent isn't
	// its own: its value, with its presence
	v, err := h.ValueAt(p)
	if err != nil {
		return nil, err
	}
	return &Holder{Base: v, Wire: h.presence(p), Mutable: true}, nil
}

// ownElement returns a mutable holder of the element at p alone, and whether the
// list below the intent has it, or nil if its intent isn't the holder's own.
func (h *Holder) ownElement(p Path) (*Holder, bool, error) {
	list, s := p[:len(p)-1], p[len(p)-1]
	within, err := h.elements(list)
	if err != nil || within == nil {
		return nil, false, err
	}
	out, err := within(s)
	if err != nil {
		return nil, false, err
	}
	src, err := h.below(list)
	if err != nil {
		return nil, false, err
	}
	out.Mutable = true
	has := hasElem(src)(s)
	if !has {
		out.Base = newElem(TypeAt(h.Base.Type(), p), s)
	}
	return out, has, nil
}

// Put sets the element of the list map at `at` with src's key to a copy of
// src. If src is what the list has with that key below its intent, with intent
// of its own, that is the element's intent, as when it was taken from there;
// otherwise it is set as [ReplaceAt] sets it.
func (h *Holder) Put(at Path, keys []string, src Located) error {
	elem := TypeAt(h.Base.Type(), at).Elem()
	_, v, err := ReadLocated(src, elem)
	if err != nil {
		return err
	}
	if !v.IsValid() {
		return Errorf("die: setting an element of %s: there is no value at %s", at, src.DiePath())
	}
	s := KeyStepOf(elem, keys, v)
	full := at.child(s)
	if h.View != nil {
		return h.putBack(at, s, keys, src)
	}
	if sh, sp, ok := stateOf(src); ok && len(sp) == 0 && sh.View == nil && Deref(sh.Base.Type()) == Deref(elem) {
		is, has, err := h.ownElement(full)
		if err != nil {
			return err
		}
		if is != nil && (has || sh.Ov != nil) && reflect.DeepEqual(is.Base.Interface(), sh.Base.Interface()) && samePresence(is.Wire, sh.Wire) {
			_, err := h.replace(at, full, with(h.Ov, full, func(*Onode) *Onode { return sh.Ov }))
			return err
		}
	}
	return ReplaceAt(h, at, Path{s}, src)
}

// samePresence reports whether two values are of the same presence.
func samePresence(a, b *pnode) bool {
	return a == b || a != nil && b != nil && reflect.DeepEqual(a, b)
}

// origin returns the source list of the element at p of a jig, and, if the jig
// presents the element as it is, the source's holder and where it is there.
func (v *Viewing) origin(p Path) (*Holder, Path, Path) {
	b, rest, ok := v.within(p)
	if !ok || len(rest) == 0 && b.agg == nil {
		return nil, nil, nil
	}
	src, _ := v.Src.(HolderSource)
	switch {
	case b.agg != nil:
		if len(rest) != 1 {
			break
		}
		es, err := v.find(b, rest[0])
		if err != nil || len(es) != 1 {
			break
		}
		e := es[0]
		if e.member.Single {
			break
		}
		if e.detached != nil {
			return nil, nil, e.at
		}
		if e.view != nil || src.H == nil {
			return nil, nil, e.at[:len(e.at)-1]
		}
		return src.H, e.at, e.at[:len(e.at)-1]
	case b.tf == nil && src.H != nil:
		at := v.source(b, rest)
		return src.H, at, at[:len(at)-1]
	}
	return nil, nil, nil
}

// putBack is [Holder.Put] through a jig: of an element that was taken from one
// of its source lists, to that list.
func (h *Holder) putBack(at Path, s Step, keys []string, src Located) error {
	v := h.View
	full := at.child(s)
	sh, sp, ok := stateOf(src)
	if b, rest, in := v.within(at); ok && len(sp) == 0 && in {
		hs, _ := v.Src.(HolderSource)
		switch {
		case hs.H != nil && b.agg == nil && b.tf == nil:
			if err := hs.H.Put(v.source(b, rest), keys, src); err != nil {
				return err
			}
			return h.Notify(full)
		case hs.H != nil && b.agg != nil && sh.home != nil:
			for _, m := range v.lists(b, false) {
				list := v.At.join(m.Src)
				has, err := h.Has(full)
				if err != nil {
					return err
				}
				if !has && samePath(list, sh.home) && len(v.Src.listKeys(list, keys)) > 0 {
					if err := hs.H.Put(list, keys, src); err != nil {
						return err
					}
					return h.Notify(full)
				}
			}
		}
		v.home = sh.home
		defer func() { v.home = nil }()
	}
	return ReplaceAt(h, at, Path{s}, src)
}
