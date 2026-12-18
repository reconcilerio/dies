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

// Package vscode is the tutorials' VS Code extension, which shows each
// lesson as a page in a webview, served by tutor serve --stdio, and which
// tutor vscode installs.
package vscode

import "embed"

// Files is the extension's files, as the extension's own directory has
// them.
//
//go:embed package.json extension.js
var Files embed.FS
