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

package v1

import (
	corev1 "k8s.io/api/core/v1"
)

// The API server serves subresources of these kinds that upstream's types
// don't mark, which these add to the generated aliases' metadata: a pod's
// binding, to a node, and a service account's tokens.

// +die:subresource:name=binding
type _ = corev1.Pod

// +die:subresource:name=token
type _ = corev1.ServiceAccount
