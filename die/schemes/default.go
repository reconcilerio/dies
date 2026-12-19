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

package schemes

import (
	"fmt"
	"sync"
)

// The default composite scheme has the kinds of every die package a program
// imports: each registers its builder as it is initialized, and the default
// is built of them when it is first used. A package imported only for its
// registration is imported blank:
//
//	import _ "reconciler.io/dies/apis/v2/apps/v1"
//
// A program that needs a scheme of only some kinds, such as a test, or whose
// imports register the same kind as different types, such as two libraries'
// dies of a custom resource, makes a composite of its own, with
// [NewComposite] and a builder's AddToComposite. The default's versions of a
// group are in the order their packages are initialized, not of priority;
// the client always names a version, so it doesn't depend on them.

// Register registers a die package's builder for the default composite
// scheme. Generated die packages call it as they are initialized. A builder
// registered after the default is built is added to it. It returns true, so
// that a package variable can call it.
func Register(b Builder) bool {
	defaults.register(b)
	return true
}

// Default returns the default composite scheme, of the kinds of every die
// package imported, built when it is first used. It panics if two packages
// register a kind as different types; [DefaultE] returns the error instead.
func Default() *Composite {
	cs, err := DefaultE()
	if err != nil {
		panic(err)
	}
	return cs
}

// DefaultE is [Default], returning an error rather than panicking.
func DefaultE() (*Composite, error) { return defaults.composite() }

var defaults = &registry{}

// registry is a list of builders, and the composite built of them.
type registry struct {
	mu       sync.Mutex
	builders []Builder
	built    bool
	cs       *Composite
	err      error
}

func (r *registry) register(b Builder) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.builders = append(r.builders, b)
	if r.built && r.err == nil {
		r.err = addTo(r.cs, b)
	}
}

// composite returns the composite of the builders, built once.
func (r *registry) composite() (*Composite, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.built {
		r.built = true
		r.cs = NewComposite()
		for _, b := range r.builders {
			if r.err = addTo(r.cs, b); r.err != nil {
				break
			}
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	return r.cs, nil
}

// addTo adds a builder's kinds to a composite, returning as an error the
// panic of a scheme that has a kind as another type.
func addTo(cs *Composite, b Builder) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("schemes: the default composite scheme can't have the kinds of every die package imported: %v; two packages register a kind as different types, so make a composite of each's kinds instead, with NewComposite", p)
		}
	}()
	return b.AddToComposite(cs)
}
