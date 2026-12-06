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

package workloads

import (
	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	diebatchv1 "reconciler.io/dies/apis/v2/batch/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/jigs"

	"reconciler.io/dies/tutorials/course/workload"
)

// Jig presents Deployments, CronJobs and kinds it doesn't know as
// Workloads: their metadata and their pod template.
var Jig = jigs.NewJig(workload.WorkloadBlank).
	MustClamp(dieappsv1.DeploymentBlank, deployment...).
	MustClamp(diebatchv1.CronJobBlank, cronJob...).
	MustClampUnknownKinds(unknown...)

// deployment binds a Workload's locations to a Deployment's.
var deployment = []jigs.Binding{
	// TODO(1): bind the metadata, and the template, at .spec.template.
}

// cronJob binds a Workload's locations to a CronJob's.
var cronJob = []jigs.Binding{
	// TODO(2): bind the metadata, and the template, at
	// .spec.jobTemplate.spec.template.
}

// unknown binds a Workload's locations to paths of an unstructured object
// of any other kind, which has its template at .spec.template.
var unknown = []jigs.Binding{
	// TODO(5): bind the metadata and the template by their paths.
}

// InjectSidecar adds a sidecar container, running proxy:1, to a workload's
// pods, and annotates them sidecar.example.dev/injected: "true".
func InjectSidecar(w *workload.WorkloadDieMut) error {
	// TODO(3): set the sidecar's image, and the annotation.
	return nil
}

// Inject injects a sidecar into a mutable die of any kind the jig knows,
// reporting whether it did.
func Inject(d die.MutableDie) (bool, error) {
	// TODO(4): hold the die in the jig, and inject the sidecar if it's held.
	return false, nil
}

// InjectAll injects a sidecar into each die the jig holds whose pods aren't
// annotated injected already, and returns the names of those it injected.
func InjectAll(objects []die.MutableDie) ([]string, error) {
	// TODO(6): hold each die in the jig, skip those it doesn't hold or that
	// are injected already, and inject the rest, with your function above.
	return nil, nil
}
