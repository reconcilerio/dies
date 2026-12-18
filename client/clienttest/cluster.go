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

package clienttest

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"reconciler.io/dies/client/v2"
)

var _ = register("Discovery", func(t *testing.T, s *suite) {
	d, err := client.DiscoveryOf(s.Client)
	s.noError(err)
	core, err := d.ServerResourcesForGroupVersion("v1")
	s.noError(err)
	found := false
	for _, r := range core.APIResources {
		found = found || (r.Name == "configmaps" && r.Namespaced && r.Kind == "ConfigMap")
	}
	if !found {
		t.Error("no configmaps")
	}
	s.installCRD(s.gadgets())
	s.eventually("the custom resource is discovered", func() bool {
		l, err := d.ServerResourcesForGroupVersion(s.group() + "/v1")
		if err != nil {
			return false
		}
		for _, r := range l.APIResources {
			if r.Name == "gadgets" && r.Kind == "Gadget" {
				return true
			}
		}
		return false
	})
})

var _ = register("GarbageCollection", func(t *testing.T, s *suite) {
	if !s.GarbageCollects {
		t.Skip("the server doesn't collect garbage")
	}
	ctx := s.ctx()
	cms := client.For[*corev1.ConfigMap](s.Client)
	owner, err := cms.Create(ctx, s.configMap("owner", nil, nil))
	s.noError(err)
	owned := s.configMap("owned", nil, nil)
	owned.OwnerReferences = []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: owner.Name, UID: owner.UID, Controller: ptr.To(true)}}
	_, err = cms.Create(ctx, owned)
	s.noError(err)
	s.noError(cms.Delete(ctx, s.key("owner")))
	s.eventually("the owned object is collected", func() bool {
		_, err := cms.Get(ctx, s.key("owned"))
		return apierrors.IsNotFound(err)
	})
})
