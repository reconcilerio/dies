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

package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/strategicpatch"

	"reconciler.io/dies/v2/die"
)

// Patches made by comparing an object as it was with the object as it is
// to be, of any type: a die, a Go type or an unstructured object. A die's
// [Intent] is often the better patch, of only what was written to it; these
// are of whatever differs, as controller-runtime's are.

// MergeFrom returns a JSON merge patch of the differences between an object
// as it was and as it is to be:
//
//	patched, err := deployments.Patch(ctx, client.KeyOf(d), client.MergeFrom(d, changed), client.OptimisticLockOf(d))
func MergeFrom(original, modified Object) Patch {
	return diffPatch{pt: types.MergePatchType, original: original, modified: modified}
}

// StrategicMergeFrom returns a strategic merge patch of the differences
// between an object as it was and as it is to be, merging lists by their
// strategy, as the kind's Go type says: of a die, or a Go type. Its Data
// errs of an unstructured object, whose type has no strategy, as a custom
// resource's hasn't.
func StrategicMergeFrom(original, modified Object) Patch {
	return diffPatch{pt: types.StrategicMergePatchType, original: original, modified: modified}
}

// JSONPatchFrom returns a JSON patch of the differences between an object
// as it was and as it is to be: of each field added, removed or replaced,
// lists replaced whole.
func JSONPatchFrom(original, modified Object) Patch {
	return diffPatch{pt: types.JSONPatchType, original: original, modified: modified}
}

type diffPatch struct {
	pt                 types.PatchType
	original, modified Object
}

func (p diffPatch) Type() types.PatchType { return p.pt }

func (p diffPatch) Data() ([]byte, error) {
	original, err := json.Marshal(p.original)
	if err != nil {
		return nil, fmt.Errorf("client: encoding %T: %w", p.original, err)
	}
	modified, err := json.Marshal(p.modified)
	if err != nil {
		return nil, fmt.Errorf("client: encoding %T: %w", p.modified, err)
	}
	if p.pt == types.StrategicMergePatchType {
		dataStruct, err := goTypeOf(p.modified)
		if err != nil {
			return nil, err
		}
		return strategicpatch.CreateTwoWayMergePatch(original, modified, dataStruct)
	}
	a, err := decodeObject(original)
	if err != nil {
		return nil, fmt.Errorf("client: decoding %T: %w", p.original, err)
	}
	b, err := decodeObject(modified)
	if err != nil {
		return nil, fmt.Errorf("client: decoding %T: %w", p.modified, err)
	}
	if p.pt == types.MergePatchType {
		return json.Marshal(mergeJSON(a, b))
	}
	ops := []JSONPatchOperation{}
	diffJSON("", a, b, &ops)
	return json.Marshal(ops)
}

// decodeObject decodes a JSON object, its numbers as they are written: a
// float64 rounds an integer over 2^53.
func decodeObject(data []byte) (map[string]any, error) {
	var obj map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	err := dec.Decode(&obj)
	return obj, err
}

// mergeJSON returns the JSON merge patch that turns the object a into b.
func mergeJSON(a, b map[string]any) map[string]any {
	patch := map[string]any{}
	for k := range a {
		if _, ok := b[k]; !ok {
			patch[k] = nil
		}
	}
	for k, bv := range b {
		av, ok := a[k]
		am, aok := av.(map[string]any)
		bm, bok := bv.(map[string]any)
		switch {
		case aok && bok:
			if d := mergeJSON(am, bm); len(d) > 0 {
				patch[k] = d
			}
		case !ok || !reflect.DeepEqual(av, bv):
			patch[k] = bv
		}
	}
	return patch
}

// goTypeOf returns a value of an object's Go type, whose strategy a
// strategic merge patch merges by.
func goTypeOf(obj Object) (any, error) {
	switch o := obj.(type) {
	case *unstructured.Unstructured:
		return nil, fmt.Errorf("client: an unstructured %s has no Go type to make a strategic merge patch by: make a merge patch", o.GroupVersionKind())
	case die.Die:
		return reflect.New(die.RootType(o)).Interface(), nil
	}
	return obj, nil
}

