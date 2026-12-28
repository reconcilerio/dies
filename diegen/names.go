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
	"go/types"
	"strings"
)

// A die package has the names of an upstream API package, as aliases, beside
// those generated here. So that neither is taken for the other, nor collides
// with it, each generated name is the API type's, then Die, then its role, if
// it isn't the die itself, then By and the keys that tell it from another of
// the role, and Mut if it's of a mutable die: PodDieMut, PodDieBlank,
// PullPolicyDieValue or PortDieListMapByName. What follows Die is only ever the
// generator's, so a value of a type Extra, ExtraDieValue, isn't the die of a
// type ExtraValue, ExtraValueDie.
//
// The exceptions are the names that upstream API packages have too:
// SchemeGroupVersion, SchemeBuilder, AddToScheme and addKnownTypes. The die
// API's own handle types, such as die.StringValue, are named by their role
// alone, as their package says they're of dies.

const (
	dieSuffix = "Die"
	mutSuffix = "Mut"
)

// The roles of the names that aren't dies.
const (
	roleBlank    = "Blank"
	roleFields   = "Fields"
	roleValue    = "Value"
	roleOptional = "Optional"
	roleItems    = "Items"
	roleMap      = "Map"
	roleListMap  = "ListMap"
	roleElem     = "Elem"
	roleKey      = "Key"
)

// annotatedName is the variable that registers the package's markers.
const annotatedName = "dieAnnotated"

// dieTypeName returns the name of a type's die, and mutName of a die's or
// handle's mutable one.
func dieTypeName(name string) string { return name + dieSuffix }
func mutName(name string) string     { return name + mutSuffix }

// roleName returns the name of what has a role for a type, or for a name that
// stands for one.
func roleName(name, role string) string { return dieTypeName(name) + role }

// blankName returns the name of a type's blank die, and fieldsName of its field
// table, which isn't exported.
func blankName(name string) string  { return roleName(name, roleBlank) }
func fieldsName(name string) string { return roleName(lowerFirst(name), roleFields) }

// newName returns the name of the constructor of a list of dies, given the
// list's: NewPodListDie, of PodListDie.
func newName(list string) string { return "New" + list }

// leafRole returns the role of a leaf's handle, or of a pointer leaf's.
func leafRole(optional bool) string {
	if optional {
		return roleOptional
	}
	return roleValue
}

// leafName returns the first choice of name for the handle type of a leaf.
func leafName(t types.Type, optional bool) string {
	return roleName(elemName(t), leafRole(optional))
}

// mapName returns the first choice of name for the handle type of a map: of its
// element, and of its key unless that is a string.
func mapName(key, elem types.Type) string {
	name := roleName(elemName(elem), roleMap)
	if !isString(key) {
		name += "By" + elemName(key)
	}
	return name
}

// listMapName returns the name of the list map of a type, or of the name a
// marker gives it, with what tells it from the type's others, if any.
func listMapName(name, by string) string { return roleName(name, roleListMap) + by }

// listMapBy returns what the keys add to the name of a list map.
func listMapBy(keys []string) string {
	by := "By"
	for _, k := range keys {
		by += upperFirst(k)
	}
	return by
}

// isListMap reports whether a handle type is a list map, by its name.
func isListMap(handle string) bool { return strings.Contains(handle, dieSuffix+roleListMap) }

// ofListMap returns the name of another role of a list map's, given the
// immutable list map's.
func ofListMap(listMap, role string) string {
	of := dieSuffix + roleListMap
	i := strings.LastIndex(listMap, of)
	return listMap[:i] + dieSuffix + role + listMap[i+len(of):]
}

// elemType returns the name of the type of a mutable list map's elements, given
// the immutable list map's: ContainerDieElemMut, of ContainerDieListMap.
func elemType(listMap string) string { return mutName(ofListMap(listMap, roleElem)) }

// keyType returns the name of the key struct of a list map of several keys, given
// the immutable list map's: ContainerPortDieKey, of ContainerPortDieListMap, or
// PortDieKeyByNameProtocol, of PortDieListMapByNameProtocol.
func keyType(listMap string) string { return ofListMap(listMap, roleKey) }

// elemDie returns the name of the field of an element's type that is its die:
// containerDieElem, of ContainerDieElemMut.
func elemDie(elem string) string { return lowerFirst(strings.TrimSuffix(elem, mutSuffix)) }
