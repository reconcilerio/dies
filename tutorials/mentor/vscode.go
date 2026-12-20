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

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"reconciler.io/dies/tutorials/vscode"
)

// vscode installs the tutorials' VS Code extension: it packs the extension
// into a .vsix, which is a zip of the extension and a manifest, and asks
// code to install it. With --out, it only writes the .vsix.
func (c *course) vscode(args []string) error {
	out := filepath.Join(stateDir, "dies-tutorials.vsix")
	install := true
	if len(args) == 2 && args[0] == "--out" {
		out, install = args[1], false
	} else if len(args) > 0 {
		return fmt.Errorf("mentor vscode takes no arguments, or --out FILE")
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if err := writeVSIX(out); err != nil {
		return err
	}
	if !install {
		fmt.Printf("Wrote %s\n", out)
		return nil
	}
	args = []string{"--install-extension", out, "--force"}
	var code string
	if s, ok := runningServer(); ok {
		// into the extensions of the server VS Code is attached to, wherever
		// its host keeps them: a Codespace's server keeps its data in
		// ~/.vscode-remote, while its code-server installs into
		// ~/.vscode-server's, where that server never looks
		code = s.codeServer
		if s.extensionsDir != "" {
			args = append(args, "--extensions-dir", s.extensionsDir)
		}
	} else if code = codeServer(); code == "" {
		var err error
		if code, err = exec.LookPath("code"); err != nil {
			return fmt.Errorf("VS Code's code command isn't on the PATH: install %s from VS Code's Extensions view, with Install from VSIX…", out)
		}
	}
	cmd := exec.Command(code, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s --install-extension: %w; install %s from VS Code's Extensions view, with Install from VSIX…", filepath.Base(code), err, out)
	}
	fmt.Printf("%s Installed. In VS Code, select Dies Tutorials in the activity bar, or run Dies Tutorials: Open. If neither is there, run Developer: Reload Window.\n", green("✓"))
	return nil
}

// vscodeServer is a running VS Code server: its code-server, which installs
// extensions, and the directory it reads extensions from, or "" for
// code-server's default.
type vscodeServer struct {
	codeServer, extensionsDir string
}

// runningServer finds the VS Code server running in this container, the
// most recently started if there are several, by the command lines of its
// processes.
func runningServer() (vscodeServer, bool) {
	procs, _ := filepath.Glob("/proc/[0-9]*")
	var found vscodeServer
	var newest time.Time
	for _, p := range procs {
		b, err := os.ReadFile(filepath.Join(p, "cmdline"))
		if err != nil {
			continue
		}
		s, ok := serverOf(strings.Split(strings.TrimRight(string(b), "\x00"), "\x00"))
		if !ok {
			continue
		}
		if _, err := os.Stat(s.codeServer); err != nil {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if found.codeServer == "" || info.ModTime().After(newest) {
			found, newest = s, info.ModTime()
		}
	}
	return found, found.codeServer != ""
}

// serverOf returns the VS Code server a process's arguments run, if they
// run one: node with the server's out/server-main.js, whose code-server is
// beside it in bin. Its extensions are in --extensions-dir, or in the
// extensions of --server-data-dir.
func serverOf(args []string) (vscodeServer, bool) {
	var s vscodeServer
	var dataDir string
	for i := 0; i < len(args); i++ {
		a := args[i]
		value := func(flag string) (string, bool) {
			if v, ok := strings.CutPrefix(a, flag+"="); ok {
				return v, true
			}
			if a == flag && i+1 < len(args) {
				i++
				return args[i], true
			}
			return "", false
		}
		if strings.HasSuffix(a, "/out/server-main.js") && s.codeServer == "" {
			bin := filepath.Join(filepath.Dir(filepath.Dir(a)), "bin")
			s.codeServer = filepath.Join(bin, "code-server")
			if strings.Contains(a, "insiders") {
				s.codeServer += "-insiders"
			}
		} else if v, ok := value("--extensions-dir"); ok {
			s.extensionsDir = v
		} else if v, ok := value("--server-data-dir"); ok {
			dataDir = v
		}
	}
	if s.codeServer == "" {
		return vscodeServer{}, false
	}
	if s.extensionsDir == "" && dataDir != "" {
		s.extensionsDir = filepath.Join(dataDir, "extensions")
	}
	return s, true
}

// codeServer finds the code-server of the VS Code server in a dev container
// or Codespace, the newest if there are several, or returns "". In a dev
// container, code on the PATH is a wrapper that finds VS Code's remote CLI
// only in VS Code's own terminals, not in a postAttachCommand, and the
// remote CLI needs the terminal's IPC socket, while code-server installs an
// extension into the server's extensions directory on its own.
func codeServer() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	var newest string
	var newestTime time.Time
	for _, pattern := range []string{
		filepath.Join(home, ".vscode-server", "bin", "*", "bin", "code-server"),
		filepath.Join(home, ".vscode-server", "cli", "servers", "*", "server", "bin", "code-server"),
		filepath.Join(home, ".vscode-remote", "bin", "*", "bin", "code-server"),
		filepath.Join(home, ".vscode-server-insiders", "bin", "*", "bin", "code-server-insiders"),
	} {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			// the bin directories are often links, so stat what they name
			info, err := os.Stat(m)
			if err != nil || info.IsDir() {
				continue
			}
			if newest == "" || info.ModTime().After(newestTime) {
				newest, newestTime = m, info.ModTime()
			}
		}
	}
	return newest
}

