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

// Package lists has lists of objects, as Kubernetes lists are: the results
// of queries, of dies or of any other type of object.
package lists

import (
	"encoding/json"
	"reflect"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"reconciler.io/dies/v2/die/base"
)

// List is a list of objects of type D, as a Kubernetes list is: type and list
// metadata, and items. A list is a query's result, read rather than patched,
// so unlike an object it has no die: it is a plain list of whatever its items
// are. A list of immutable dies, of mutable dies, or of a Go type is a List
// of that item type. Die packages name their kinds' lists of each category of
// die, and register them in their schemes:
//
//	type DeploymentListDie = lists.List[*DeploymentDie]
//	type DeploymentListDieMut = lists.List[*DeploymentDieMut]
//
// Libraries that fill and read lists by reflecting on their Items, such as
// apimachinery's meta.SetList and meta.ExtractList, which controller-runtime's
// cache and fake client use, take it as they take any list. It decodes from
// JSON whatever its items are, immutable dies included, which decode as their
// mutable dies do.
type List[D runtime.Object] struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []D `json:"items"`
}

// DieList is a list of any type, as the Kubernetes list interfaces see a
// list: meta.ExtractList and meta.EachListItem read its items. [DieListOf] has
// them typed, for generic code.
type DieList interface {
	runtime.Object
	metav1.ListInterface
	metav1.ListMetaAccessor
}

// DieListOf is a list of D items, for generic code.
type DieListOf[D runtime.Object] interface {
	DieList
	Metadata() *metav1.ListMeta
	DieItems() []D
	DieCopy() List[D]
}

// NewList returns a list of a kind, with items.
func NewList[D runtime.Object](apiVersion, kind string, items ...D) List[D] {
	return List[D]{TypeMeta: metav1.TypeMeta{APIVersion: apiVersion, Kind: kind}, Items: items}
}

// Metadata returns the list's metadata, its own: a list isn't a die, so its
// metadata is changed in place, as its items are.
func (l *List[D]) Metadata() *metav1.ListMeta { return &l.ListMeta }

// DieItems returns the list's items, the items themselves, not copies.
func (l *List[D]) DieItems() []D { return l.Items }

// DieCopy returns a copy of the list, with its items copied, each by its
// DeepCopyObject, which a die's and a Go type's return as their own type.
func (l *List[D]) DieCopy() List[D] {
	out := List[D]{TypeMeta: l.TypeMeta}
	l.DeepCopyInto(&out.ListMeta)
	if l.Items != nil {
		out.Items = make([]D, len(l.Items))
		for i, item := range l.Items {
			if !reflect.ValueOf(item).IsNil() {
				out.Items[i] = item.DeepCopyObject().(D)
			}
		}
	}
	return out
}

// DeepCopy returns a copy of the list, with its items copied.
func (l *List[D]) DeepCopy() *List[D] {
	out := l.DieCopy()
	return &out
}

// DeepCopyObject returns a copy of the list, with its items copied.
func (l *List[D]) DeepCopyObject() runtime.Object { return l.DeepCopy() }

// UnmarshalJSON decodes a list, each of its items as the item's type
// decodes: an immutable die as its mutable die does, which it then is an
// immutable copy of.
func (l *List[D]) UnmarshalJSON(data []byte) error {
	var raw struct {
		metav1.TypeMeta `json:",inline"`
		metav1.ListMeta `json:"metadata,omitempty"`
		Items           []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var items []D
	if raw.Items != nil {
		items = make([]D, len(raw.Items))
		for i, r := range raw.Items {
			item, err := decodeItem[D](r)
			if err != nil {
				return err
			}
			items[i] = item
		}
	}
	l.TypeMeta, l.ListMeta, l.Items = raw.TypeMeta, raw.ListMeta, items
	return nil
}

// decodeItem decodes a list's item, as a new value of its type.
func decodeItem[D any](data []byte) (D, error) {
	var zero D
	if string(data) == "null" {
		return zero, nil
	}
	t := reflect.TypeFor[D]()
	if t.Kind() != reflect.Pointer {
		err := json.Unmarshal(data, &zero)
		return zero, err
	}
	v := reflect.New(t.Elem()).Interface()
	if d, ok := v.(base.ImmutableDie); ok {
		out, err := base.UnmarshalImmutable(d, data)
		if err != nil {
			return zero, err
		}
		return out.(D), nil
	}
	if err := json.Unmarshal(data, v); err != nil {
		return zero, err
	}
	return v.(D), nil
}
