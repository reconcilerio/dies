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

package v1alpha1

import (
	storagev1alpha1 "k8s.io/api/storage/v1alpha1"
)

// VolumeAttachmentSource's members form a union, which upstream only
// documents: "Exactly one member can be set."
//
// +die:union:name=source,oneOf=true,members={persistentVolumeName,inlineVolumeSpec}
type _ = storagev1alpha1.VolumeAttachmentSource
