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
	"testing"

	"reconciler.io/dies/client/v2/clienttest"
	"reconciler.io/dies/client/v2/fake"
	"reconciler.io/dies/v2/die/schemes"
)

// The fake behaves as the API server does, of the suite the conformance
// module runs against a real one.
func TestSuite(t *testing.T) {
	clienttest.Run(t, clienttest.Env{Client: fake.New(schemes.Default()), GarbageCollects: true})
}
