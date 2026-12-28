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
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// newGauge makes a gauge, gauges/<name>, of a template, or a copy of
// another gauge: mentor gauge new <name> [--from <gauge>].
func (c *course) newGauge(args []string) error {
	var name, from string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--from" && i+1 < len(args):
			i++
			from = args[i]
		case strings.HasPrefix(a, "--from="):
			from = strings.TrimPrefix(a, "--from=")
		case name == "" && !strings.HasPrefix(a, "-"):
			name = a
		default:
			return fmt.Errorf("usage: mentor gauge new <name> [--from <gauge>]")
		}
	}
	if !gaugeName.MatchString(name) {
		return fmt.Errorf("a gauge's name is lower case letters, digits and dashes, such as my-gauge, not %q", name)
	}
	dir := filepath.Join(c.Root, gaugesDir, name)
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists", filepath.Join(gaugesDir, name))
	}
	files := map[string]string{}
	if from == "" {
		files = maps.Clone(gaugeTemplate)
	} else {
		src, err := gaugeDir(c.Root, from)
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || e.Name() == "README.md" {
				continue
			}
			b, err := os.ReadFile(filepath.Join(src, e.Name()))
			if err != nil {
				return err
			}
			files[e.Name()] = string(b)
		}
		files["main.go"] = gaugeTemplate["main.go"]
	}
	files["README.md"] = fmt.Sprintf(gaugeReadme, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for n, text := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(text), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("Made %s: write its Gauge in gauge.go, and the values it reads beside it.\n", filepath.Join(gaugesDir, name))
	fmt.Println("Open it from the gauges of Dies Tutorials in VS Code, or run it with go run ./" + filepath.ToSlash(filepath.Join(gaugesDir, name)) + ".")
	return nil
}

const gaugeReadme = `# %s

What this gauge shows: its first heading is its title, and the rest is its
**About this gauge**.
`

// gaugeTemplate is a new gauge's files: a ConfigMap of input.yaml, changed.
var gaugeTemplate = map[string]string{
	"main.go": `package main

import "reconciler.io/dies/tutorials/internal/gauge"

func main() { gauge.Run(Gauge) }
`,
	"gauge.go": `package main

import (
	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
)

// Gauge makes a die of input.yaml, from a blank, and changes it. Each
// statement is a step, and each variable that holds a die is shown, by its
// name.
//
// To gauge another kind, feed its blank, such as dieappsv1.DeploymentDieBlank,
// YAML of that kind. To gauge dies of your own types, declare them, marked
// for dies, in a Go file beside this one: mentor generates their dies before
// each run. mentor gauge new <name> --from owntypes starts from such a gauge.
func Gauge() {
	blank := diecorev1.ConfigMapDieBlank

	// the values to feed, read by their path, relative to gauge.go
	fed, err := die.FeedYAMLFile(blank, "input.yaml")
	if err != nil {
		panic(err)
	}

	m := fed.DieMutable()
	m.Data().Set("greeting", "hello")
	m.Metadata().Labels().Set("tier", "web")
}
`,
	"input.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: settings
  namespace: default
data:
  color: blue
`,
}
