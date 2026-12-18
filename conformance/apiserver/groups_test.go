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

package apiserver_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	dieadmissionv1 "reconciler.io/dies/apis/v2/admission/v1"
	dieadmissionv1beta1 "reconciler.io/dies/apis/v2/admission/v1beta1"
	dieadmissionregistrationv1 "reconciler.io/dies/apis/v2/admissionregistration/v1"
	dieadmissionregistrationv1alpha1 "reconciler.io/dies/apis/v2/admissionregistration/v1alpha1"
	dieadmissionregistrationv1beta1 "reconciler.io/dies/apis/v2/admissionregistration/v1beta1"
	dieapidiscoveryv2 "reconciler.io/dies/apis/v2/apidiscovery/v2"
	dieapiextensionsv1 "reconciler.io/dies/apis/v2/apiextensions/v1"
	dieapiregistrationv1 "reconciler.io/dies/apis/v2/apiregistration/v1"
	dieapiserverinternalv1alpha1 "reconciler.io/dies/apis/v2/apiserverinternal/v1alpha1"
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	dieappsv1beta1 "reconciler.io/dies/apis/v2/apps/v1beta1"
	dieappsv1beta2 "reconciler.io/dies/apis/v2/apps/v1beta2"
	dieauthenticationv1 "reconciler.io/dies/apis/v2/authentication/v1"
	dieauthenticationv1alpha1 "reconciler.io/dies/apis/v2/authentication/v1alpha1"
	dieauthenticationv1beta1 "reconciler.io/dies/apis/v2/authentication/v1beta1"
	dieauthorizationv1 "reconciler.io/dies/apis/v2/authorization/v1"
	dieauthorizationv1alpha1 "reconciler.io/dies/apis/v2/authorization/v1alpha1"
	dieauthorizationv1beta1 "reconciler.io/dies/apis/v2/authorization/v1beta1"
	dieautoscalingv1 "reconciler.io/dies/apis/v2/autoscaling/v1"
	dieautoscalingv2 "reconciler.io/dies/apis/v2/autoscaling/v2"
	diebatchv1 "reconciler.io/dies/apis/v2/batch/v1"
	diebatchv1beta1 "reconciler.io/dies/apis/v2/batch/v1beta1"
	diecertificatesv1 "reconciler.io/dies/apis/v2/certificates/v1"
	diecertificatesv1alpha1 "reconciler.io/dies/apis/v2/certificates/v1alpha1"
	diecertificatesv1beta1 "reconciler.io/dies/apis/v2/certificates/v1beta1"
	diecoordinationv1 "reconciler.io/dies/apis/v2/coordination/v1"
	diecoordinationv1alpha2 "reconciler.io/dies/apis/v2/coordination/v1alpha2"
	diecoordinationv1beta1 "reconciler.io/dies/apis/v2/coordination/v1beta1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	diediscoveryv1 "reconciler.io/dies/apis/v2/discovery/v1"
	diediscoveryv1beta1 "reconciler.io/dies/apis/v2/discovery/v1beta1"
	dieeventsv1 "reconciler.io/dies/apis/v2/events/v1"
	dieeventsv1beta1 "reconciler.io/dies/apis/v2/events/v1beta1"
	dieextensionsv1beta1 "reconciler.io/dies/apis/v2/extensions/v1beta1"
	dieflowcontrolv1 "reconciler.io/dies/apis/v2/flowcontrol/v1"
	dieflowcontrolv1beta1 "reconciler.io/dies/apis/v2/flowcontrol/v1beta1"
	dieflowcontrolv1beta2 "reconciler.io/dies/apis/v2/flowcontrol/v1beta2"
	dieflowcontrolv1beta3 "reconciler.io/dies/apis/v2/flowcontrol/v1beta3"
	dieimagepolicyv1alpha1 "reconciler.io/dies/apis/v2/imagepolicy/v1alpha1"
	dielifecyclev1alpha1 "reconciler.io/dies/apis/v2/lifecycle/v1alpha1"
	diemetav1 "reconciler.io/dies/apis/v2/meta/v1"
	dienetworkingv1 "reconciler.io/dies/apis/v2/networking/v1"
	dienetworkingv1beta1 "reconciler.io/dies/apis/v2/networking/v1beta1"
	dienodev1 "reconciler.io/dies/apis/v2/node/v1"
	dienodev1alpha1 "reconciler.io/dies/apis/v2/node/v1alpha1"
	dienodev1beta1 "reconciler.io/dies/apis/v2/node/v1beta1"
	diepolicyv1 "reconciler.io/dies/apis/v2/policy/v1"
	diepolicyv1beta1 "reconciler.io/dies/apis/v2/policy/v1beta1"
	dierbacv1 "reconciler.io/dies/apis/v2/rbac/v1"
	dierbacv1alpha1 "reconciler.io/dies/apis/v2/rbac/v1alpha1"
	dierbacv1beta1 "reconciler.io/dies/apis/v2/rbac/v1beta1"
	dieresourcev1 "reconciler.io/dies/apis/v2/resource/v1"
	dieresourcev1alpha3 "reconciler.io/dies/apis/v2/resource/v1alpha3"
	dieresourcev1beta1 "reconciler.io/dies/apis/v2/resource/v1beta1"
	dieresourcev1beta2 "reconciler.io/dies/apis/v2/resource/v1beta2"
	dieschedulingv1 "reconciler.io/dies/apis/v2/scheduling/v1"
	dieschedulingv1alpha3 "reconciler.io/dies/apis/v2/scheduling/v1alpha3"
	dieschedulingv1beta1 "reconciler.io/dies/apis/v2/scheduling/v1beta1"
	diestoragev1 "reconciler.io/dies/apis/v2/storage/v1"
	diestoragev1alpha1 "reconciler.io/dies/apis/v2/storage/v1alpha1"
	diestoragev1beta1 "reconciler.io/dies/apis/v2/storage/v1beta1"
	diestoragemigrationv1 "reconciler.io/dies/apis/v2/storagemigration/v1"
	diestoragemigrationv1beta1 "reconciler.io/dies/apis/v2/storagemigration/v1beta1"
	"reconciler.io/dies/v2/die/schemes"
)

