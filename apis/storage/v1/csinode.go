/*
Copyright 2022 the original author or authors.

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
	storagev1 "k8s.io/api/storage/v1"
)

// +die:object=true,apiVersion=storage.k8s.io/v1,kind=CSINode
type _ = storagev1.CSINode

// +die
// +die:field:name=Drivers,die=CSINodeDriverDie,listType=atomic
// +die:field:name=DriverRegistrations,die=CSINodeDriverRegistrationDie,listType=map
type _ = storagev1.CSINodeSpec

// +die
// +die:field:name=Allocatable,die=VolumeNodeResourcesDie,pointer=true
type _ = storagev1.CSINodeDriver

// +die
type _ = storagev1.CSINodeDriverRegistration

// +die
type _ = storagev1.VolumeNodeResources

// +die
// +die:field:name=StorageHealth,die=StorageHealthDie,listType=map
type _ = storagev1.CSINodeStatus

// +die
// +die:field:name=HealthConditions,die=StorageHealthConditionDie,listType=atomic
type _ = storagev1.StorageHealth

// +die
type _ = storagev1.StorageHealthCondition
