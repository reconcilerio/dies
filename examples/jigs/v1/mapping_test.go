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

package v1_test

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/jigs"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Without a mapping, a workload is PodSpec-able: its containers and init
// containers are found by the default expressions.
func TestMappedWorkloadDefaults(t *testing.T) {
	jig, err := jigsv1.MappedWorkloadJig(nil, "v1")
	dietesting.NoError(t, err)
	u := unstructuredFromJSON(t, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web"},
		"spec": {"template": {"spec": {
			"containers": [{"name": "app", "image": "app:1"}],
			"initContainers": [{"name": "migrate", "image": "migrate:1", "env": [{"name": "A", "value": "1"}]}]
		}}}
	}`)
	w, ok := jig.MustHoldUnstructured(u)
	if !ok {
		t.Fatal("no jig of an unknown kind")
	}

	names := []string{}
	for _, c := range w.Containers().Get() {
		names = append(names, c.Name)
	}
	if len(names) != 2 || names[0] != "app" || names[1] != "migrate" {
		t.Fatalf("containers %v", names)
	}
	if v := w.Containers().At("migrate").Env().At("A").Value().Get(); v != "1" {
		t.Errorf("env A is %q", v)
	}

	// project a binding into every container, and its volume
	for _, name := range names {
		c := w.Containers().At(name)
		c.Env().At("SERVICE_BINDING_ROOT").Value().Set("/bindings")
		c.VolumeMounts().At("/bindings/db").Name().Set("db")
	}
	w.Volumes().At("db").Secret().SecretName().Set("db-binding")

	// the metadata is the workload's own, whatever the mapping
	if w.Metadata().Name().Get() != "web" {
		t.Errorf("name %q", w.Metadata().Name().Get())
	}
	w.Metadata().Annotations().Entry("servicebinding.io/db").Set("bound")

	// a binding's overridden value is a pod annotation, which a downward
	// API volume projects as a file of the binding
	w.PodAnnotations().Entry("projector.servicebinding.io/type-db").Set("postgresql")
	w.Volumes().At("db-overrides").DownwardAPI().Items().AppendValue(corev1.DownwardAPIVolumeFile{
		Path:     "type",
		FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.annotations['projector.servicebinding.io/type-db']"},
	})

	assertObject(t, u, `{
		"apiVersion": "acme.dev/v1", "kind": "Workload",
		"metadata": {"name": "web", "annotations": {"servicebinding.io/db": "bound"}},
		"spec": {"template": {
		"metadata": {"annotations": {"projector.servicebinding.io/type-db": "postgresql"}},
		"spec": {
			"containers": [{"name": "app", "image": "app:1",
				"env": [{"name": "SERVICE_BINDING_ROOT", "value": "/bindings"}],
				"volumeMounts": [{"name": "db", "mountPath": "/bindings/db"}]
			}],
			"initContainers": [{"name": "migrate", "image": "migrate:1",
				"env": [{"name": "A", "value": "1"}, {"name": "SERVICE_BINDING_ROOT", "value": "/bindings"}],
				"volumeMounts": [{"name": "db", "mountPath": "/bindings/db"}]
			}],
			"volumes": [
				{"name": "db", "secret": {"secretName": "db-binding"}},
				{"name": "db-overrides", "downwardAPI": {"items": [{"path": "type", "fieldRef": {"fieldPath": "metadata.annotations['projector.servicebinding.io/type-db']"}}]}}
			]
		}}}
	}`)
}

// pipelineMapping maps a kind whose containers are not containers: steps,
// keyed by id, whose environment is "vars", and a single sidecar.
var pipelineMapping = &jigsv1.ClusterWorkloadResourceMapping{
	Spec: jigsv1.ClusterWorkloadResourceMappingSpec{
		Versions: []jigsv1.ClusterWorkloadResourceMappingTemplate{
			{
				Version: "*",
				Containers: []jigsv1.ClusterWorkloadResourceMappingContainer{
					{Path: ".spec.steps[*]", Name: ".id", Env: ".vars"},
					{Path: ".spec.sidecar", Name: ".name"},
				},
				Volumes:     ".spec.volumes",
				Annotations: ".spec.podMetadata.annotations",
			},
			{
				Version: "v1alpha1",
				Containers: []jigsv1.ClusterWorkloadResourceMappingContainer{
					{Path: ".spec.steps[*]", Name: ".name"},
				},
				Volumes: ".spec.volumes",
			},
		},
	},
}

func pipeline(t *testing.T) string {
	t.Helper()
	return `{
		"apiVersion": "acme.dev/v1", "kind": "Pipeline",
		"metadata": {"name": "build"},
		"spec": {
			"steps": [
				{"id": "fetch", "run": "git clone", "vars": [{"name": "DEPTH", "value": "1"}]},
				{"id": "test", "run": "make test"}
			],
			"sidecar": {"name": "cache", "image": "cache:1"}
		}
	}`
}

// A mapping finds containers wherever the kind keeps them, and presents
// each by paths within it: a ServiceBinding's projection is written there,
// and what the mapping doesn't present, as a step's run, is kept.
func TestMappedWorkloadOfAMapping(t *testing.T) {
	jig, err := jigsv1.MappedWorkloadJig(pipelineMapping, "v1")
	dietesting.NoError(t, err)
	u := unstructuredFromJSON(t, pipeline(t))
	w, _ := jig.MustHoldUnstructured(u)

	got := map[string]corev1.Container{}
	for _, c := range w.Containers().Get() {
		got[c.Name] = c
	}
	if len(got) != 3 || len(got["fetch"].Env) != 1 || got["cache"].Name != "cache" {
		t.Fatalf("containers %+v", got)
	}

	for _, name := range []string{"fetch", "test", "cache"} {
		w.Containers().At(name).Env().At("SERVICE_BINDING_ROOT").Value().Set("/bindings")
	}
	w.Volumes().At("db").Secret().SecretName().Set("db-binding")

	w.Metadata().Labels().Entry("bound").Set("true")
	w.PodAnnotations().Entry("projector.servicebinding.io/type-db").Set("postgresql")

	assertObject(t, u, `{
		"apiVersion": "acme.dev/v1", "kind": "Pipeline",
		"metadata": {"name": "build", "labels": {"bound": "true"}},
		"spec": {
			"steps": [
				{"id": "fetch", "run": "git clone", "vars": [{"name": "DEPTH", "value": "1"}, {"name": "SERVICE_BINDING_ROOT", "value": "/bindings"}]},
				{"id": "test", "run": "make test", "vars": [{"name": "SERVICE_BINDING_ROOT", "value": "/bindings"}]}
			],
			"sidecar": {"name": "cache", "image": "cache:1", "env": [{"name": "SERVICE_BINDING_ROOT", "value": "/bindings"}]},
			"podMetadata": {"annotations": {"projector.servicebinding.io/type-db": "postgresql"}},
			"volumes": [{"name": "db", "secret": {"secretName": "db-binding"}}]
		}
	}`)

	// a container is removed where it was found
	w.Containers().Remove("test")
	if steps := u.Object["spec"].(map[string]any)["steps"].([]any); len(steps) != 1 {
		t.Errorf("steps %v", steps)
	}

	// the matches are elements, not a list: there is nowhere to add one
	assertPanicsWith(t, "no source list takes new elements", func() {
		w.Containers().At("lint").Env().At("A").Value().Set("1")
	})
}

// The mapping of a version is used before the wildcard's.
func TestMappedWorkloadOfAVersion(t *testing.T) {
	jig, err := jigsv1.MappedWorkloadJig(pipelineMapping, "v1alpha1")
	dietesting.NoError(t, err)
	u := unstructuredFromJSON(t, `{
		"apiVersion": "acme.dev/v1alpha1", "kind": "Pipeline",
		"spec": {"steps": [{"name": "fetch"}], "sidecar": {"name": "cache"}}
	}`)
	w, _ := jig.MustHoldUnstructured(u)
	if cs := w.Containers().Get(); len(cs) != 1 || cs[0].Name != "fetch" {
		t.Errorf("containers %+v", cs)
	}
}

// A container without a name has no key.
func TestMappedWorkloadNeedsNames(t *testing.T) {
	_, err := jigsv1.MappedWorkloadJig(&jigsv1.ClusterWorkloadResourceMapping{
		Spec: jigsv1.ClusterWorkloadResourceMappingSpec{
			Versions: []jigsv1.ClusterWorkloadResourceMappingTemplate{{
				Version:    "*",
				Containers: []jigsv1.ClusterWorkloadResourceMappingContainer{{Path: ".spec.runner"}},
			}},
		},
	}, "v1")
	if err == nil {
		t.Error("expected an error")
	}
}

// AllIn finds containers in a typed source by expression, relative to a
// location of it.
func TestAllInATypedSource(t *testing.T) {
	jig := jigs.NewJig(jigsv1.WorkloadDieBlank).MustClamp(dieappsv1.DeploymentDieBlank,
		jigs.BindAll(jigsv1.WorkloadDieBlank.Containers(),
			jigs.AllIn[corev1.Container](dieappsv1.DeploymentDieBlank.Spec().Template().Spec(), "['containers','initContainers'][*]"),
		),
	)
	d := deployment(t)
	w, _ := jig.MustHoldMut(d)
	if cs := w.Containers().Get(); len(cs) != 2 || cs[0].Name != "app" || cs[1].Name != "migrate" {
		t.Fatalf("containers %+v", cs)
	}
	w.Containers().At("migrate").Image().Set("migrate:2")
	w.Containers().Remove("app")
	ps := d.Spec().Template().Spec()
	if ps.InitContainers().At("migrate").Image().Get() != "migrate:2" || len(ps.Containers().Get()) != 0 {
		t.Errorf("pod spec %+v", die.Release(ps))
	}
}

// All finds containers of an unstructured source by a union.
func TestAllOfAnUnstructuredSource(t *testing.T) {
	jig := jigs.NewJig(jigsv1.WorkloadDieBlank).MustClampUnknownKinds(
		jigs.BindAll(jigsv1.WorkloadDieBlank.Containers(),
			jigs.All[corev1.Container](".spec.template.spec['containers','initContainers'][*]"),
		),
	)
	u := unstructuredFromJSON(t, `{"apiVersion": "acme.dev/v1", "kind": "Workload", "spec": {"template": {"spec": {
		"containers": [{"name": "app", "image": "app:1"}],
		"initContainers": [{"name": "migrate", "image": "migrate:1"}]
	}}}}`)
	w, _ := jig.MustHoldUnstructured(u)
	w.Containers().At("migrate").Image().Set("migrate:2")
	assertObject(t, u, `{"apiVersion": "acme.dev/v1", "kind": "Workload", "spec": {"template": {"spec": {
		"containers": [{"name": "app", "image": "app:1"}],
		"initContainers": [{"name": "migrate", "image": "migrate:2"}]
	}}}}`)
}

// The Deployment's metadata is the workload's, and its pod template's
// annotations are the workload's pod annotations.
func TestWorkloadMetadata(t *testing.T) {
	d := deployment(t)
	w, _ := jigsv1.WorkloadJig.MustHoldMut(d)
	if w.Metadata().Name().Get() != "web" {
		t.Errorf("name %q", w.Metadata().Name().Get())
	}
	w.Metadata().Annotations().Set("servicebinding.io/db", "bound")
	if v := d.Metadata().Annotations().At("servicebinding.io/db"); v != "bound" {
		t.Errorf("annotation %q", v)
	}

	// the pod template's annotations are the pod's, not the Deployment's
	w.PodAnnotations().Set("projector.servicebinding.io/type-db", "postgresql")
	if v := d.Spec().Template().Metadata().Annotations().At("projector.servicebinding.io/type-db"); v != "postgresql" {
		t.Errorf("pod annotation %q", v)
	}
	if d.Metadata().Annotations().Has("projector.servicebinding.io/type-db") {
		t.Error("the pod annotation is the Deployment's")
	}
}
