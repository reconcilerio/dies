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

import "sync/atomic"

// holders numbers the holders asked for their identity, from 1.
var holders atomic.Uint64

// lineage is a holder's identity, and the identity of the holder it was
// copied from, so that a tool, such as a debugger, can follow a die back
// through the dies it was made from. It holds no reference to the source,
// which may be collected.
type lineage struct {
	// id is the holder's identity, given as it's first asked for, so that
	// a holder nothing asks of costs nothing. 0 until then.
	id atomic.Uint64
	// source is the identity of the holder this one was copied from, 0 of
	// a root made from a value, and within where in it.
	source uint64
	within Path
}

// ID returns the holder's identity, unique within the process.
func (h *Holder) ID() uint64 {
	if id := h.lineage.id.Load(); id != 0 {
		return id
	}
	h.lineage.id.CompareAndSwap(0, holders.Add(1))
	return h.lineage.id.Load()
}

// Source returns the identity of the holder the holder was copied from, and
// where in it, or 0 of a holder copied from none.
func (h *Holder) Source() (uint64, Path) {
	return h.lineage.source, h.lineage.within
}

// DerivedFrom records the holder as made from src's die at within: a copy
// of it, or a view of it, as a jig is.
func (h *Holder) DerivedFrom(src *Holder, within Path) {
	h.lineage.source = src.ID()
	h.lineage.within = within
}
