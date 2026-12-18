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

// Package client_test runs the dies client's behaviour suite,
// reconciler.io/dies/client/v2/clienttest, against a real API server,
// the suite the fake client passes in the dies module, so that the fake
// behaves as the API server does.
package client_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"k8s.io/client-go/rest"

	"reconciler.io/dies/client/v2/clienttest"
	"reconciler.io/dies/client/v2/dynamic"
	"reconciler.io/dies/conformance/internal/harness"
	"reconciler.io/dies/v2/die/schemes"
)

// config reaches the control plane as a cluster admin.
var config *rest.Config

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	cp, err := harness.StartControlPlane(context.Background())
	if err != nil {
		if errors.Is(err, harness.ErrNoDocker) && os.Getenv("CI") == "" {
			fmt.Fprintf(os.Stderr, "conformance: skipped: %v\n", err)
			return 0
		}
		fmt.Fprintf(os.Stderr, "conformance: %v\n", err)
		return 1
	}
	defer cp.Stop()
	config = cp.Config
	return m.Run()
}

// The client behaves as the suite says against a bare API server, which has
// no kubelet, nor controllers to collect garbage.
func TestSuite(t *testing.T) {
	c, err := dynamic.NewForConfig(config, schemes.Default())
	if err != nil {
		t.Fatal(err)
	}
	clienttest.Run(t, clienttest.Env{Client: c})
}
