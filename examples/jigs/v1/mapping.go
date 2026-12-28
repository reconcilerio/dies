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
	"fmt"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die/jigs"
)

// ClusterWorkloadResourceMapping is a local copy of the servicebinding.io
// type of that name, which says where in a kind of workload, by JSONPath,
// its containers and volumes are, so that a ServiceBinding can be projected
// into kinds it has no Go types for. [MappedWorkloadJig] builds a jig from
// one at run time. A mapping says nothing of the workload's metadata, which
// every resource has at .metadata.
type ClusterWorkloadResourceMapping struct {
	Spec ClusterWorkloadResourceMappingSpec `json:"spec"`
}

type ClusterWorkloadResourceMappingSpec struct {
	// Versions is the mapping of each version of the resource, or "*" for
	// any version without a mapping of its own.
	Versions []ClusterWorkloadResourceMappingTemplate `json:"versions,omitempty"`
}

type ClusterWorkloadResourceMappingTemplate struct {
	Version string `json:"version"`
	// Annotations is the path of the pod template's annotations, a
	// [Workload]'s PodAnnotations.
	Annotations string `json:"annotations,omitempty"`
	// Containers are the expressions that find containers; by default, a
	// pod template's containers and init containers.
	Containers []ClusterWorkloadResourceMappingContainer `json:"containers,omitempty"`
	// Volumes is the path of the pod template's volumes.
	Volumes string `json:"volumes,omitempty"`
}

type ClusterWorkloadResourceMappingContainer struct {
	// Path finds containers, with wildcards and unions: every match is one.
	Path string `json:"path"`
	// Name, Env and VolumeMounts are paths within each container.
	Name         string `json:"name,omitempty"`
	Env          string `json:"env,omitempty"`
	VolumeMounts string `json:"volumeMounts,omitempty"`
}

// defaults are those servicebinding.io gives a mapping, or a kind without
// one: a PodSpec-able workload.
func (t ClusterWorkloadResourceMappingTemplate) defaults() ClusterWorkloadResourceMappingTemplate {
	if t.Annotations == "" {
		t.Annotations = ".spec.template.metadata.annotations"
	}
	if len(t.Containers) == 0 {
		t.Containers = []ClusterWorkloadResourceMappingContainer{
			{Path: ".spec.template.spec.containers[*]", Name: ".name"},
			{Path: ".spec.template.spec.initContainers[*]", Name: ".name"},
		}
	}
	containers := make([]ClusterWorkloadResourceMappingContainer, len(t.Containers))
	for i, c := range t.Containers {
		if c.Env == "" {
			c.Env = ".env"
		}
		if c.VolumeMounts == "" {
			c.VolumeMounts = ".volumeMounts"
		}
		containers[i] = c
	}
	t.Containers = containers
	if t.Volumes == "" {
		t.Volumes = ".spec.template.spec.volumes"
	}
	return t
}

// MappedWorkloadJig builds, at run time, a jig presenting unstructured
// workloads of a version of a resource as a [Workload], where a mapping says
// they keep their containers and volumes: each container a mapping's
// expression matches is an element of the workload's containers, presented
// by a jig of a container from the paths within it. Without a mapping, or a
// mapping of the version, the defaults are a PodSpec-able workload's.
//
// The workload's metadata is always its own: a mapping doesn't say where
// it is, as every resource has it at .metadata.
//
// A container's fields the mapping has no path for, such as its image, are
// unbound: a ServiceBinding projects only names, env and volume mounts.
// A container without a name has no key, and can't be presented.
func MappedWorkloadJig(m *ClusterWorkloadResourceMapping, version string) (*jigs.Jig[Workload, *WorkloadDie, *WorkloadDieMut], error) {
	t := ClusterWorkloadResourceMappingTemplate{}
	if m != nil {
		var wildcard *ClusterWorkloadResourceMappingTemplate
		found := false
		for i, v := range m.Spec.Versions {
			if v.Version == version {
				t, found = v, true
				break
			}
			if v.Version == "*" {
				wildcard = &m.Spec.Versions[i]
			}
		}
		if !found && wildcard != nil {
			t = *wildcard
		}
	}
	t = t.defaults()

	members := make([]jigs.Member[diecorev1.Container], len(t.Containers))
	for i, c := range t.Containers {
		if c.Name == "" {
			return nil, fmt.Errorf("containers at %s have no name path: a container without a name has no key", c.Path)
		}
		container, err := jigs.NewJig(diecorev1.ContainerDieBlank).ClampUnknownKinds(
			jigs.BindPath(diecorev1.ContainerDieBlank.Name(), c.Name),
			jigs.BindPath(diecorev1.ContainerDieBlank.Env(), c.Env),
			jigs.BindPath(diecorev1.ContainerDieBlank.VolumeMounts(), c.VolumeMounts),
		)
		if err != nil {
			return nil, err
		}
		members[i] = jigs.AllVia(c.Path, container)
	}
	return jigs.NewJig(WorkloadDieBlank).ClampUnknownKinds(
		jigs.BindPath(WorkloadDieBlank.Metadata(), ".metadata"),
		jigs.BindPath(WorkloadDieBlank.PodAnnotations(), t.Annotations),
		jigs.BindAll(WorkloadDieBlank.Containers(), members...),
		jigs.BindPath(WorkloadDieBlank.Volumes(), t.Volumes),
	)
}
