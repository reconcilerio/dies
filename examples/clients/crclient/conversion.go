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

package crclient

import (
	"k8s.io/apimachinery/pkg/runtime"
	crconversion "sigs.k8s.io/controller-runtime/pkg/webhook/conversion"

	"reconciler.io/dies/client/v2/fake"
)

// Conversion is a fake's converter of the kinds of a scheme whose Go types
// controller-runtime converts: a hub, conversion.Hub, and spokes,
// conversion.Convertible, as its conversion webhook converts them:
//
//	c := fake.New(scheme, fake.WithConversion(hubGVK, crclient.Conversion(goTypes)))
func Conversion(scheme *runtime.Scheme) fake.Converter {
	return fake.WebhookConverter(crconversion.NewWebhookHandler(scheme, crconversion.NewRegistry()))
}
