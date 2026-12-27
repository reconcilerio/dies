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

// Package selectable has the fields that field selectors select built-in kinds
// by, and the values an object has of them, as the API server does: for the
// fake, which selects as it does, and the cache, which does of what it holds.
// The client's behaviour suite holds them to a real server's.
package selectable

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// absent are the fields each built-in kind is selected by, other than
// metadata.name and metadata.namespace, which every kind is, with the value of
// each that an object without it is selected by: the zero of its type, or the
// API server's default. A pod's service account is "", as it's admission that
// defaults it, not every server does.
var absent = map[schema.GroupKind]map[string]string{
	{Kind: "Pod"}: {
		"spec.nodeName":            "",
		"spec.restartPolicy":       "Always",
		"spec.schedulerName":       "default-scheduler",
		"spec.serviceAccountName":  "",
		"spec.hostNetwork":         "false",
		"status.phase":             "Pending",
		"status.podIP":             "",
		"status.podIPs":            "",
		"status.nominatedNodeName": "",
	},
	{Kind: "Event"}: {
		"involvedObject.kind":            "",
		"involvedObject.namespace":       "",
		"involvedObject.name":            "",
		"involvedObject.uid":             "",
		"involvedObject.apiVersion":      "",
		"involvedObject.resourceVersion": "",
		"involvedObject.fieldPath":       "",
		"reason":                         "",
		"reportingComponent":             "",
		"source":                         "",
		"type":                           "",
	},
	{Group: "events.k8s.io", Kind: "Event"}: {
		"regarding.kind":            "",
		"regarding.namespace":       "",
		"regarding.name":            "",
		"regarding.uid":             "",
		"regarding.apiVersion":      "",
		"regarding.resourceVersion": "",
		"regarding.fieldPath":       "",
		"reason":                    "",
		"reportingController":       "",
		"type":                      "",
	},
	{Kind: "Secret"}:                {"type": "Opaque"},
	{Kind: "Namespace"}:             {"status.phase": "Active"},
	{Kind: "Node"}:                  {"spec.unschedulable": "false"},
	{Kind: "ReplicationController"}: {"status.replicas": "0"},
	{Kind: "Service"}:               {"spec.clusterIP": "", "spec.type": "ClusterIP"},
	{Group: "batch", Kind: "Job"}:   {"status.successful": "0"},
	{Group: "certificates.k8s.io", Kind: "CertificateSigningRequest"}: {"spec.signerName": ""},
	{Group: "certificates.k8s.io", Kind: "ClusterTrustBundle"}:        {"spec.signerName": ""},
	{Group: "certificates.k8s.io", Kind: "PodCertificateRequest"}:     {"spec.nodeName": "", "spec.podName": "", "spec.signerName": ""},
	{Group: "resource.k8s.io", Kind: "ResourceSlice"}:                 {"spec.driver": "", "spec.nodeName": "", "spec.pool.name": ""},
}

// elsewhere are the fields whose value isn't at their own path, but is the
// first there is at others, if any: the API server selects pods by
// status.podIPs, but as though none has any.
var elsewhere = map[schema.GroupKind]map[string][]string{
	{Kind: "Pod"}:                 {"status.podIPs": nil},
	{Kind: "Event"}:               {"source": {"source.component", "reportingComponent"}},
	{Group: "batch", Kind: "Job"}: {"status.successful": {"status.succeeded"}},
}

// Fields returns the fields a built-in kind is selected by, other than
// metadata.name and metadata.namespace, which every kind is, or none of any
// other kind.
func Fields(gk schema.GroupKind) []string {
	return slices.Sorted(maps.Keys(absent[gk]))
}

// Value returns the value that a field selector selects an object of a kind by,
// of a field: of its path, unless it is a built-in kind's that the API server
// has elsewhere. An object without it has the API server's value of it, of a
// built-in kind, or else "", as a custom resource does.
func Value(gk schema.GroupKind, field string, u *unstructured.Unstructured) string {
	paths, ok := elsewhere[gk][field]
	if !ok {
		paths = []string{field}
	}
	for _, p := range paths {
		v, _, _ := unstructured.NestedFieldNoCopy(u.Object, strings.Split(p, ".")...)
		if v == nil {
			// absent, or null, which is as absent
			continue
		}
		if s := fmt.Sprint(v); s != "" {
			return s
		}
	}
	return absent[gk][field]
}
