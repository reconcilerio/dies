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
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// gopls is a gopls process, whose language server protocol the web view's
// editors speak, through mentor: each message it sends is passed to receive.
type gopls struct {
	cmd *exec.Cmd
	mu  sync.Mutex
	in  io.WriteCloser
}

// findGopls returns the gopls to run: on the PATH, or else the one go
// install puts in GOPATH/bin.
func findGopls() (string, error) {
	if p, err := exec.LookPath("gopls"); err == nil {
		return p, nil
	}
	if out, err := exec.Command("go", "env", "GOPATH").Output(); err == nil {
		for _, dir := range filepath.SplitList(strings.TrimSpace(string(out))) {
			p := filepath.Join(dir, "bin", "gopls")
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
	}
	return "", errors.New("gopls isn't installed, so the editors have no completions or diagnostics: go install golang.org/x/tools/gopls@latest")
}

// startGopls runs gopls in the tutorials module, alone, as the
// devcontainer's editor runs it, rather than in the repository's
// workspace.
func startGopls(root string, receive func(json.RawMessage)) (*gopls, error) {
	path, err := findGopls()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(path)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off")
	cmd.Stderr = io.Discard
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	g := &gopls{cmd: cmd, in: in}
	go func() {
		r := bufio.NewReader(out)
		for {
			msg, err := readLSP(r)
			if err != nil {
				return
			}
			receive(msg)
		}
	}()
	return g, nil
}

// readLSP reads a message of the language server protocol: headers, then a
// body of their Content-Length.
func readLSP(r *bufio.Reader) (json.RawMessage, error) {
	h, err := textproto.NewReader(r).ReadMIMEHeader()
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(h.Get("Content-Length"))
	if err != nil {
		return nil, fmt.Errorf("lsp: Content-Length: %w", err)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

// send sends gopls a message.
func (g *gopls) send(msg []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, err := fmt.Fprintf(g.in, "Content-Length: %d\r\n\r\n", len(msg)); err != nil {
		return err
	}
	_, err := g.in.Write(msg)
	return err
}

// filesChanged tells gopls files changed on disk, such as dies diegen
// generated, which no editor has open.
func (g *gopls) filesChanged(paths []string) error {
	type change struct {
		URI  string `json:"uri"`
		Type int    `json:"type"`
	}
	var changes []change
	for _, p := range paths {
		t := 2 // changed
		if _, err := os.Stat(p); err != nil {
			t = 3 // deleted
		}
		changes = append(changes, change{URI: "file://" + filepath.ToSlash(p), Type: t})
	}
	msg, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "workspace/didChangeWatchedFiles",
		"params":  map[string]any{"changes": changes},
	})
	if err != nil {
		return err
	}
	return g.send(msg)
}

func (g *gopls) stop() {
	_ = g.in.Close()
	_ = g.cmd.Process.Kill()
	_ = g.cmd.Wait()
}
