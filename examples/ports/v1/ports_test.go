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
	"fmt"
	"slices"
	"strings"
	"testing"

	portsv1 "reconciler.io/dies/examples/ports/v1"
	"reconciler.io/dies/v2/die"
)

// Each list map of one type is keyed by its own keys.
func TestListsOfOneTypeByOtherKeys(t *testing.T) {
	d := portsv1.ServiceSpecDieBlank.DieMutable()
	named, numbered, endpoints, zoned := d.Named(), d.Numbered(), d.Endpoints(), d.Zoned()
	is[*portsv1.PortDieListMapByNameMut](named)
	is[*portsv1.PortDieListMapByNumberMut](numbered)
	is[*portsv1.EndpointDieListMapMut](endpoints)
	is[*portsv1.PortDieListMapByNameZoneMut](zoned)

	// only the keys of the list an element is in are read only
	named.At("web").Number().Set(80)
	numbered.At(443).Name().Set("tls")
	endpoints.At(portsv1.EndpointDieKey{Number: 53, Protocol: "UDP"}).Name().Set("dns")
	zoned.At(portsv1.PortDieKeyByNameZone{Name: "web", Zone: "a"}).Protocol().Set("TCP")
	is[*die.StringValue](named.At("web").Name())
	is[*die.Int32Value](numbered.At(443).Number())
	is[*die.Int32Value](endpoints.At(portsv1.EndpointDieKey{Number: 53, Protocol: "UDP"}).Number())
	is[*die.StringValue](zoned.At(portsv1.PortDieKeyByNameZone{Name: "web", Zone: "a"}).Zone())
	func() {
		defer func() {
			if r := fmt.Sprint(recover()); !strings.Contains(r, "found by its number") {
				t.Errorf("writing a key panicked with %v", r)
			}
		}()
		numbered.At(443).DieMut().Number().Set(444)
	}()
	numbered.At(443).DieMut().Name().Set("https")

	// an element taken from one list goes by the other's key in it
	numbered.Set(named.Remove("web"))
	if got := numbered.Keys(); !slices.Equal(got, []int32{443, 80}) || numbered.At(80).Name().Get() != "web" || named.Len() != 0 {
		t.Errorf("numbered %+v, named %+v", numbered.Get(), named.Get())
	}
	const want = `{"endpoints":[{"name":"dns","number":53,"protocol":"UDP"}],` +
		`"numbered":[{"name":"https","number":443},{"name":"web","number":80}],` +
		`"zoned":[{"name":"web","protocol":"TCP","zone":"a"}]}`
	if got := string(die.MustReleaseJSON(d)); got != want {
		t.Errorf("released %s, want %s", got, want)
	}
}

// is checks, as it compiles, that a value has a type.
func is[T any](T) {}
