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

package cache

import (
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"

	"reconciler.io/dies/client/v2"
)

// query is what a List or Watch from the cache, or a handler, selects.
type query struct {
	namespace string
	metadata  bool
	labels    labels.Selector
	fields    fields.Selector
	noCopy    bool
	// limit is the most items a List returns, or 0 for all
	limit int64
}

// queryOf returns the query of a List or Watch, or why the cache can't
// answer it: of a continue token, which pages only the server's lists, an
// exact resource version, or, of a Watch, a resource version or initial
// events, which only the server's history has; or an error of selectors
// that don't parse, as the server's would be. A List's other resource
// versions are ignored, as controller-runtime's cache ignores them.
func queryOf(o client.ListOptions, watch bool) (query, string, error) {
	switch {
	case o.Continue != "":
		return query{}, "can't continue a list from the cache", nil
	case o.ResourceVersionMatch == "Exact":
		return query{}, "can't list an exact resource version from the cache", nil
	case watch && o.SendInitialEvents != nil:
		return query{}, "can't stream a list from the cache", nil
	case watch && o.ResourceVersion != "" && o.ResourceVersion != "0":
		return query{}, "can't watch from a resource version from the cache", nil
	}
	ls, err := labels.Parse(o.LabelSelector)
	if err != nil {
		return query{}, "", apierrors.NewBadRequest(err.Error())
	}
	fs, err := fields.ParseSelector(o.FieldSelector)
	if err != nil {
		return query{}, "", apierrors.NewBadRequest(err.Error())
	}
	return query{namespace: o.Namespace, metadata: o.MetadataOnly, labels: ls, fields: fs, noCopy: o.NoDeepCopy, limit: o.Limit}, "", nil
}
