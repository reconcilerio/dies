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

package dynamic

import (
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"

	"reconciler.io/dies/client/v2"
)

// watchOf maps a watch to the client's events, of the unstructured object
// of each event's object, which of returns, or an Error event of a Status.
func watchOf(w watch.Interface, of func(runtime.Object) (*unstructured.Unstructured, bool)) client.Watcher[*unstructured.Unstructured] {
	return client.NewWatcher(w.ResultChan(), w.Stop, func(e watch.Event) client.Event[*unstructured.Unstructured] {
		out := client.Event[*unstructured.Unstructured]{Type: e.Type}
		if e.Type == watch.Error {
			out.Err = apierrors.FromObject(e.Object)
			return out
		}
		u, ok := of(e.Object)
		if !ok {
			out.Err = apierrors.FromObject(e.Object)
			return out
		}
		out.Object = u
		return out
	})
}
