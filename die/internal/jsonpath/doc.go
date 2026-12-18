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

// Package jsonpath is the parser of kubectl's JSONPath grammar, of
// k8s.io/client-go/util/jsonpath v0.38.0, copied, files unchanged: parser.go,
// node.go and parser_test.go. The dies resolve the expressions it parses
// themselves, to locations rather than values, so they need only its
// parser, which needs only the standard library, rather than client-go,
// which would bring all of client-go's dependencies to the dies' core.
//
// To update it, copy those files of a newer client-go over these.
package jsonpath
