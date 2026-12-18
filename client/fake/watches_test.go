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

package fake_test

import (
	"context"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/fake"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A watch from a resource version older than the history the fake keeps
// is expired, as the API server's is once etcd compacts it.
func TestWatchExpired(t *testing.T) {
	ctx := context.Background()
	cms := client.For[*corev1.ConfigMap](fake.New(scheme(t)))
	first, err := cms.Create(ctx, &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "web"},
	})
	dietesting.NoError(t, err)
	for i := range 1001 {
		_, err := cms.Patch(ctx, client.KeyOf(first), client.RawPatch(types.MergePatchType, fmt.Appendf(nil, `{"data":{"i":"%d"}}`, i)))
		dietesting.NoError(t, err)
	}
	if _, err := cms.Watch(ctx, client.InNamespace("default"), client.ResourceVersion(first.ResourceVersion)); !apierrors.IsResourceExpired(err) && !apierrors.IsGone(err) {
		t.Errorf("a watch from an expired version: %v", err)
	}
	latest, err := cms.Get(ctx, client.KeyOf(first))
	dietesting.NoError(t, err)
	w, err := cms.Watch(ctx, client.InNamespace("default"), client.ResourceVersion(latest.ResourceVersion))
	dietesting.NoError(t, err)
	w.Stop()
}
