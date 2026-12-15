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
	"errors"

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
	/*tutor:stub
	// TODO(1): bind the metadata, and the template, at .spec.template.
	*/
	jigs.Bind(workload.WorkloadBlank.Metadata(), dieappsv1.DeploymentBlank.Metadata()),
	jigs.Bind(workload.WorkloadBlank.Template(), dieappsv1.DeploymentBlank.Spec().Template()),
	/*tutor:end*/
}

// cronJob binds a Workload's locations to a CronJob's.
var cronJob = []jigs.Binding{
	/*tutor:stub
	// TODO(2): bind the metadata, and the template, at
	// .spec.jobTemplate.spec.template.
	*/
	jigs.Bind(workload.WorkloadBlank.Metadata(), diebatchv1.CronJobBlank.Metadata()),
	jigs.Bind(workload.WorkloadBlank.Template(), diebatchv1.CronJobBlank.Spec().JobTemplate().Spec().Template()),
	/*tutor:end*/
}

// unknown binds a Workload's locations to paths of an unstructured object
// of any other kind, which has its template at .spec.template.
var unknown = []jigs.Binding{
	/*tutor:stub
	// TODO(5): bind the metadata and the template by their paths.
	*/
	jigs.BindPath(workload.WorkloadBlank.Metadata(), ".metadata"),
	jigs.BindPath(workload.WorkloadBlank.Template(), ".spec.template"),
	/*tutor:end*/
}

// InjectSidecar adds a sidecar container, running proxy:1, to a workload's
// pods, and annotates them sidecar.example.dev/injected: "true".
func InjectSidecar(w *workload.WorkloadDieMut) error {
	/*tutor:stub
	// TODO(3): set the sidecar's image, and the annotation.
	return nil
	*/
	return errors.Join(
		w.Template().Spec().Containers().At("sidecar").Image().Set("proxy:1"),
		w.Template().Metadata().Annotations().Set("sidecar.example.dev/injected", "true"),
	)
	/*tutor:end*/
}

// Inject injects a sidecar into a mutable die of any kind the jig knows,
// reporting whether it did.
func Inject(d die.MutableDie) (bool, error) {
	/*tutor:stub
	// TODO(4): hold the die in the jig, and inject the sidecar if it's held.
	return false, nil
	*/
	w, ok, err := Jig.HoldMut(d)
	if err != nil || !ok {
		return false, err
	}
	return true, InjectSidecar(w)
	/*tutor:end*/
}

// InjectAll injects a sidecar into each die the jig holds whose pods aren't
// annotated injected already, and returns the names of those it injected.
func InjectAll(objects []die.MutableDie) ([]string, error) {
	/*tutor:stub
	// TODO(6): hold each die in the jig, skip those it doesn't hold or that
	// are injected already, and inject the rest, with your function above.
	return nil, nil
	*/
	injected := []string{}
	for _, d := range objects {
		w, ok, err := Jig.HoldMut(d)
		if err != nil {
			return nil, err
		}
		if !ok || w.Template().Metadata().Annotations().At("sidecar.example.dev/injected") == "true" {
			continue
		}
		if err := InjectSidecar(w); err != nil {
			return nil, err
		}
		injected = append(injected, w.Metadata().Name().Get())
	}
	return injected, nil
	/*tutor:end*/
}
