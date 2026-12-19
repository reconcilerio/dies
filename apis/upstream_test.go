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

package apis_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Every group version of k8s.io/api has dies, at the same path here: a new
// Kubernetes minor's new group versions are generated, not missed. It reads
// the packages, rather than importing them, as nothing here registers every
// group: a program, or a test, imports the group versions it uses.
func TestEveryUpstreamGroupVersionHasDies(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}}{{range .GoFiles}} {{.}}{{end}}`, "k8s.io/api/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if !containsFile(fields[1:], "register.go") {
			// not a group version, such as k8s.io/api/testdata
			continue
		}
		n++
		dir := filepath.FromSlash(strings.TrimPrefix(fields[0], "k8s.io/api/"))
		if _, err := os.Stat(filepath.Join(dir, "zz_generated.dies.go")); err != nil {
			t.Errorf("%s has no dies: %v", fields[0], err)
		}
	}
	if n == 0 {
		t.Fatal("no group versions of k8s.io/api found")
	}
}

func containsFile(files []string, name string) bool {
	for _, f := range files {
		if f == name {
			return true
		}
	}
	return false
}
