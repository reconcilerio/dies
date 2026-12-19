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

package main

import (
	"fmt"
)

// Apply configurations. Every object die releases its intent as an apply
// configuration of its own type, a die.ApplyConfigurationOf, whose result,
// once a client has applied it, is a die of the same type, by methods of the
// object bases, base.DieObjectBase and base.DieObjectMutBase, which it
// embeds, so that the generator emits none:
//
//	ac := d.DieMustReleaseApplyConfiguration()
//	err := c.Apply(ctx, ac, client.FieldOwner("me"))
//	d = ac.MustApplied()
//
// Its mutable die feeds an apply configuration of any type, such as the
// fields a manager owns that client-go's Extract functions return, with
// DieFeedApplyConfiguration. The apply configuration types of the dies'
// types, such as client-go's, aren't aliased: a die is a better editor of
// intent, and die.ReleaseApplyConfigurationAs releases one for code that
// needs its type, such as a typed clientset.

// acFile is the file of the aliases of apply configuration types, which dies
// generated before had; it is removed.
const acFile = "zz_generated.dies.applyconfigurations.go"

// removeApplyConfigurations removes the aliases of apply configuration types
// a die package had, and fails for one that still asks for them.
func (pg *pkgGen) removeApplyConfigurations(dir string) error {
	if meta := pg.g.meta[pg.p.PkgPath]; meta != nil {
		if _, ok := findDieMarker(packageDoc(meta.p), "die:applyconfigurations"); ok {
			return fmt.Errorf("%s: +die:applyconfigurations is no longer supported: every object die releases a die.ApplyConfigurationOf its type, and die.ReleaseApplyConfigurationAs one of another type; remove the marker", pg.p.PkgPath)
		}
	}
	return removeFile(dir, acFile)
}