// extensionManifest is the fields of the extension's package.json its
// .vsix manifest repeats.
type extensionManifest struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	Publisher   string `json:"publisher"`
	Version     string `json:"version"`
	Engines     struct {
		VSCode string `json:"vscode"`
	} `json:"engines"`
}

func writeVSIX(path string) error {
	b, err := fs.ReadFile(vscode.Files, "package.json")
	if err != nil {
		return err
	}
	var m extensionManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("the extension's package.json: %w", err)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	write := func(name string, content []byte) error {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}
	if err := write("[Content_Types].xml", []byte(contentTypes)); err != nil {
		return err
	}
	if err := write("extension.vsixmanifest", []byte(vsixManifest(m))); err != nil {
		return err
	}
	err = fs.WalkDir(vscode.Files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(vscode.Files, p)
		if err != nil {
			return err
		}
		return write("extension/"+p, content)
	})
	if err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

const contentTypes = `<?xml version="1.0" encoding="utf-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension=".json" ContentType="application/json"/>
<Default Extension=".js" ContentType="application/javascript"/>
<Default Extension=".svg" ContentType="image/svg+xml"/>
<Default Extension=".vsixmanifest" ContentType="text/xml"/>
</Types>
`

func vsixManifest(m extensionManifest) string {
	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<PackageManifest Version="2.0.0" xmlns="http://schemas.microsoft.com/developer/vsx-schema/2011" xmlns:d="http://schemas.microsoft.com/developer/vsx-schema-design/2011">
	<Metadata>
		<Identity Language="en-US" Id="%s" Version="%s" Publisher="%s"/>
		<DisplayName>%s</DisplayName>
		<Description xml:space="preserve">%s</Description>
		<Properties>
			<Property Id="Microsoft.VisualStudio.Code.Engine" Value="%s"/>
			<Property Id="Microsoft.VisualStudio.Code.ExtensionKind" Value="workspace"/>
		</Properties>
	</Metadata>
	<Installation>
		<InstallationTarget Id="Microsoft.VisualStudio.Code"/>
	</Installation>
	<Dependencies/>
	<Assets>
		<Asset Type="Microsoft.VisualStudio.Code.Manifest" Path="extension/package.json" Addressable="true"/>
	</Assets>
</PackageManifest>
`, esc(m.Name), esc(m.Version), esc(m.Publisher), esc(m.DisplayName), esc(m.Description), esc(m.Engines.VSCode))
}
