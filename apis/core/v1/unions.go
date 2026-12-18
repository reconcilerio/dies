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
	corev1 "k8s.io/api/core/v1"
)

// Unions upstream only documents, in prose, added to the generated aliases'
// metadata. Those whose docs say exactly one member must be set are oneOf;
// those that say at most one may be are not.

// "Exactly one of its members must be set."
//
// +die:union:name=source,oneOf=true,members={gcePersistentDisk,awsElasticBlockStore,hostPath,glusterfs,nfs,rbd,iscsi,cinder,cephfs,fc,flocker,flexVolume,azureFile,vsphereVolume,quobyte,azureDisk,photonPersistentDisk,portworxVolume,scaleIO,local,storageos,csi}
type _ = corev1.PersistentVolumeSource

// "Exactly one of these fields must be set."
//
// +die:union:name=projection,oneOf=true,members={secret,downwardAPI,configMap,serviceAccountToken,clusterTrustBundle,podCertificate}
type _ = corev1.VolumeProjection

// "One and only one of the fields must be specified."
//
// +die:union:name=handler,oneOf=true,members={exec,httpGet,tcpSocket,grpc}
type _ = corev1.ProbeHandler

// "One and only one of the fields, except TCPSocket must be specified."
// TCPSocket is a member, so that setting it clears the others, though the
// server refuses it.
//
// +die:union:name=handler,oneOf=true,members={exec,httpGet,tcpSocket,sleep}
type _ = corev1.LifecycleHandler

// "Only one of its members may be specified."
//
// +die:union:name=state,members={waiting,running,terminated}
type _ = corev1.ContainerState

// "One and only one of datasetName and datasetUUID should be set."
//
// +die:union:name=dataset,oneOf=true,members={datasetName,datasetUUID}
type _ = corev1.FlockerVolumeSource

// "PodResourceClaim references exactly one ResourceClaim, either directly or
// by naming a ResourceClaimTemplate."
//
// +die:union:name=claim,oneOf=true,members={resourceClaimName,resourceClaimTemplateName}
type _ = corev1.PodResourceClaim

// The discriminated unions of a security profile: upstream's +union, whose
// discriminator's value for the localhost profile is Localhost, and for a
// seccomp profile from an OCI registry, OCI. The other values,
// RuntimeDefault and Unconfined, have no member.
//
// +die:union:name=union,members={localhostProfile},values={Localhost}
type _ = corev1.AppArmorProfile

// +die:union:name=union,members={localhostProfile,oci},values={Localhost,OCI}
type _ = corev1.SeccompProfile

// +die:union:name=union,members={localhostProfile},values={Localhost}
type _ = corev1.SecurityProfileOCIBase
