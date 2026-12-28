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
	"os"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/refs"
)

// Feeding and releasing convert dies to and from the forms Kubernetes code
// uses. They are functions of a die, rather than its methods, so that they
// are compiled once rather than for each type of die.
//
// Feeding takes content from elsewhere into a mutable die, and returns an
// error if it doesn't decode as the die's type. [Feed] takes a Go value, which
// is of the die's type already, and returns none.
// Releasing is a read of any die, and fails only if the die can't be encoded.

func refOf(d Die) (refs.Ref, error) {
	r, ok := refs.Of(d)
	if !ok {
		return refs.Ref{}, core.Errorf("die: %T is not a die", d)
	}
	return r, nil
}

// Feed replaces a mutable die's value with a copy of the Go value r points
// to, or the zero value for nil: see [base.Feed]. It returns no error: as
// other writes do, it panics if the die can't hold the value, such as one of
// an element past the end of its list, or one a jig's source can't. A list
// map's elements with the same key are kept, and the key reads the last.
//
//	d := DeploymentDieBlank.DieStamp(func(m *DeploymentDieMut) {
//		die.Feed(m, deployment) // or, of an object, m.DieFeed(deployment)
//	})
func Feed[P any](m interface {
	MutableDie
	DieValue(P)
}, r P) {
	base.Feed(m, r)
}

// FeedJSON feeds a die a value decoded from JSON. On a root die, as decoding
// does, the values the JSON has are present, zero or not, and fields the
// die's type doesn't have are kept, to be encoded again. Otherwise it feeds
// the value as [Feed] does: a root die discards its intent and a die within
// another sets the value as intent. It fails if the JSON doesn't decode as
// the die's type.
func FeedJSON(d MutableDie, data []byte) error {
	r, err := refOf(d)
	if err != nil {
		return err
	}
	return r.FeedJSON(data)
}

// FeedYAML feeds a die a value decoded from YAML, as [FeedJSON] does.
func FeedYAML(d MutableDie, data []byte) error {
	r, err := refOf(d)
	if err != nil {
		return err
	}
	return r.FeedYAML(data)
}

// FeedYAMLFile returns an immutable die of the YAML, or JSON, in a file, fed
// to a copy of d as [FeedYAML] feeds it. It returns an error if the file
// can't be read or doesn't decode. [MustFeedYAMLFile] panics instead, so that
// fixtures can be package variables:
//
//	var web = die.MustFeedYAMLFile(DeploymentDieBlank, "testdata/web.yaml")
func FeedYAMLFile[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]](d D, name string) (D, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		var zero D
		return zero, core.Errorf("die: %w", err)
	}
	m := d.DieMutable()
	if err := FeedYAML(m, data); err != nil {
		var zero D
		return zero, err
	}
	return Immutable[D](m), nil
}

// MustFeedYAMLFile is [FeedYAMLFile], panicking rather than returning an
// error.
func MustFeedYAMLFile[T any, D base.DieOf[T, D, M], M base.DieMutOf[T, D, M]](d D, name string) D {
	return core.Must(FeedYAMLFile(d, name))
}

// FeedRawExtension feeds a die the value of a raw extension, its object or
// its raw JSON, as [FeedJSON] does.
func FeedRawExtension(d MutableDie, raw runtime.RawExtension) error {
	r, err := refOf(d)
	if err != nil {
		return err
	}
	return r.FeedRawExtension(raw)
}

// FeedUnstructured feeds a mutable object die an unstructured object, as
// decoding it would, as [FeedJSON] does. An unstructured die copies its
// content instead, so its numbers stay int64 where they are. Feed a die that
// isn't an object a raw extension instead, with [FeedRawExtension].
func FeedUnstructured(d interface {
	MutableDie
	DieObject
}, u *unstructured.Unstructured) error {
	r, err := refOf(d)
	if err != nil {
		return err
	}
	return r.FeedUnstructured(u)
}

// FeedApplyPatch feeds a root die a server-side apply request as intent,
// over the die's value, which is kept: each field it has is set, null clears
// a field, [] and {} are an empty list or map, list-map elements are found by
// their keys, and an atomic struct is set whole. {} for a struct says that it
// is there: what the value has in it is kept. The intent replaces the die's,
// so [ReleaseApplyPatch] sends the request back. Fields the die's type doesn't
// have aren't fed, but for those within a value set whole. An unstructured die follows its mold, if it has
// one; without, its lists are set whole. It fails if the request isn't a
// JSON object.
func FeedApplyPatch(d MutableDie, patch []byte) error {
	r, err := refOf(d)
	if err != nil {
		return err
	}
	return r.FeedPatch("FeedApplyPatch", core.ApplyPatch, patch)
}

// FeedMergePatch feeds a root die a JSON merge patch, RFC 7386, as intent
// over the die's value, which is kept: null clears a field, objects and maps
// are merged field by field, {} adding one only where there's none, and
// anything else, lists included, is set whole. The intent replaces the die's,
// so [ReleaseMergePatch] sends the patch back, but for what the patch sets
// that the value already has. Fields the die's type doesn't have aren't fed,
// but for those within a value set whole. It fails if the patch isn't a JSON object.
func FeedMergePatch(d MutableDie, patch []byte) error {
	r, err := refOf(d)
	if err != nil {
		return err
	}
	return r.FeedPatch("FeedMergePatch", core.MergePatch, patch)
}

