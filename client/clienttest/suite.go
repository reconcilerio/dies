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

// Package clienttest is a suite of the behaviour of a client and the
// server it sends requests to, run against reconciler.io/dies/client/v2/fake
// in this module, and against a real API server in the conformance module,
// so that the fake behaves as the API server does: where they differ, a
// test fails.
//
//	clienttest.Run(t, clienttest.Env{Client: c})
//
// Each test works in a namespace of its own, and a custom resource
// definition a test installs is of a group of its own, so that the suite
// can run against a shared cluster.
package clienttest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-api/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	// the default composite scheme has the kinds the suite uses
	_ "reconciler.io/dies/apis/v2/apiextensions/v1"
	_ "reconciler.io/dies/apis/v2/apps/v1"
	_ "reconciler.io/dies/apis/v2/autoscaling/v1"
	_ "reconciler.io/dies/apis/v2/batch/v1"
	_ "reconciler.io/dies/apis/v2/certificates/v1"
	_ "reconciler.io/dies/apis/v2/core/v1"
	_ "reconciler.io/dies/apis/v2/events/v1"
	_ "reconciler.io/dies/apis/v2/resource/v1"
	"reconciler.io/dies/client/v2"
)

// Env is what the suite runs against.
type Env struct {
	// Client sends requests to the server, without a cache: the suite caches
	// with reconciler.io/dies/client/v2/cache where it tests caching.
	// Its scheme is the default composite scheme, or has its kinds.
	Client client.Client
	// GarbageCollects reports whether owned objects are deleted with their
	// owners, and namespaces finalized; a bare API server doesn't.
	GarbageCollects bool
}

// test is a test of the suite.
type test struct {
	name string
	run  func(t *testing.T, s *suite)
}

// tests are the suite's tests, which each file of it adds to.
var tests []test

func register(name string, run func(t *testing.T, s *suite)) bool {
	tests = append(tests, test{name: name, run: run})
	return true
}

// Run runs the suite against an environment.
func Run(t *testing.T, env Env) {
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// each test is of its own namespace and API group, so they run
			// together, as clients of one server do
			t.Parallel()
			tc.run(t, &suite{Env: env, t: t})
		})
	}
}

// suite is a test's view of the environment.
type suite struct {
	Env
	t  *testing.T
	ns string
}

func (s *suite) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	s.t.Cleanup(cancel)
	return ctx
}

// namespace returns the test's namespace, made when first asked for.
func (s *suite) namespace() string {
	s.t.Helper()
	if s.ns != "" {
		return s.ns
	}
	ns := &corev1.Namespace{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"}, ObjectMeta: metav1.ObjectMeta{Name: "suite-" + suffix()}}
	namespaces := client.For[*corev1.Namespace](s.Client)
	if _, err := namespaces.Create(s.ctx(), ns); err != nil {
		s.t.Fatalf("creating a namespace: %v", err)
	}
	s.t.Cleanup(func() { _ = namespaces.Delete(context.Background(), client.KeyOf(ns)) })
	s.ns = ns.Name
	return s.ns
}

// key returns the key of a name in the test's namespace.
func (s *suite) key(name string) client.ObjectKey {
	return client.ObjectKey{Namespace: s.namespace(), Name: name}
}

// group returns an API group of the test's own, for the kinds of its custom
// resource definitions.
func (s *suite) group() string {
	return strings.TrimPrefix(s.namespace(), "suite-") + ".suite.dies.dev"
}

// installCRD installs a custom resource definition, and waits for its kinds
// to be served; it is deleted after the test.
func (s *suite) installCRD(crd *apiextensionsv1.CustomResourceDefinition) {
	s.t.Helper()
	crds := client.For[*apiextensionsv1.CustomResourceDefinition](s.Client)
	ctx := s.ctx()
	if _, err := crds.Create(ctx, crd); err != nil {
		s.t.Fatalf("creating a custom resource definition: %v", err)
	}
	s.t.Cleanup(func() { _ = crds.Delete(context.Background(), client.KeyOf(crd)) })
	s.eventually("the custom resource definition is established", func() bool {
		got, err := crds.Get(ctx, client.KeyOf(crd))
		if err != nil {
			return false
		}
		for _, c := range got.Status.Conditions {
			if c.Type == apiextensionsv1.Established && c.Status == apiextensionsv1.ConditionTrue {
				return true
			}
		}
		return false
	})
	for _, v := range crd.Spec.Versions {
		if !v.Served {
			continue
		}
		gk := schema.GroupKind{Group: crd.Spec.Group, Kind: crd.Spec.Names.Kind}
		s.eventually("its kind is served", func() bool {
			_, err := s.Client.RESTMapper().RESTMapping(gk, v.Name)
			return err == nil
		})
	}
}

// eventually waits for a condition, failing the test if it never holds.
func (s *suite) eventually(what string, cond func() bool) {
	s.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			s.t.Fatalf("never: %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (s *suite) noError(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

// suffix returns a random suffix, of names and groups unique to a test.
func suffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var _ = fmt.Sprintf
