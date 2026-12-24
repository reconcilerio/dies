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
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/yaml"

	"reconciler.io/dies/v2/die"
)

// Patch is a patch of an object: its type, and its data, which it carries,
// or makes, such as of a die's intent.
type Patch interface {
	Type() types.PatchType
	Data() ([]byte, error)
}

// subresourcePatch is a patch that is made differently for a subresource.
type subresourcePatch interface {
	forSubresource(subresource string) Patch
}

// PatchFor returns the patch to send to a subresource, such as "status": a
// patch that is made differently for a subresource, as an [Intent] patch
// without scopes is, made for it, or else the patch. Implementations of
// the client call it for a subresource client's patches.
func PatchFor(p Patch, subresource string) Patch {
	if sp, ok := p.(subresourcePatch); ok {
		return sp.forSubresource(subresource)
	}
	return p
}

// RawPatch is a patch of the type, of data made elsewhere.
func RawPatch(pt types.PatchType, data []byte) Patch { return rawPatch{pt, data} }

type rawPatch struct {
	pt   types.PatchType
	data []byte
}

func (p rawPatch) Type() types.PatchType { return p.pt }
func (p rawPatch) Data() ([]byte, error) { return p.data, nil }

// Intent is a JSON merge patch of a die's intent: what was written to it
// since it was fed, as a die the client returns is, or tared. Scopes narrow
// it, such as to [die.Only](d.Spec()). Without scopes, it is the intent for
// the main resource, or for the subresource of a subresource client.
//
//	pod, err := pods.Get(ctx, key)
//	pod = pod.DieStamp(func(m *diecorev1.PodDieMut) { ... })
//	pod, err = pods.Patch(ctx, client.KeyOf(pod), client.Intent(pod))
func Intent(d die.Die, scopes ...die.Scope) Patch { return intentPatch{d: d, scopes: scopes} }

// StrategicIntent returns a strategic merge patch of a die's intent, as
// [Intent] does a merge patch: of what was written to it, merged by its Go
// type's patch strategies, so that a list the server merges by key, such as
// a pod's containers, sends only the elements written. A die of a type
// without strategies, as an unstructured die's, has no strategic merge
// patch: its Data errs.
func StrategicIntent(d die.Die, scopes ...die.Scope) Patch {
	return intentPatch{d: d, scopes: scopes, strategic: true}
}

type intentPatch struct {
	d      die.Die
	scopes []die.Scope
	// strategic is set for a strategic merge patch, rather than a merge
	// patch
	strategic bool
	// subresource is the subresource the patch is sent to, or "" for the
	// main resource, which scopes it when it has no scopes of its own.
	subresource string
}

func (p intentPatch) Type() types.PatchType {
	if p.strategic {
		return types.StrategicMergePatchType
	}
	return types.MergePatchType
}

func (p intentPatch) Data() ([]byte, error) {
	scopes := p.scopes
	if len(scopes) == 0 {
		scopes = intentScopes(p.d, p.subresource)
	}
	if p.strategic {
		return die.ReleaseStrategicMergePatch(p.d, scopes...)
	}
	return die.ReleaseMergePatch(p.d, scopes...)
}

func (p intentPatch) forSubresource(subresource string) Patch {
	return intentPatch{d: p.d, scopes: p.scopes, strategic: p.strategic, subresource: subresource}
}

// intentScopes returns the scope of the intent a patch sends without
// scopes of its own: the main resource's, for subresource "", or a
// subresource's, as a typed die's Go type marks its fields. A die with no Go
// type, such as an unstructured die, has no marks, so it sends all of its
// intent, and the server keeps what the endpoint serves, as it does of a Go
// type's or an unstructured object's whole value.
func intentScopes(d die.Die, subresource string) []die.Scope {
	if die.RootType(d).Kind() != reflect.Struct {
		return nil
	}
	if subresource == "" {
		return []die.Scope{die.MainResource()}
	}
	return []die.Scope{die.Subresource(subresource)}
}

// LockPatch returns a patch's data conditional on an object's resource
// version, as [OptimisticLock] makes it, for implementations of the client:
// a JSON patch tests it first; any other sets it as the patch's
// metadata.resourceVersion, which the server checks as it does an update's.
func LockPatch(pt types.PatchType, data []byte, resourceVersion string) ([]byte, error) {
	if resourceVersion == "" {
		return data, nil
	}
	// what isn't the lock's is sent as it was written, large integers included
	if pt == types.JSONPatchType {
		var ops []json.RawMessage
		if err := json.Unmarshal(data, &ops); err != nil {
			return nil, fmt.Errorf("client: locking a JSON patch: %w", err)
		}
		test, err := json.Marshal(JSONPatchOperation{Op: "test", Path: "/metadata/resourceVersion", Value: resourceVersion})
		if err != nil {
			return nil, err
		}
		return json.Marshal(slices.Insert(ops, 0, test))
	}
	if pt == types.ApplyYAMLPatchType && !json.Valid(data) {
		var err error
		if data, err = yaml.YAMLToJSON(data); err != nil {
			return nil, fmt.Errorf("client: locking an apply: %w", err)
		}
	}
	var obj, md map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, fmt.Errorf("client: locking a %s patch: %w", pt, err)
	}
	if raw, ok := obj["metadata"]; ok {
		if err := json.Unmarshal(raw, &md); err != nil {
			return nil, fmt.Errorf("client: locking a %s patch: its metadata: %w", pt, err)
		}
	}
	if obj == nil {
		obj = map[string]json.RawMessage{}
	}
	if md == nil {
		md = map[string]json.RawMessage{}
	}
	var err error
	if md["resourceVersion"], err = json.Marshal(resourceVersion); err != nil {
		return nil, err
	}
	if obj["metadata"], err = json.Marshal(md); err != nil {
		return nil, err
	}
	return json.Marshal(obj)
}
