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

package client

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/openapi"

	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// OpenAPISpecs are a server's OpenAPI v3 documents, which unstructured dies'
// molds are made of, read through client-go's OpenAPI client, such as a
// discovery client's OpenAPIV3(), or client-go's cached client in front of
// it: a document's revision is its URL, of its hash, which the server
// changes when the document does.
//
//	molds := dieunstructured.NewMolds(client.OpenAPISpecs(discovery.OpenAPIV3()))
func OpenAPISpecs(c openapi.Client) dieunstructured.Specs { return openAPISpecs{c} }

type openAPISpecs struct{ c openapi.Client }

func (s openAPISpecs) Revisions() (map[schema.GroupVersion]string, error) {
	paths, err := s.c.Paths()
	if err != nil {
		return nil, err
	}
	out := map[schema.GroupVersion]string{}
	for path, gv := range paths {
		if v, ok := groupVersionOf(path); ok {
			out[v] = gv.ServerRelativeURL()
		}
	}
	return out, nil
}

func (s openAPISpecs) Spec(gv schema.GroupVersion) ([]byte, error) {
	paths, err := s.c.Paths()
	if err != nil {
		return nil, err
	}
	p, ok := paths[pathOf(gv)]
	if !ok {
		return nil, fmt.Errorf("client: the server has no OpenAPI document of %s", gv)
	}
	return p.Schema("application/json")
}

// groupVersionOf returns the group version of a server's OpenAPI path,
// api/v1 or apis/<group>/<version>, or false for another.
func groupVersionOf(path string) (schema.GroupVersion, bool) {
	parts := strings.Split(path, "/")
	switch {
	case len(parts) == 2 && parts[0] == "api":
		return schema.GroupVersion{Version: parts[1]}, true
	case len(parts) == 3 && parts[0] == "apis":
		return schema.GroupVersion{Group: parts[1], Version: parts[2]}, true
	}
	return schema.GroupVersion{}, false
}

// pathOf returns a group version's OpenAPI path.
func pathOf(gv schema.GroupVersion) string {
	if gv.Group == "" {
		return "api/" + gv.Version
	}
	return "apis/" + gv.Group + "/" + gv.Version
}

// MoldsOf returns the molds of a client's server, of its discovery client's
// OpenAPI v3 documents: see [DiscoveryOf].
func MoldsOf(c Retypeable) (*dieunstructured.Molds, error) {
	d, err := DiscoveryOf(c)
	if err != nil {
		return nil, err
	}
	return dieunstructured.NewMolds(OpenAPISpecs(d.OpenAPIV3())), nil
}