// Release returns a die's current value as its Go type, a pointer to a copy:
// changing it doesn't change the die. Fields the type doesn't have aren't in
// it, though the die keeps them; [ReleaseJSON] has them.
//
//	deployment := die.Release(d) // a *appsv1.Deployment, as d.DieRelease() is
func Release[P any](d interface {
	Die
	DieValue(P)
}) P {
	return base.Release(d)
}

// ReleaseJSON returns a die's current value as JSON, as its MarshalJSON
// encodes it. It returns an error if the value doesn't encode.
func ReleaseJSON(d Die) ([]byte, error) {
	r, err := refOf(d)
	if err != nil {
		return nil, err
	}
	return r.ReleaseJSON()
}

// MustReleaseJSON is [ReleaseJSON], panicking rather than returning an error.
func MustReleaseJSON(d Die) []byte { return core.Must(ReleaseJSON(d)) }

// ReleaseYAML returns a die's current value as YAML, encoded as
// [ReleaseJSON] encodes it.
func ReleaseYAML(d Die) ([]byte, error) {
	r, err := refOf(d)
	if err != nil {
		return nil, err
	}
	return r.ReleaseYAML()
}

// MustReleaseYAML is [ReleaseYAML], panicking rather than returning an error.
func MustReleaseYAML(d Die) []byte { return core.Must(ReleaseYAML(d)) }

// ReleaseRawExtension returns a die's current value as a raw extension holding
// its JSON, encoded as [ReleaseJSON] encodes it.
func ReleaseRawExtension(d Die) (runtime.RawExtension, error) {
	r, err := refOf(d)
	if err != nil {
		return runtime.RawExtension{}, err
	}
	return r.ReleaseRawExtension()
}

// MustReleaseRawExtension is [ReleaseRawExtension], panicking rather than returning an
// error.
func MustReleaseRawExtension(d Die) runtime.RawExtension { return core.Must(ReleaseRawExtension(d)) }

// ReleaseUnstructured returns an object die's current value as an unstructured
// object, encoded as [ReleaseJSON] encodes it: fields the die's type
// doesn't have that were fed included, and absent values omitted. An
// unstructured die's is a copy of its content. Release a die that isn't an
// object as a raw extension instead, with [ReleaseRawExtension].
func ReleaseUnstructured(d DieObject) (*unstructured.Unstructured, error) {
	r, err := refOf(d)
	if err != nil {
		return nil, err
	}
	return r.ReleaseUnstructured()
}

// MustReleaseUnstructured is [ReleaseUnstructured], panicking rather than returning an
// error.
func MustReleaseUnstructured(d DieObject) *unstructured.Unstructured {
	return core.Must(ReleaseUnstructured(d))
}

// ReleaseApplyPatch encodes a root die's intent as a server-side apply
// request, or the part of it scopes keep, such as [Subresource]("status").
func ReleaseApplyPatch(d Die, scopes ...Scope) ([]byte, error) {
	return base.ReleaseApplyPatch(d, scopes...)
}

// MustReleaseApplyPatch is [ReleaseApplyPatch], panicking rather than returning an
// error.
func MustReleaseApplyPatch(d Die, scopes ...Scope) []byte {
	return core.Must(ReleaseApplyPatch(d, scopes...))
}

// ReleaseMergePatch encodes a root die's intent as a JSON merge patch against
// its base, or the part of it scopes keep, such as [Only](d.Spec()).
func ReleaseMergePatch(d Die, scopes ...Scope) ([]byte, error) {
	return base.ReleaseMergePatch(d, scopes...)
}

// MustReleaseMergePatch is [ReleaseMergePatch], panicking rather than returning an
// error.
func MustReleaseMergePatch(d Die, scopes ...Scope) []byte {
	return core.Must(ReleaseMergePatch(d, scopes...))
}

// ReleaseStrategicMergePatch encodes a root die's intent as a strategic merge
// patch against its base, or the part of it scopes keep: of what differs,
// merged by its Go type's patch strategies, as the API server merges a
// built-in kind's, so that a list it merges by key, such as a pod's
// containers, sends only the elements changed, by their keys, rather than
// the whole list, as a merge patch does. A die without a Go type, as an
// unstructured die, has no strategies, and errs: the API server doesn't
// take a strategic merge patch of a custom resource either.
func ReleaseStrategicMergePatch(d Die, scopes ...Scope) ([]byte, error) {
	return base.ReleaseStrategicMergePatch(d, scopes...)
}

// MustReleaseStrategicMergePatch is [ReleaseStrategicMergePatch], panicking
// rather than returning an error.
func MustReleaseStrategicMergePatch(d Die, scopes ...Scope) []byte {
	return core.Must(ReleaseStrategicMergePatch(d, scopes...))
}
