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
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	"reconciler.io/dies/v2/die/jigs"
)

// DeploymentCondition presents a Deployment's legacy condition as a
// [metav1.Condition]. It is lossless: lastUpdateTime, which a
// [metav1.Condition] doesn't have, is kept from the condition written over,
// and observedGeneration, which an [appsv1.DeploymentCondition] doesn't
// have, is always zero, so writing anything else is refused.
var DeploymentCondition = jigs.Transform[appsv1.DeploymentCondition, metav1.Condition]{
	To: func(c appsv1.DeploymentCondition) metav1.Condition {
		return metav1.Condition{
			Type:               string(c.Type),
			Status:             metav1.ConditionStatus(c.Status),
			LastTransitionTime: c.LastTransitionTime,
			Reason:             c.Reason,
			Message:            c.Message,
		}
	},
	From: func(c metav1.Condition, legacy appsv1.DeploymentCondition) appsv1.DeploymentCondition {
		return appsv1.DeploymentCondition{
			Type:               appsv1.DeploymentConditionType(c.Type),
			Status:             corev1.ConditionStatus(c.Status),
			LastTransitionTime: c.LastTransitionTime,
			LastUpdateTime:     legacy.LastUpdateTime,
			Reason:             c.Reason,
			Message:            c.Message,
		}
	},
}

// DeploymentConditions presents a Deployment's legacy conditions as
// [metav1.Condition] values, each as [DeploymentCondition] does, written
// over the legacy condition of the same type.
var DeploymentConditions = jigs.Elements(DeploymentCondition,
	func(c appsv1.DeploymentCondition) string { return string(c.Type) },
	func(c metav1.Condition) string { return c.Type },
)

// ConditionedJig presents a status's conditions in their harmonized form.
var ConditionedJig = jigs.NewJig(ConditionedDieBlank).
	MustClamp(dieappsv1.DeploymentStatusDieBlank,
		jigs.BindVia(ConditionedDieBlank.Conditions(), dieappsv1.DeploymentStatusDieBlank.Conditions(), DeploymentConditions),
	)