// allGroups registers the dies of every group version, as the check of every
// die against the server's schemas needs: nothing in the released modules
// registers every group, as a program imports the group versions it uses.
var allGroups = schemes.NewBuilder(
	dieadmissionv1.SchemeBuilder.Add,
	dieadmissionv1beta1.SchemeBuilder.Add,
	dieadmissionregistrationv1.SchemeBuilder.Add,
	dieadmissionregistrationv1alpha1.SchemeBuilder.Add,
	dieadmissionregistrationv1beta1.SchemeBuilder.Add,
	dieapidiscoveryv2.SchemeBuilder.Add,
	dieapiextensionsv1.SchemeBuilder.Add,
	dieapiregistrationv1.SchemeBuilder.Add,
	dieapiserverinternalv1alpha1.SchemeBuilder.Add,
	dieappsv1.SchemeBuilder.Add,
	dieappsv1beta1.SchemeBuilder.Add,
	dieappsv1beta2.SchemeBuilder.Add,
	dieauthenticationv1.SchemeBuilder.Add,
	dieauthenticationv1alpha1.SchemeBuilder.Add,
	dieauthenticationv1beta1.SchemeBuilder.Add,
	dieauthorizationv1.SchemeBuilder.Add,
	dieauthorizationv1alpha1.SchemeBuilder.Add,
	dieauthorizationv1beta1.SchemeBuilder.Add,
	dieautoscalingv1.SchemeBuilder.Add,
	dieautoscalingv2.SchemeBuilder.Add,
	diebatchv1.SchemeBuilder.Add,
	diebatchv1beta1.SchemeBuilder.Add,
	diecertificatesv1.SchemeBuilder.Add,
	diecertificatesv1alpha1.SchemeBuilder.Add,
	diecertificatesv1beta1.SchemeBuilder.Add,
	diecoordinationv1.SchemeBuilder.Add,
	diecoordinationv1alpha2.SchemeBuilder.Add,
	diecoordinationv1beta1.SchemeBuilder.Add,
	diecorev1.SchemeBuilder.Add,
	diediscoveryv1.SchemeBuilder.Add,
	diediscoveryv1beta1.SchemeBuilder.Add,
	dieeventsv1.SchemeBuilder.Add,
	dieeventsv1beta1.SchemeBuilder.Add,
	dieextensionsv1beta1.SchemeBuilder.Add,
	dieflowcontrolv1.SchemeBuilder.Add,
	dieflowcontrolv1beta1.SchemeBuilder.Add,
	dieflowcontrolv1beta2.SchemeBuilder.Add,
	dieflowcontrolv1beta3.SchemeBuilder.Add,
	dieimagepolicyv1alpha1.SchemeBuilder.Add,
	dielifecyclev1alpha1.SchemeBuilder.Add,
	diemetav1.SchemeBuilder.Add,
	dienetworkingv1.SchemeBuilder.Add,
	dienetworkingv1beta1.SchemeBuilder.Add,
	dienodev1.SchemeBuilder.Add,
	dienodev1alpha1.SchemeBuilder.Add,
	dienodev1beta1.SchemeBuilder.Add,
	diepolicyv1.SchemeBuilder.Add,
	diepolicyv1beta1.SchemeBuilder.Add,
	dierbacv1.SchemeBuilder.Add,
	dierbacv1alpha1.SchemeBuilder.Add,
	dierbacv1beta1.SchemeBuilder.Add,
	dieresourcev1.SchemeBuilder.Add,
	dieresourcev1alpha3.SchemeBuilder.Add,
	dieresourcev1beta1.SchemeBuilder.Add,
	dieresourcev1beta2.SchemeBuilder.Add,
	dieschedulingv1.SchemeBuilder.Add,
	dieschedulingv1alpha3.SchemeBuilder.Add,
	dieschedulingv1beta1.SchemeBuilder.Add,
	diestoragev1.SchemeBuilder.Add,
	diestoragev1alpha1.SchemeBuilder.Add,
	diestoragev1beta1.SchemeBuilder.Add,
	diestoragemigrationv1.SchemeBuilder.Add,
	diestoragemigrationv1beta1.SchemeBuilder.Add,
)

// allGroups is of every group version of the dies: as one is added, by a new
// Kubernetes minor, it is checked against the server's schemas too.
func TestAllGroupsIsComplete(t *testing.T) {
	generated, err := filepath.Glob(filepath.Join("..", "..", "apis", "*", "*", "zz_generated.dies.go"))
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, g := range generated {
		rel, err := filepath.Rel(filepath.Join("..", "..", "apis"), filepath.Dir(g))
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, "reconciler.io/dies/apis/v2/"+filepath.ToSlash(rel))
	}
	f, err := parser.ParseFile(token.NewFileSet(), "groups_test.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	var have []string
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if strings.HasPrefix(p, "reconciler.io/dies/apis/v2/") {
			have = append(have, p)
		}
	}
	slices.Sort(have)
	slices.Sort(want)
	if !slices.Equal(have, want) {
		t.Errorf("allGroups is of %v, want %v", have, want)
	}
}
