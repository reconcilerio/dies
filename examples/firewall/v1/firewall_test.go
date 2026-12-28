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

package v1_test

import (
	"testing"

	firewallv1 "reconciler.io/dies/examples/firewall/v1"
	portsv1 "reconciler.io/dies/examples/ports/v1"
	"reconciler.io/dies/v2/die"
)

// The list maps of another package's type are that package's, of keys it lists
// it by, and otherwise this one's, by the names it gives them, or their keys.
func TestListsOfAnotherPackagesType(t *testing.T) {
	d := firewallv1.RuleSpecDieBlank.DieMutable()
	is[*firewallv1.ZoneDieListMapMut](d.Zones())
	is[*portsv1.PortDieListMapByNameMut](d.Open())
	is[*firewallv1.PortDieListMapByProtocolNumberMut](d.Limited())

	d.Zones().At("a").Name().Set("web")
	d.Open().At("tls").Number().Set(443)
	d.Limited().At(firewallv1.PortDieKeyByProtocolNumber{Protocol: "UDP", Number: 53}).Name().Set("dns")
	const want = `{"limited":[{"name":"dns","number":53,"protocol":"UDP"}],"open":[{"name":"tls","number":443}],"zones":[{"name":"web","zone":"a"}]}`
	if got := string(die.MustReleaseJSON(d)); got != want {
		t.Errorf("released %s, want %s", got, want)
	}
}

// is checks, as it compiles, that a value has a type.
func is[T any](T) {}