// diffJSON adds the operations of a JSON patch of the differences of two
// JSON values, at a path.
func diffJSON(path string, a, b any, ops *[]JSONPatchOperation) {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		for _, k := range sortedKeys(am) {
			if _, ok := bm[k]; !ok {
				*ops = append(*ops, JSONPatchOperation{Op: "remove", Path: path + "/" + escapePointer(k)})
			}
		}
		for _, k := range sortedKeys(bm) {
			p := path + "/" + escapePointer(k)
			av, ok := am[k]
			if !ok {
				*ops = append(*ops, JSONPatchOperation{Op: "add", Path: p, Value: bm[k]})
				continue
			}
			diffJSON(p, av, bm[k], ops)
		}
		return
	}
	if !reflect.DeepEqual(a, b) {
		*ops = append(*ops, JSONPatchOperation{Op: "replace", Path: path, Value: b})
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// escapePointer escapes a key as a JSON pointer's reference token.
func escapePointer(k string) string {
	return strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
}

// JSONPatchOperation is an operation of a JSON patch.
type JSONPatchOperation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	From  string `json:"from,omitempty"`
	Value any    `json:"value,omitempty"`
}

// MarshalJSON keeps a null value of an operation that has one.
func (o JSONPatchOperation) MarshalJSON() ([]byte, error) {
	m := map[string]any{"op": o.Op, "path": o.Path}
	switch o.Op {
	case "add", "replace", "test":
		m["value"] = o.Value
	case "move", "copy":
		m["from"] = o.From
	}
	return json.Marshal(m)
}

// JSONPatchBuilder builds a JSON patch, of operations at JSON pointers,
// whose keys [JSONPointer] escapes:
//
//	patch := client.JSONPatch().
//		Test("/metadata/labels/app", "web").
//		Replace(client.JSONPointer("metadata", "labels", "app.kubernetes.io/name"), "web")
type JSONPatchBuilder struct {
	ops []JSONPatchOperation
}

// JSONPatch returns a builder of a JSON patch, which is a [Patch].
func JSONPatch() *JSONPatchBuilder { return &JSONPatchBuilder{ops: []JSONPatchOperation{}} }

func (b *JSONPatchBuilder) op(o JSONPatchOperation) *JSONPatchBuilder {
	b.ops = append(b.ops, o)
	return b
}

func (b *JSONPatchBuilder) Add(path string, value any) *JSONPatchBuilder {
	return b.op(JSONPatchOperation{Op: "add", Path: path, Value: value})
}

func (b *JSONPatchBuilder) Remove(path string) *JSONPatchBuilder {
	return b.op(JSONPatchOperation{Op: "remove", Path: path})
}

func (b *JSONPatchBuilder) Replace(path string, value any) *JSONPatchBuilder {
	return b.op(JSONPatchOperation{Op: "replace", Path: path, Value: value})
}

func (b *JSONPatchBuilder) Move(from, path string) *JSONPatchBuilder {
	return b.op(JSONPatchOperation{Op: "move", From: from, Path: path})
}

func (b *JSONPatchBuilder) Copy(from, path string) *JSONPatchBuilder {
	return b.op(JSONPatchOperation{Op: "copy", From: from, Path: path})
}

func (b *JSONPatchBuilder) Test(path string, value any) *JSONPatchBuilder {
	return b.op(JSONPatchOperation{Op: "test", Path: path, Value: value})
}

func (b *JSONPatchBuilder) Type() types.PatchType { return types.JSONPatchType }
func (b *JSONPatchBuilder) Data() ([]byte, error) { return json.Marshal(b.ops) }

// JSONPointer returns the JSON pointer of a path of keys, escaping each:
// JSONPointer("metadata", "labels", "a/b") is /metadata/labels/a~1b. An
// int is an index of a list.
func JSONPointer(keys ...any) string {
	var b strings.Builder
	for _, k := range keys {
		b.WriteByte('/')
		switch k := k.(type) {
		case int:
			b.WriteString(strconv.Itoa(k))
		default:
			b.WriteString(escapePointer(fmt.Sprint(k)))
		}
	}
	return b.String()
}
