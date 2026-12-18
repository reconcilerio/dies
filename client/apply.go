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
	"reflect"

	"k8s.io/apimachinery/pkg/runtime"

	"reconciler.io/dies/v2/die"
)

// resultLike returns an object of the type an apply's result is decoded as,
// by a typed client of like's type: the die the apply configuration was
// released from, if it is of like's type, as it has an unstructured die's
// mold, which like may not; or else like.
func resultLike(ac runtime.ApplyConfiguration, like Object) Object {
	if s, ok := ac.(interface{ Source() die.Die }); ok {
		if src, ok := s.Source().(Object); ok && reflect.TypeOf(src) == reflect.TypeOf(like) {
			return src
		}
	}
	return like
}

// resultKeeper is an apply configuration that keeps an apply's result, as a
// die's does, for its Applied.
type resultKeeper interface {
	Source() die.Die
	json.Unmarshaler
}

// DecodeApplyResult decodes an apply's result, the object as the server
// returned it, as JSON, into an apply configuration that keeps one, as a
// die's does, for its Applied, as controller-runtime's clients decode it.
// Implementations of the client call it. An apply configuration of another
// type, such as client-go's, isn't written to.
func DecodeApplyResult(ac runtime.ApplyConfiguration, data []byte) error {
	if k, ok := ac.(resultKeeper); ok {
		return k.UnmarshalJSON(data)
	}
	return nil
}
