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
	"k8s.io/apimachinery/pkg/runtime/schema"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diebatchv1 "reconciler.io/dies/apis/v2/batch/v1"
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die/jigs"
)

// PodSpecableJig presents workloads as [PodSpecable]. Each binding pairs a
// location of the jig with a location of the source, both navigated from
// blanks; binding locations of different types does not compile.
var PodSpecableJig = jigs.NewJig(PodSpecableDieBlank).
	MustClamp(dieappsv1.DeploymentDieBlank,
		jigs.Bind(PodSpecableDieBlank.Metadata(), dieappsv1.DeploymentDieBlank.Metadata()),
		jigs.Bind(PodSpecableDieBlank.Template(), dieappsv1.DeploymentDieBlank.Spec().Template()),
	).
	MustClamp(diebatchv1.CronJobDieBlank,
		jigs.Bind(PodSpecableDieBlank.Metadata(), diebatchv1.CronJobDieBlank.Metadata()),
		jigs.Bind(PodSpecableDieBlank.Template(), diebatchv1.CronJobDieBlank.Spec().JobTemplate().Spec().Template()),
	).
	// a pod has no template; the jig's template is assembled from the pod's
	// metadata and spec
	MustClamp(diecorev1.PodDieBlank,
		jigs.Bind(PodSpecableDieBlank.Metadata(), diecorev1.PodDieBlank.Metadata()),
		jigs.Bind(PodSpecableDieBlank.Template().Metadata(), diecorev1.PodDieBlank.Metadata()),
		jigs.Bind(PodSpecableDieBlank.Template().Spec(), diecorev1.PodDieBlank.Spec()),
	).
	// unstructured objects, of kinds that may have no Go types at all: a
	// CronJob's template is deeper, and any other kind is assumed to be
	// PodSpec-able, as ServiceBinding does
	MustClampKind(schema.GroupVersionKind{Group: "batch", Version: "v1", Kind: "CronJob"},
		jigs.BindPath(PodSpecableDieBlank.Metadata(), ".metadata"),
		jigs.BindPath(PodSpecableDieBlank.Template(), ".spec.jobTemplate.spec.template"),
	).
	MustClampUnknownKinds(
		jigs.BindPath(PodSpecableDieBlank.Metadata(), ".metadata"),
		jigs.BindPath(PodSpecableDieBlank.Template(), ".spec.template"),
	)
