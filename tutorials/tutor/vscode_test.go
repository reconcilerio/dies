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

package main

import "testing"

// The extension installs where the running server reads extensions from,
// which depends on how its host started it.
func TestServerOf(t *testing.T) {
	const commit = "b0a88f1ae0e77a6c2f8c67a67ff4f514ab307a97"
	tests := []struct {
		name string
		args []string
		want vscodeServer
		ok   bool
	}{
		{
			name: "a local dev container: its data directory's extensions",
			args: []string{"/vscode/vscode-server/bin/linux-arm64/" + commit + "/node", "/vscode/vscode-server/bin/linux-arm64/" + commit + "/out/server-main.js", "--server-data-dir", "/home/vscode/.vscode-server", "--extensions-download-dir", "/home/vscode/.vscode-server/extensionsCache"},
			want: vscodeServer{codeServer: "/vscode/vscode-server/bin/linux-arm64/" + commit + "/bin/code-server", extensionsDir: "/home/vscode/.vscode-server/extensions"},
			ok:   true,
		},
		{
			name: "a Codespace: ~/.vscode-remote, not code-server's default",
			args: []string{"/home/codespace/.vscode-remote/bin/" + commit + "/node", "/home/codespace/.vscode-remote/bin/" + commit + "/out/server-main.js", "--server-data-dir=/home/codespace/.vscode-remote"},
			want: vscodeServer{codeServer: "/home/codespace/.vscode-remote/bin/" + commit + "/bin/code-server", extensionsDir: "/home/codespace/.vscode-remote/extensions"},
			ok:   true,
		},
		{
			name: "an extensions directory of its own",
			args: []string{"node", "/srv/vscode/out/server-main.js", "--server-data-dir", "/data", "--extensions-dir", "/data/exts"},
			want: vscodeServer{codeServer: "/srv/vscode/bin/code-server", extensionsDir: "/data/exts"},
			ok:   true,
		},
		{
			name: "no flags: code-server's default",
			args: []string{"node", "/srv/vscode/out/server-main.js"},
			want: vscodeServer{codeServer: "/srv/vscode/bin/code-server"},
			ok:   true,
		},
		{
			name: "insiders",
			args: []string{"node", "/home/u/.vscode-server-insiders/bin/x/out/server-main.js"},
			want: vscodeServer{codeServer: "/home/u/.vscode-server-insiders/bin/x/bin/code-server-insiders"},
			ok:   true,
		},
		{
			name: "another node process",
			args: []string{"node", "/home/u/app/server.js", "--server-data-dir", "/data"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := serverOf(tt.args)
			if ok != tt.ok || got != tt.want {
				t.Errorf("serverOf: %+v, %v; want %+v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}
