//go:build duck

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

// The tests of reconciler.io/runtime's duck client, which build only with
// the duck tag: reconciler.io/runtime v0.26 is built against
// controller-runtime v0.25, whose client interface this module's
// controller-runtime, for Kubernetes 1.38, has changed. Drop the tag when
// reconciler.io/runtime supports controller-runtime v0.26.

package crclient_test

import (
	"context"
	"testing"

	"reconciler.io/runtime/duck"

	"sigs.k8s.io/controller-runtime/pkg/client"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	// registered for the default scheme, for the bodies of subresources
	_ "reconciler.io/dies/apis/v2/authentication/v1"
	_ "reconciler.io/dies/apis/v2/autoscaling/v1"
	_ "reconciler.io/dies/apis/v2/policy/v1"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// reconciler.io/runtime's duck client lists through the adapted client.
func TestDuckLists(t *testing.T) {
	ctx := context.Background()
	c := newClient(t, deployment(t))
	var ducks dieappsv1.DeploymentListDieMut
	dietesting.NoError(t, duck.NewDuckAwareAPIReaderWrapper(c, c).List(ctx, &ducks, client.InNamespace("default")))
	if len(ducks.Items) != 1 {
		t.Errorf("duck items %v", ducks.Items)
	}
}
