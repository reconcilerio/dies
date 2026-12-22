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

package die

import (
	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/refs"
)

// StampE is an immutable die's DieStamp for a fn that can fail, such as a
// client reading into the die: it passes fn a mutable copy of the die, and
// returns an immutable die of the copy, as fn left it, with fn's error.
//
//	current, err := die.StampE(DeploymentBlank, func(m *DeploymentDieMut) error {
//		return c.Get(ctx, key, m)
//	})
func StampE[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]](d D, fn func(m M) error) (D, error) {
	return base.StampE(d, fn)
}

// StampMutE is a mutable die's DieStamp for a fn that can fail: it passes fn
// the die itself, and returns it, as fn left it, with fn's error. What fn
// wrote before it failed is kept; DieStampAtomic rolls it back.
func StampMutE[M MutableDie](m M, fn func(m M) error) (M, error) {
	return base.StampMutE(m, fn)
}

// StampValue passes fn a pointer to a copy of a mutable die's Go value, and
// records what fn changes as intent, as writes through the die's accessors
// would, panicking as they do if the die can't hold it. The value's type is
// the die's, so fn's is checked against it:
//
//	die.StampValue(d, func(r *appsv1.Deployment) {
//		r.Spec.Paused = true
//	})
//
// Writing through the die, within its DieStamp, records intent as it is
// written; StampValue suits code written for the Go type.
func StampValue[T any](d interface {
	MutableDie
	LocatedAs[T]
}, fn func(r *T)) {
	r, ok := refs.Of(d)
	if !ok {
		panic(core.Errorf("die: %T is not a die", d))
	}
	core.Check(r.Stamp(func(p any) { fn(p.(*T)) }))
}
